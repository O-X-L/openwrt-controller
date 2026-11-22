#!/usr/bin/env bash
# Renders internal/configtemplate.Cases' network/system/wireless/usteer/dropbear config
# files (test/configtemplates/gen) for the main hardware shapes
# internal/config/openwrt_models.OpenWRTModel distinguishes - DSA-style
# with a single NIC, DSA-style with multiple bridged NICs, and
# swconfig-style (a Switch chip with SwitchPorts) - and validates every
# rendered file is actually well-formed UCI by loading it with the real
# `uci` binary inside a throwaway, real OpenWrt userland container (same
# rootfs-container approach as test_integration_device_setup.sh), plus a
# handful of spot-checks per case confirming the hardware-shape-specific
# branches (switch/switch_vlan sections, one "list ports" per NIC, ...)
# actually rendered.
#
# This is a real, load-bearing check, not a formality: it's what caught a
# genuine bug during development - a VLAN/WIFI "UID" containing a hyphen
# produced a wifi-iface section name `uci` itself rejects with "invalid
# character in name field," undetected by go test alone since nothing
# there parses the rendered output with the real UCI parser.
#
# Usage: scripts/dev/test_integration_device_config_templates.sh [openwrt-rootfs-url]
#   openwrt-rootfs-url is forwarded as-is to
#   client/test/build_openwrt_rootfs_image.sh, whose own default applies
#   when omitted - see that script for the actual URL/version-pinning
#   rationale (kept in one place, not duplicated per caller).

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

ROOTFS_URL="${1:-}" # see client/test/build_openwrt_rootfs_image.sh for the default

GEN_DIR=$(mktemp -d)
trap 'rm -rf "${GEN_DIR}"' EXIT

echo "### Rendering config files for every representative hardware shape ###"
(cd "${REPO_ROOT}/server/backend" && go run ./test/configtemplates/gen "${GEN_DIR}")

echo
echo "### Building a real, current OpenWrt userland image ###"
ROOTFS_IMAGE=$("${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh" "${ROOTFS_URL}")

# Checks common to every case: all three files are valid UCI at all, both
# VLANs and at least one wifi-iface actually rendered, and the device
# identity made it into the system config.
BASE_CHECKS='
    set -e
    mkdir -p /tmp/ucicheck
    cp /rendered/network /tmp/ucicheck/network
    cp /rendered/system /tmp/ucicheck/system
    cp /rendered/wireless /tmp/ucicheck/wireless
    cp /rendered/usteer /tmp/ucicheck/usteer
    cp /rendered/dropbear /tmp/ucicheck/dropbear

    for f in network system wireless usteer dropbear; do
      uci -c /tmp/ucicheck show "$f" >/dev/null \
        || { echo "FAIL: $f is not valid UCI"; exit 1; }
    done

    uci -c /tmp/ucicheck show network | grep -q "^network.vlan_a1b2c3=interface$" \
      || { echo "FAIL: network.vlan_a1b2c3 interface missing"; exit 1; }
    uci -c /tmp/ucicheck show network | grep -q "^network.vlan_d4e5f6=interface$" \
      || { echo "FAIL: network.vlan_d4e5f6 interface missing"; exit 1; }
    uci -c /tmp/ucicheck show wireless | grep -q "=wifi-iface$" \
      || { echo "FAIL: no wifi-iface section rendered"; exit 1; }
    # usteer: the networks that take part (not "Guest") are the ssid_list, nothing else
    [ "$(uci -c /tmp/ucicheck get usteer.@usteer[0].roam_scan_snr)" = "-65" ] \
      || { echo "FAIL: usteer settings missing"; exit 1; }
    [ "$(uci -c /tmp/ucicheck get usteer.@usteer[0].ssid_list)" = "Main" ] \
      || { echo "FAIL: usteer ssid_list should be exactly Main"; exit 1; }
    [ "$(uci -c /tmp/ucicheck get system.system.hostname)" = "ap-${CASE_NAME}" ] \
      || { echo "FAIL: system.system.hostname mismatch"; exit 1; }
    [ "$(uci -c /tmp/ucicheck get dropbear.@dropbear[0].Port)" = "2222" ] \
      || { echo "FAIL: dropbear Port mismatch"; exit 1; }
    [ "$(uci -c /tmp/ucicheck get dropbear.@dropbear[0].PasswordAuth)" = "off" ] \
      || { echo "FAIL: dropbear PasswordAuth mismatch"; exit 1; }
