#!/usr/bin/env bash
# Builds the client apk-package fresh (scripts/build_device_package.sh) and runs
# the *parts of a firmware upgrade that are faithful inside a container* against
# a throwaway, real OpenWrt userland (built via
# client/test/build_openwrt_rootfs_image.sh - shared with the other
# scripts/dev/test_integration_device_*.sh). A real flash/reboot cannot be
# represented in a container (sysupgrade would try to write the flash), so this
# tests the device-side steps around the flash - the ones a bug would actually
# live in - not the flash itself. That boundary is deliberate; the full
# orchestration is covered by the agent's Lua unit tests
# (client/test/test-controller-agent.lua) with a fake shell.
#
# Four checks, all against the real busybox apk/curl/sha256sum/sysupgrade and the
# real built controller-agent package served from a local HTTP feed:
#
#   1. Pre-flight (the agent's `preflight_repo_script`): the apk repo is
#      configured, reachable and can offer `controller-agent` - the exact
#      guarantee the firstboot reinstall depends on, checked *before* flashing.
#   2. Download + sha256 verify: `curl` the firmware image from the controller
#      (here the local HTTP server) and verify its sha256 - the agent's
#      download/verify steps (curl is a controller-agent dependency).
#   3. `sysupgrade -T` incompatibility: a deliberately invalid image must be
#      refused (non-zero exit) - the mechanism the agent uses to detect a
#      non-keepable / wrong image *before* flashing anything.
#   4. Firstboot reinstall (the reconnect guarantee): run the real
#      /usr/sbin/controller-agent-reinstall.sh against the local feed and verify
#      it reinstalls the agent after the "sysupgrade dropped it" state.
#
# Usage: scripts/dev/test_integration_device_upgrade.sh [openwrt-rootfs-url]
#   openwrt-rootfs-url is forwarded as-is to
#   client/test/build_openwrt_rootfs_image.sh, whose own default applies
#   when omitted - see that script for the actual URL/version-pinning rationale.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

ROOTFS_URL="${1:-}" # see client/test/build_openwrt_rootfs_image.sh for the default
PKG_DIR="${REPO_ROOT}/build/pkg"
SIGNING_PUB="${REPO_ROOT}/dev/certs/apk-repo-signing.pub"
REINSTALL_SCRIPT="${REPO_ROOT}/client/package/controller-agent/files/usr/sbin/controller-agent-reinstall.sh"

if [ ! -f "${SIGNING_PUB}" ]; then
  echo "ERROR: apk repo-signing keypair not found - run scripts/dev/init_dev.sh (or scripts/dev/generate_apk_signing_key.sh) first"
  exit 1
fi
if [ ! -f "${REINSTALL_SCRIPT}" ]; then
  echo "ERROR: reinstall script not found at ${REINSTALL_SCRIPT}"
  exit 1
fi

echo "### Building the package fresh ###"
"${REPO_ROOT}/scripts/build_device_package.sh"

APK_NAME=$(basename "$(find "${PKG_DIR}" -maxdepth 1 -name 'controller-agent*.apk' | head -1)")
if [ -z "${APK_NAME}" ]; then
  echo "ERROR: no controller-agent*.apk found in ${PKG_DIR} after build"
  exit 1
fi

# The version file the reinstall hook reads after a sysupgrade (keep.d preserves
# /usr/lib/controller-agent/version, which the Makefile writes as PKG_VERSION).
# Read from the Makefile so this test tracks version bumps automatically.
AGENT_VERSION=$(sed -n 's/^PKG_VERSION:=//p' "${REPO_ROOT}/client/package/controller-agent/Makefile" | tr -d '[:space:]')

echo
echo "### Building a real, current OpenWrt userland image ###"
ROOTFS_IMAGE=$("${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh" "${ROOTFS_URL}")

# Stage a single directory that is served as BOTH the apk repo feed and the
# firmware source (the controller would normally serve the firmware from its own
# HTTPS listener; the local HTTP server stands in for it here).
STAGE_DIR=$(mktemp -d)
cp "${PKG_DIR}/packages.adb" "${STAGE_DIR}/packages.adb"
cp "${PKG_DIR}/${APK_NAME}" "${STAGE_DIR}/${APK_NAME}"
head -c 1048576 /dev/urandom > "${STAGE_DIR}/fw.bin"
printf 'this is not a valid sysupgrade image\n' > "${STAGE_DIR}/garbage.bin"
FW_SHA256=$(sha256sum "${STAGE_DIR}/fw.bin" | awk '{print $1}')

