#!/usr/bin/env bash
# Builds the client apk-package fresh (scripts/build_device_package.sh) and
# actually installs it inside a throwaway, real OpenWrt userland container -
# the same way its functionality was manually verified before this script
# existed. Five checks:
#
#   1. Install from a local file (apk add <path>.apk) - the simplest path,
#      e.g. copying build/pkg/ onto a device's /tmp/.
#   2. Install via a served custom feed - the package-manager half of what
#      a real onboarding command does (write a packages.adb URL to
#      /etc/apk/repositories.d/, then `apk update && apk add`). build/pkg/
#      is served locally over HTTP.
#   3. The full onboarding flow via the built setup.sh (see
#      internal/onboarding.BuildOnboardingCommand/SetupScriptURL and
#      apk/setup.sh) - trust the repo key, register the feed, install
#      the package, then parse a synthetic base64 config blob (matching
#      internal/onboarding.BuildConfigBlob's real format) piped on stdin
#      into it, same as a real device receives (and that `sysupgrade -l`
#      would keep the identity + repo it wrote). Asserts the UCI config and
#      certs it writes actually match what was piped in, not just that the
#      package installs. Uses the real, build_device_package.sh-produced
#      setup.sh (repo-signing pubkey already baked in) with only its
#      REPO_APK swapped to the local test server - the pubkey trust and
#      blob-parsing/file-layout logic under test are exactly what
#      production runs.
#   4. Disk-space budget (device_requirements.txt): measures the clean
#      rootfs, re-runs the exact same onboarding flow as Check 3, measures
#      again, and fails if the difference exceeds the documented DISK=
#      budget - see its own comment below for why the measurement isn't
#      just a blanket `du -sk /`.
#   5. A failing onboarding (wrong passphrase): setup.sh must exit non-zero with
#      a clear message and leave NOTHING configured - no certs, no connect_id
#      in the UCI config, and the onboarding-only
#      packages removed again (its EXIT trap runs on failure too).
#
# Checks 1-3 all trust this project's own apk-repo-signing public key first
# (see scripts/dev/generate_apk_signing_key.sh) - exactly what a real
# onboarding command does - so all three install with NO --allow-untrusted,
# proving the real signing setup works end-to-end, not just that install
# is *possible* with trust disabled.
#
# Checks 1-2 assert: the install itself succeeds (dependencies resolve),
# every installed file is present with the expected permissions (the init
# script and the cleanup cron script must be executable - see CHANGELOG.md for the real
# bug this catches), the agent's lua-eco modules are installed and every
# lua-eco/cjson dependency the package declares actually resolves and loads
# (`eco` can require them), the test hooks were stripped from the shipped
# agent, and the init script can actually be enabled. Check 3 additionally
# asserts the UCI config/cert content and permissions, that the
# onboarding-only packages are gone afterwards, and that OpenSSL was never
# installed (the whole point of the lua-eco/mbedTLS move, CHANGELOG.md v0.0.43).
#
# Usage: scripts/dev/test_client_package_install.sh [openwrt-rootfs-url]
#   openwrt-rootfs-url is forwarded as-is to
#   client/test/build_openwrt_rootfs_image.sh, whose own default applies
#   when omitted - see that script for the actual URL/version-pinning
#   rationale (kept in one place, not duplicated per caller).

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

ROOTFS_URL="${1:-}" # see client/test/build_openwrt_rootfs_image.sh for the default
PKG_DIR="${REPO_ROOT}/build/pkg"
SIGNING_PUB="${REPO_ROOT}/dev/certs/apk-repo-signing.pub"

if [ ! -f "${SIGNING_PUB}" ]; then
  echo "ERROR: apk repo-signing keypair not found - run scripts/dev/init_dev.sh (or scripts/dev/generate_apk_signing_key.sh) first"
  exit 1
fi

echo "### Building the package fresh ###"
"${REPO_ROOT}/scripts/build_device_package.sh"