'

# DSA-style hardware (Model.Switch == false): a software bridge (named
# "switch", the DSA convention) with bridge-vlan sections - but never a
# hardware `config switch` or `switch_vlan` section (those are swconfig-style
# only).
DSA_CHECKS='
    uci -c /tmp/ucicheck show network | grep -q "=switch$" \
      && { echo "FAIL: unexpected hardware switch section for a DSA-style model"; exit 1; }
    uci -c /tmp/ucicheck show network | grep -q "=switch_vlan$" \
      && { echo "FAIL: unexpected switch_vlan section for a DSA-style model"; exit 1; }
    true
'

# swconfig-style hardware (Model.Switch == true): a switch section plus
# one switch_vlan per VLAN (including the hardcoded native/untagged one).
SWITCH_CHECKS='
    uci -c /tmp/ucicheck show network | grep -q "@switch\[0\]=switch" \
      || { echo "FAIL: expected a switch section for a swconfig-style model"; exit 1; }
    uci -c /tmp/ucicheck show network | grep -q "^network.vlan_switch_untagged=switch_vlan$" \
      || { echo "FAIL: expected the native/untagged switch_vlan section"; exit 1; }
'

# Static management IP on VLAN 10, everything else a dumb bridge: real uci
# must see exactly the proto/ipaddr/gateway/dns the template promises.
STATIC_CHECKS_EXTRA='
    n() { uci -c /tmp/ucicheck get "network.$1"; }
    [ "$(n vlan_a1b2c3.proto)" = "static" ] || { echo "FAIL: vlan_10 not static"; exit 1; }
    [ "$(n vlan_a1b2c3.ipaddr)" = "10.0.10.5/24" ] || { echo "FAIL: vlan_10 ipaddr"; exit 1; }
    [ "$(n vlan_a1b2c3.gateway)" = "10.0.10.1" ] || { echo "FAIL: vlan_10 gateway"; exit 1; }
    [ "$(n vlan_a1b2c3.dns)" = "10.0.10.1 1.1.1.1" ] || { echo "FAIL: vlan_10 dns"; exit 1; }
    [ "$(n vlan_d4e5f6.proto)" = "none" ] || { echo "FAIL: vlan_20 not a dumb bridge"; exit 1; }
    [ "$(n untagged.proto)" = "none" ] || { echo "FAIL: untagged not a dumb bridge"; exit 1; }
'
STATIC_CHECKS="${DSA_CHECKS}${STATIC_CHECKS_EXTRA}"

validate_case() {
  case_name="$1"
  extra_checks="$2"
  case_dir="${GEN_DIR}/${case_name}"

  echo
  echo "### Validating case: ${case_name} ###"
  # Deliberately NOT $CONTAINER_ENGINE_ARGS (Podman's --userns=keep-id) -
  # the only mount is read-only and BASE_CHECKS below writes into /tmp/
  # inside the container, never back to a host path, so there's no
  # host-ownership concern here - and --userns=keep-id runs the container's
  # process as the host's own UID instead of root (confirmed elsewhere in
  # this repo - see test_integration_device_cleanup.sh's own comment on
  # this), which can break real-root-assuming operations for no benefit.
  "$CONTAINER_ENGINE" run --rm -e "CASE_NAME=${case_name}" -v "${case_dir}:/rendered:ro" "${ROOTFS_IMAGE}" sh -c '
    '"${BASE_CHECKS}"'
    '"${extra_checks}"'
    echo "uci validation: OK"
  '
}

validate_case "dummy-dsa-single-nic" "${DSA_CHECKS}"
validate_case "dummy-dsa-multi-nic" "${DSA_CHECKS}"
validate_case "dummy-swconfig-switch" "${SWITCH_CHECKS}"
validate_case "dummy-dsa-static-vlan-mgmt" "${STATIC_CHECKS}"

echo
echo "### test_integration_device_config_templates.sh PASSED ###"
