#!/usr/bin/env bash
# Validates the committed apk/ repository - the exact content served to end-users
# from the public mirrors - against a throwaway, real OpenWrt userland (built via
# client/test/build_openwrt_rootfs_image.sh, shared with the other device tests).
# No package is rebuilt here: this checks what is actually in apk/, so a
# broken/unsigned/missing entry is caught before it reaches users.
#
# apk/signing.crt (the project-default signing key) is the ONLY key trusted, so a
# successful `apk update` + `apk add` proves packages.adb is a valid, signed index
# and every *.apk is valid, correctly-signed and installable. Packages are
# installed from the repo (not a local file), so this exercises the end-user path.
#
# Usage: scripts/dev/test_integration_device_apk_repo.sh [openwrt-rootfs-url]
#   openwrt-rootfs-url is forwarded as-is to client/test/build_openwrt_rootfs_image.sh
#   (its default applies when omitted).

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

ROOTFS_URL="${1:-}"
APK_DIR="${REPO_ROOT}/apk"
SIGNING_PUB="${APK_DIR}/signing.crt"
CONTAINER_NETWORK="${CONTAINER_NETWORK:-host}"

if [ ! -f "${SIGNING_PUB}" ]; then
  echo "ERROR: apk/signing.crt not found" >&2
  exit 1
fi
if [ ! -f "${APK_DIR}/packages.adb" ]; then
  echo "ERROR: apk/packages.adb not found" >&2
  exit 1
fi

echo "### Building a real, current OpenWrt userland image ###"
ROOTFS_IMAGE=$("${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh" "${ROOTFS_URL}")

echo "### Serving the committed apk/ repo locally ###"
HTTP_PORT=18102
python3 -m http.server "${HTTP_PORT}" --directory "${APK_DIR}" >/tmp/test_apk_repo_httpd.log 2>&1 &
HTTPD_PID=$!
trap 'kill "${HTTPD_PID}" >/dev/null 2>&1 || true' EXIT
sleep 1

echo "### Verifying: index signature, package signatures, installability ###"
# Deliberately NOT $CONTAINER_ENGINE_ARGS (Podman's --userns=keep-id): apk
# install needs a real root session inside the container.
"$CONTAINER_ENGINE" run --rm --network="$CONTAINER_NETWORK" \
  -e HTTP_PORT="${HTTP_PORT}" \
  -v "${SIGNING_PUB}:/etc/apk/keys/controller-agent.pem:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    set -e
    mkdir -p /var/lock

    echo "http://127.0.0.1:'"${HTTP_PORT}"'/packages.adb" > /etc/apk/repositories.d/controller-agent.list

    echo "--- apk update (packages.adb must be a valid index signed by apk/signing.crt) ---"
    apk update >/dev/null || { echo "FAIL: apk update failed - packages.adb is invalid or not signed by apk/signing.crt"; exit 1; }

    echo "--- both packages must be listed in the index ---"
    apk list controller-agent 2>/dev/null | grep -q . || { echo "FAIL: controller-agent not listed in packages.adb"; exit 1; }
    apk list controller-agent-bootstrap 2>/dev/null | grep -q . || { echo "FAIL: controller-agent-bootstrap not listed in packages.adb"; exit 1; }

    echo "--- apk add (packages must be valid, signed and installable) ---"
    apk add controller-agent controller-agent-bootstrap >/dev/null || { echo "FAIL: apk add failed - packages are invalid, unsigned or not installable"; exit 1; }

    apk info -e controller-agent >/dev/null || { echo "FAIL: controller-agent not installed"; exit 1; }
    apk info -e controller-agent-bootstrap >/dev/null || { echo "FAIL: controller-agent-bootstrap not installed"; exit 1; }
    # controller-agent.lua is 600 (run via the eco interpreter, not executed
    # directly); the bootstrap init script and reinstall script are 755.
    [ -r /usr/sbin/controller-agent.lua ] || { echo "FAIL: controller-agent.lua missing"; exit 1; }
    [ -x /etc/init.d/controller-agent-bootstrap ] || { echo "FAIL: controller-agent-bootstrap init script missing/not executable"; exit 1; }
    [ -x /usr/sbin/controller-agent-bootstrap.sh ] || { echo "FAIL: controller-agent-bootstrap.sh missing/not executable"; exit 1; }

    echo "apk repo: OK"
  '

echo
echo "### test_integration_device_apk_repo.sh PASSED ###"