AGENT_APK=$(basename "$(find "${PKG_DIR}" -maxdepth 1 -name 'controller-agent-[0-9]*.apk' | head -1)")
BOOTSTRAP_APK=$(basename "$(find "${PKG_DIR}" -maxdepth 1 -name 'controller-agent-bootstrap*.apk' | head -1)")
if [ -z "${AGENT_APK}" ]; then
  echo "ERROR: no controller-agent*.apk found in ${PKG_DIR} after build"
  exit 1
fi
if [ -z "${BOOTSTRAP_APK}" ]; then
  echo "ERROR: no controller-agent-bootstrap*.apk found in ${PKG_DIR} after build"
  exit 1
fi

echo
echo "### Building a real, current OpenWrt userland image (real repo, not the stale openwrt/rootfs Docker Hub images) ###"
ROOTFS_IMAGE=$("${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh" "${ROOTFS_URL}")

# The same install-time assertions, run for both checks below. Trusting
# the repo-signing key is mounted in as a step here too (not baked into
# the assertion script) since it must happen before `apk update`/`apk add`.
VERIFY_SCRIPT='
  set -e
  apk info -e controller-agent >/dev/null || { echo "FAIL: controller-agent not installed"; exit 1; }
  for f in /etc/init.d/controller-agent /usr/sbin/controller-agent-cleanup.sh; do
    [ -x "$f" ] || { echo "FAIL: $f is not executable"; exit 1; }
  done
  [ ! -e /usr/sbin/controller-agent-cmd-wrapper.sh ] || { echo "FAIL: the removed cmd-wrapper is still installed"; exit 1; }
  [ -r /usr/sbin/controller-agent.lua ] || { echo "FAIL: controller-agent.lua missing"; exit 1; }
  for f in /usr/lib/lua/5.4/controller-agent-mqtt.lua /usr/lib/lua/5.4/controller-agent-json.lua; do
    [ -r "$f" ] || { echo "FAIL: $f missing"; exit 1; }
  done
  # the Makefile'"'"'s DEPENDS must really provide everything the agent loads at runtime
  eco -e "require(\"controller-agent-mqtt\"); require(\"controller-agent-json\"); require(\"eco.mqtt\"); require(\"eco.ssl\"); require(\"eco.dns\"); require(\"eco.ubus\"); require(\"eco.uci\"); require(\"eco.sys\")" \
    || { echo "FAIL: the agent'"'"'s modules or a lua-eco/cjson dependency cannot be loaded"; exit 1; }
  if grep -q "_for_testing\|TEST-ONLY" /usr/sbin/controller-agent.lua; then
    echo "FAIL: test hooks were not stripped from the shipped agent"; exit 1
  fi
  [ -r /etc/config/controller-agent ] || { echo "FAIL: default UCI config missing"; exit 1; }
  /etc/init.d/controller-agent enable
  echo "install checks: OK"
'

echo
echo "### Check 1: install from a local file (no --allow-untrusted) ###"
"$CONTAINER_ENGINE" run --rm \
  -v "${PKG_DIR}:/tmp/pkg:ro" \
  -v "${SIGNING_PUB}:/etc/apk/keys/apk-repo-signing.pub:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c "
    set -e
    mkdir -p /var/lock
    apk add "/tmp/pkg/${AGENT_APK}" "/tmp/pkg/${BOOTSTRAP_APK}"
    ${VERIFY_SCRIPT}
  "

echo
echo "### Check 2: install via a served custom feed (mirrors the real onboarding command) ###"
HTTP_PORT=18099
python3 -m http.server "${HTTP_PORT}" --directory "${PKG_DIR}" >/tmp/test_client_package_install_httpd.log 2>&1 &
HTTPD_PID=$!
trap 'kill "${HTTPD_PID}" >/dev/null 2>&1 || true' EXIT
sleep 1

"$CONTAINER_ENGINE" run --rm --network=host \
  -e HTTP_PORT="${HTTP_PORT}" \
  -v "${SIGNING_PUB}:/etc/apk/keys/apk-repo-signing.pub:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    set -e
    mkdir -p /var/lock

    echo "http://127.0.0.1:'"${HTTP_PORT}"'/packages.adb" > /etc/apk/repositories.d/controller-agent.list
    apk update >/dev/null
    apk add controller-agent
    '"${VERIFY_SCRIPT}"'
  '

echo
echo "### Check 3: full onboarding flow via setup.sh (blob parsing, cert layout, UCI config, apk trust+install) ###"
# The real, build_device_package.sh-produced setup.sh, used verbatim - it is
# generic now: the repo URL / signing pubkey / compat line ride in the
# (encrypted) config blob below, not baked into the script. The blob's
# repo_url points at the local test server (mirrors Check 2's own local-feed
# substitution), which is inherently untestable without DNS/TLS spoofing.
# Everything else (pubkey trust, blob parsing, cert/config layout) is the
# exact logic that ships.
TEST_SETUP_SCRIPT=$(mktemp)
cp "${PKG_DIR}/setup.sh" "${TEST_SETUP_SCRIPT}"

# A synthetic config blob in the exact format internal/onboarding.
# BuildConfigBlob produces, gzipped then encrypted the same way
# internal/onboarding.BuildOnboardingCommand embeds it (gzip, then
# AES-256/CBC, PBKDF2, base64 - the OpenSSL-CLI container format
# internal/util.EncryptAES256OpenSSL produces). The blob is deliberately made
# here with the host's real `openssl enc`, an implementation independent of
# both the Go code and the device: apk/setup.sh's decrypt_config
# (base64 -d, PBKDF2 in lua-eco, uencrypt, zcat - no OpenSSL on the device)
# has to reverse it. See internal/onboarding/onboarding_test.go for the Go-side
# format guarantee and scripts/dev/test_integration_device_decrypt.sh for the
# decrypt against a blob from the real controller.
#
# fake_pem_field <label> <byte-count> - random (not repeated-character)
# filler of roughly a real cert/key's own size: high-entropy, so it survives
# gzip the way real PEM content does (a repeated-character placeholder of
# the same nominal size compresses away to almost nothing, silently
# shrinking the actual encrypted blob back down past the bug below without
# looking like it). The random bytes go through their own base64 pass
# first, not embedded raw: CONFIG_BLOB below is parsed line-by-line
# (get_field's `sed -n "s/^$1=//p"`), and raw random bytes could otherwise
# happen to contain a literal newline, corrupting that parse.
fake_pem_field() {
  { printf '%s' "$1"; head -c "$2" /dev/urandom | base64 -w0; } | base64 -w0
}

# Sized to a realistic cert-bearing blob (> ~1.4KB of base64, on ONE line -
# what EncryptAES256OpenSSL produces, as the onboarding command must be
# copy-pastable as one line). That size once exposed a real bug in the old
# `openssl enc -a -d` based decrypt (it failed on long unwrapped base64 input;
# see CHANGELOG.md's apk/setup.sh fix) which tiny placeholders never reached;
# it stays this size so any decrypt keeps being exercised the way real
# onboarding commands look.
# The repo values setup.sh needs after decrypting: the local feed (Check 2's
# HTTP server), the real dev repo-signing pubkey, and the compatibility line
# the built package's version falls under (derived from the built .apk, not
# hardcoded, so it can't drift from PKG_VERSION like it did).
REPO_PUBKEY_B64=$(base64 -w0 < "${SIGNING_PUB}")
AGENT_COMPAT=$(printf '%s' "${AGENT_APK}" | sed -n 's/^controller-agent-\([0-9]*\.[0-9]*\)\..*/\1/p')
[ -n "${AGENT_COMPAT}" ] || { echo "ERROR: could not derive the compat line from ${AGENT_APK}"; exit 1; }
CONFIG_BLOB="server=openwrt.internal
server_port=8883
connect_id=test-connect-id
connect_key=test-connect-key
ca_cert=$(fake_pem_field 'FAKE CA CERT ' 650)
client_cert=$(fake_pem_field 'FAKE CLIENT CERT ' 450)
client_key=$(fake_pem_field 'FAKE CLIENT KEY ' 180)
repo_url=http://127.0.0.1:${HTTP_PORT}
repo_pubkey_b64=${REPO_PUBKEY_B64}
agent_compat=${AGENT_COMPAT}
"
TEST_PASSPHRASE="test-onboarding-passphrase"
# -A: single line, no 64-column wraps - matches EncryptAES256OpenSSL's own
# base64.StdEncoding output exactly, which is what actually gets embedded
# in a real onboarding command (a single `echo ... | sh` shell argument).
CONFIG_BLOB_ENC=$(printf '%s' "${CONFIG_BLOB}" | gzip -c | openssl enc -aes256 -pbkdf2 -a -A -e -k "${TEST_PASSPHRASE}")

"$CONTAINER_ENGINE" run --rm --network=host \
  -e CONFIG_BLOB_ENC="${CONFIG_BLOB_ENC}" \
  -e ONBOARDING_PASSPHRASE="${TEST_PASSPHRASE}" \
  -v "${TEST_SETUP_SCRIPT}:/tmp/setup.sh:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    set -e
    mkdir -p /var/lock
    apk add curl >/dev/null

    echo "$CONFIG_BLOB_ENC" | sh /tmp/setup.sh
    '"${VERIFY_SCRIPT}"'

    [ "$(uci -c /etc/config get controller-agent.main.connect_id)" = "test-connect-id" ] \
      || { echo "FAIL: connect_id missing/wrong in generated UCI config"; exit 1; }
    [ "$(uci -c /etc/config get controller-agent.main.server)" = "openwrt.internal" ] \
      || { echo "FAIL: server missing/wrong in generated UCI config"; exit 1; }
    case "$(cat /etc/controller-agent/certs/ca.crt)" in
      "FAKE CA CERT "*) ;;
      *) echo "FAIL: ca.crt content does not match what was piped in"; exit 1 ;;
    esac
    # All cert files are trust/identity material and must be root-only (600):
    # an unprivileged user must not be able to read the key or replace the certs.
    for f in /etc/controller-agent/certs/ca.crt /etc/controller-agent/certs/client.crt /etc/controller-agent/certs/client.key; do
      find "$f" -perm 600 | grep -q . || { echo "FAIL: $f is not 600"; exit 1; }
    done
    find /etc/controller-agent/certs -maxdepth 0 -perm 700 | grep -q . \
      || { echo "FAIL: /etc/controller-agent/certs is not 700"; exit 1; }
    for p in coreutils-base64 coreutils-stty uencrypt-mbedtls lua-eco-hmac lua-eco-sha256; do
      if apk info -e "$p" | grep -q .; then echo "FAIL: onboarding-only package $p is still installed"; exit 1; fi
    done
    # curl is a permanent controller-agent dependency (firmware downloads), so it
    # must still be present after the onboarding cleanup.
    apk info -e curl | grep -q . || { echo "FAIL: curl is not installed (expected as a controller-agent dependency)"; exit 1; }
    if apk info -e libopenssl3 libcrypto3 openssl-util | grep -q .; then
      echo "FAIL: OpenSSL is installed on the device"; exit 1
    fi
    # a firmware upgrade must keep the identity and the repo (lib/upgrade/keep.d/controller-agent-bootstrap)
    # ... but not the task/backup state, which belongs to the old firmware
    mkdir -p /etc/controller-agent/tasks && touch /etc/controller-agent/tasks/config_keeptest
    sysupgrade -l > /tmp/keep
    if grep -q "^/etc/controller-agent/tasks/" /tmp/keep; then
      echo "FAIL: sysupgrade would keep the agent task state:"; cat /tmp/keep; exit 1
    fi
    rm -f /etc/controller-agent/tasks/config_keeptest
    for f in /etc/config/controller-agent /etc/controller-agent/certs/ca.crt /etc/controller-agent/certs/client.crt \
             /etc/controller-agent/certs/client.key /etc/apk/keys/controller-agent.pem \
             /etc/apk/repositories.d/controller-agent.list \
             /etc/init.d/controller-agent-bootstrap \
             /etc/rc.d/S98controller-agent-bootstrap \
             /usr/sbin/controller-agent-bootstrap.sh; do
      grep -qx "$f" /tmp/keep || { echo "FAIL: sysupgrade would not keep $f:"; cat /tmp/keep; exit 1; }
    done
    # /etc/apk/world must NOT be kept: its stale base-files/kernel pins from the
    # old firmware conflict with the new image and break apk add.
    if grep -qx "/etc/apk/world" /tmp/keep; then
      echo "FAIL: sysupgrade would keep the stale /etc/apk/world:"; cat /tmp/keep; exit 1
    fi
    # /etc/ssl/certs/ca-certificates.crt must NOT be kept: freezing the system
    # CA bundle would break apk update against the official feeds once upstream
    # CAs rotate (the bundle shipped with the new image must stay in place).
    if grep -qx "/etc/ssl/certs/ca-certificates.crt" /tmp/keep; then
      echo "FAIL: sysupgrade would keep the system CA bundle:"; cat /tmp/keep; exit 1
    fi
    echo "onboarding flow checks: OK"
  '