HTTP_PORT=18101
python3 -m http.server "${HTTP_PORT}" --directory "${STAGE_DIR}" >/tmp/test_integration_device_upgrade_httpd.log 2>&1 &
HTTPD_PID=$!
trap 'kill "${HTTPD_PID}" >/dev/null 2>&1 || true; rm -rf "${STAGE_DIR}"' EXIT
sleep 1

echo
# Deliberately NOT $CONTAINER_ENGINE_ARGS (Podman's --userns=keep-id) here - see
# test_integration_device_cleanup.sh: apk install and writing /etc/... need a
# real root session inside the container, which --userns=keep-id breaks.
echo "### pre-flight, download+sha256, sysupgrade -T, reinstall - one real device session ###"
"$CONTAINER_ENGINE" run --rm --network=host \
  -v "${SIGNING_PUB}:/etc/apk/keys/apk-repo-signing.pub:ro" \
  -v "${REINSTALL_SCRIPT}:/tmp/reinstall.sh:ro" \
  -e HTTP_PORT="${HTTP_PORT}" \
  -e FW_SHA256="${FW_SHA256}" \
  -e AGENT_VERSION="${AGENT_VERSION}" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    set -e
    mkdir -p /var/lock

    # The repo feed every check below relies on.
    echo "http://127.0.0.1:${HTTP_PORT}/packages.adb" > /etc/apk/repositories.d/controller-agent.list

    echo "--- Check 1: pre-flight (repo reachable + controller-agent available) ---"
    repo=$(cat /etc/apk/repositories.d/controller-agent.list 2>/dev/null | head -n1)
    [ -n "$repo" ] || { echo "FAIL: no apk repo configured"; exit 1; }
    apk update >/dev/null 2>&1 || { echo "FAIL: apk repo unreachable"; exit 1; }
    apk list controller-agent 2>/dev/null | grep -q . || { echo "FAIL: controller-agent not available in repo"; exit 1; }
    echo "pre-flight: OK"

    echo "--- Check 2: curl download + sha256 verify ---"
    apk add curl >/dev/null 2>&1 || { echo "FAIL: curl (a controller-agent dependency) could not be installed"; exit 1; }
    curl -fsSL -o /tmp/fw.bin "http://127.0.0.1:${HTTP_PORT}/fw.bin" || { echo "FAIL: firmware download failed"; exit 1; }
    got=$(sha256sum /tmp/fw.bin | awk "{print \$1}")
    [ "$got" = "${FW_SHA256}" ] || { echo "FAIL: sha256 mismatch (got $got, want ${FW_SHA256})"; exit 1; }
    echo "download + sha256: OK"

    echo "--- Check 3: sysupgrade -T refuses an invalid image ---"
    curl -fsSL -o /tmp/garbage.bin "http://127.0.0.1:${HTTP_PORT}/garbage.bin" || { echo "FAIL: could not fetch the invalid image fixture"; exit 1; }
    sysupgrade -T /tmp/garbage.bin >/tmp/sysupgrade-t.out 2>&1 && {
      echo "FAIL: sysupgrade -T accepted an image it should have refused:"; cat /tmp/sysupgrade-t.out; exit 1
    }
    echo "sysupgrade -T refused the invalid image: $(head -n1 /tmp/sysupgrade-t.out)"

    echo "--- Check 4: firstboot reinstall brings the agent back ---"
    # The reinstall script and the version file are what keep.d preserves across
    # the flash; the package itself is (simulated as) gone.
    cp /tmp/reinstall.sh /usr/sbin/controller-agent-reinstall.sh
    chmod 755 /usr/sbin/controller-agent-reinstall.sh
    mkdir -p /usr/lib/controller-agent
    echo "${AGENT_VERSION}" > /usr/lib/controller-agent/version
    apk info -e controller-agent >/dev/null 2>&1 && { echo "FAIL: precondition - controller-agent is already installed"; exit 1; }
    # Shorten the network-wait/retry loops (unit-tested separately) so this never
    # waits real minutes; the reinstall logic under test is the apk add itself.
    NETWORK_WAIT_TRIES=5 NETWORK_WAIT_SEC=0 REINSTALL_TRIES=3 REINSTALL_RETRY_SEC=1 /usr/sbin/controller-agent-reinstall.sh
    apk info -e controller-agent 2>/dev/null | grep -q . || { echo "FAIL: reinstall script did not install controller-agent"; exit 1; }
    echo "reinstall: OK"

    echo "all upgrade checks: OK"
  '

echo
echo "### test_integration_device_upgrade.sh PASSED ###"