echo
echo "### Check 4: disk-space budget (device_requirements.txt) ###"
# Compares how much *additional* persistent storage the full onboarding
# flow (apk-trust + the onboarding-only packages - coreutils-base64/-stty,
# uencrypt-mbedtls, the lua-eco hash modules - which setup.sh removes again, +
# controller-agent and its lua-eco dependencies incl. curl + certs/config -
# exactly Check 3's own flow) consumes
# against the budget documented in device_requirements.txt's DISK= line.
# This is a delta, not the rootfs image's own absolute size: the base
# rootfs tarball itself is unrelated to what this project adds, and the
# whole point of device_requirements.txt is a budget for *our* footprint.
REQUIREMENTS_FILE="${REPO_ROOT}/device_requirements.txt"
if [ ! -f "${REQUIREMENTS_FILE}" ]; then
  echo "ERROR: ${REQUIREMENTS_FILE} not found"
  exit 1
fi
DISK_LIMIT_RAW=$(grep -E '^DISK=' "${REQUIREMENTS_FILE}" | head -1 | cut -d= -f2 | tr -d ' \t\r\n')
if [ -z "${DISK_LIMIT_RAW}" ]; then
  echo "ERROR: no DISK= line found in ${REQUIREMENTS_FILE}"
  exit 1
fi

# parse_size_to_kb "3MB" -> 3072 - binary units (1 MB = 1024 KB), matching
# `du -sk`'s own 1024-byte blocks. A bare number with no unit is treated as
# MB (the unit device_requirements.txt actually uses today).
parse_size_to_kb() {
  raw="$1"
  num=$(echo "${raw}" | grep -oE '^[0-9]+')
  unit=$(echo "${raw}" | grep -oE '[A-Za-z]+$' | tr '[:lower:]' '[:upper:]')
  if [ -z "${num}" ]; then
    echo "ERROR: could not parse a number out of '${raw}'" >&2
    exit 1
  fi
  case "${unit}" in
    KB|K|KIB) echo "${num}" ;;
    MB|M|MIB|"") echo "$((num * 1024))" ;;
    GB|G|GIB) echo "$((num * 1024 * 1024))" ;;
    B) echo "$((num / 1024))" ;;
    *)
      echo "ERROR: unknown unit '${unit}' in '${raw}' (expected KB/MB/GB)" >&2
      exit 1
      ;;
  esac
}
DISK_LIMIT_KB=$(parse_size_to_kb "${DISK_LIMIT_RAW}")

# MEASURE_DISK_SCRIPT prints only the persistent-storage usage (KB) a real
# OpenWrt device would actually keep on flash: /tmp is tmpfs (RAM, wiped on
# reboot) on real OpenWrt - not flash - and /proc, /sys, /dev are virtual
# filesystems a blanket `du -sk /` would otherwise also try to walk (which
# can hang, or report bogus sizes for virtual files like /proc/kcore).
# Summing every other top-level directory instead avoids both problems and
# keeps the "before" and "after" measurements directly comparable.
MEASURE_DISK_SCRIPT='
  total=0
  for d in /*; do
    case "$d" in
      /tmp|/proc|/sys|/dev) continue ;;
    esac
    [ -e "$d" ] || continue
    sz=$(du -sk "$d" 2>/dev/null | cut -f1)
    total=$((total + sz))
  done
  echo "$total"
'

BEFORE_KB=$("$CONTAINER_ENGINE" run --rm "${ROOTFS_IMAGE}" sh -c "${MEASURE_DISK_SCRIPT}")

# Re-runs Check 3's exact flow (same served feed, same encrypted blob) in a
# fresh container, then measures in the same breath - a separate `--rm`
# container rather than reusing Check 3's (already torn down) since the
# measurement has to happen inside the same running container the install
# happened in, right after it, not from the host.
AFTER_KB=$("$CONTAINER_ENGINE" run --rm --network=host \
  -e CONFIG_BLOB_ENC="${CONFIG_BLOB_ENC}" \
  -e ONBOARDING_PASSPHRASE="${TEST_PASSPHRASE}" \
  -v "${TEST_SETUP_SCRIPT}:/tmp/setup.sh:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c "
    set -e
    mkdir -p /var/lock
    apk add curl >/dev/null
    echo \"\$CONFIG_BLOB_ENC\" | sh /tmp/setup.sh >/dev/null
    ${MEASURE_DISK_SCRIPT}
  ")

DELTA_KB=$((AFTER_KB - BEFORE_KB))

echo "Clean rootfs (persistent storage): ${BEFORE_KB} KB"
echo "After onboarding + controller-agent: ${AFTER_KB} KB"
echo "Additional disk consumed: ${DELTA_KB} KB (budget: ${DISK_LIMIT_KB} KB, from device_requirements.txt: DISK=${DISK_LIMIT_RAW})"

if [ "${DELTA_KB}" -gt "${DISK_LIMIT_KB}" ]; then
  echo "FAIL: onboarding + controller-agent consumed ${DELTA_KB} KB, exceeding the documented budget of ${DISK_LIMIT_KB} KB"
  exit 1
fi
echo "disk-space check: OK"

echo
echo "### Check 5: a wrong passphrase fails clearly and leaves nothing configured ###"
"$CONTAINER_ENGINE" run --rm --network=host \
  -e CONFIG_BLOB_ENC="${CONFIG_BLOB_ENC}" \
  -e ONBOARDING_PASSPHRASE="definitely-not-the-passphrase" \
  -v "${TEST_SETUP_SCRIPT}:/tmp/setup.sh:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    mkdir -p /var/lock
    apk add curl >/dev/null

    if echo "$CONFIG_BLOB_ENC" | sh /tmp/setup.sh >/tmp/out 2>&1; then
      echo "FAIL: setup.sh succeeded with a wrong passphrase"; exit 1
    fi
    grep -q "wrong passphrase" /tmp/out || { echo "FAIL: no clear wrong-passphrase message:"; cat /tmp/out; exit 1; }
    [ ! -e /etc/controller-agent/certs/client.crt ] || { echo "FAIL: certificates were written"; exit 1; }
    [ -z "$(uci -q get controller-agent.main.connect_id)" ] || { echo "FAIL: connect_id was written to the UCI config"; exit 1; }
    # (not asserted: whether the service is enabled or running - the default_postinst of OpenWrt enables and starts
    # the init scripts of a package at install time, before setup.sh configures anything; see docs_dev/client/setup.md)
    for p in coreutils-base64 coreutils-stty uencrypt-mbedtls lua-eco-hmac lua-eco-sha256; do
      if apk info -e "$p" | grep -q .; then echo "FAIL: onboarding-only package $p left behind after a failed onboarding"; exit 1; fi
    done
    echo "failed-onboarding checks: OK"
  '

rm -f "${TEST_SETUP_SCRIPT}"
kill "${HTTPD_PID}" >/dev/null 2>&1 || true
trap - EXIT

echo
echo "### test_client_package_install.sh PASSED ###"
