#!/usr/bin/env bash
# Builds the client apk-package twice - once at an "old" version, once at the
# current version - and runs the *parts of a package-upgrade that are faithful
# inside a container* against a throwaway, real OpenWrt userland (built via
# client/test/build_openwrt_rootfs_image.sh - shared with the other
# scripts/dev/test_integration_device_*.sh).
#
# The package-upgrade task (server/backend/internal/tasks/mgmt) dispatches
# `/etc/init.d/controller-agent-bootstrap upgrade`, which the bootstrap package
# runs (via procd on a real device) as: `apk update && apk upgrade
# controller-agent`, with RAM-heavy services stopped first and the agent
# restarted only when the installed version actually changed. That shell logic
# is exactly where a bug would live, so this tests it against the real busybox
# apk (the Go unit test pins the command string; the shell semantics + apk
# version comparison are exercised here). The procd launch itself is NOT
# exercised - the rootfs container has no procd as PID 1 - so the script's
# `upgrade` mode is run directly; the procd init-script wiring is unit-level.
#
# Checks:
#   1. A no-op upgrade (already up to date) leaves the version unchanged and
#      runs no service actions (RAM stop / agent restart).
#   2. A real upgrade (older version -> current) upgrades the version, stops +
#      restores the RAM-heavy services, and restarts the agent.
#
# To exercise a real upgrade, the package is built twice - once at an "old"
# version (same major.minor line, patch 0) and once at the current version - and
# the two are served from separate feeds; the device starts on the old feed and
# switches to the new one. Service actions are observed via throwaway marker
# scripts (controller-agent's own procd-based init script cannot run inside a
# container), the same stubbing the unit tests use.
#
# Usage: scripts/dev/test_integration_device_package_upgrade.sh [openwrt-rootfs-url]
#   openwrt-rootfs-url is forwarded as-is to
#   client/test/build_openwrt_rootfs_image.sh, whose own default applies when
#   omitted - see that script for the actual URL/version-pinning rationale.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

ROOTFS_URL="${1:-}" # see client/test/build_openwrt_rootfs_image.sh for the default
PKG_DIR="${REPO_ROOT}/build/pkg"
OLD_PKG_DIR="${REPO_ROOT}/build/pkg-old"
SIGNING_PUB="${REPO_ROOT}/dev/certs/apk-repo-signing.pub"
BOOTSTRAP_SCRIPT="${REPO_ROOT}/client/package/controller-agent-bootstrap/files/usr/sbin/controller-agent-bootstrap.sh"

# The current package version (read from the Makefile so the test tracks version
# bumps automatically), and an "old" version in the *same* major.minor line (the
# patch dropped to 0). `apk upgrade` honours the /etc/apk/world compatibility
# pin, so the real-upgrade check has to stay within the current line.
NEW_VERSION=$(sed -n 's/^PKG_VERSION:=//p' "${REPO_ROOT}/client/package/controller-agent/Makefile" | tr -d '[:space:]')
OLD_VERSION=$(printf '%s' "${NEW_VERSION}" | sed -E 's/\.[0-9]+$/.0/')

if [ ! -f "${SIGNING_PUB}" ]; then
  echo "ERROR: apk repo-signing keypair not found - run scripts/dev/init_dev.sh (or scripts/dev/generate_apk_signing_key.sh) first"
  exit 1
fi

echo "### Building the package at the old version (${OLD_VERSION}) ###"
PKG_VERSION_OVERRIDE="${OLD_VERSION}" "${REPO_ROOT}/scripts/build_device_package.sh"
OLD_APK_NAME=$(basename "$(find "${PKG_DIR}" -maxdepth 1 -name 'controller-agent-[0-9]*.apk' | head -1)")
BOOTSTRAP_APK_NAME=$(basename "$(find "${PKG_DIR}" -maxdepth 1 -name 'controller-agent-bootstrap*.apk' | head -1)")
if [ -z "${OLD_APK_NAME}" ]; then
  echo "ERROR: no old controller-agent*.apk found in ${PKG_DIR} after build"
  exit 1
fi
mkdir -p "${OLD_PKG_DIR}"
rm -f "${OLD_PKG_DIR}"/controller-agent*.apk "${OLD_PKG_DIR}"/packages.adb
cp "${PKG_DIR}/packages.adb" "${OLD_PKG_DIR}/packages.adb"
cp "${PKG_DIR}/${OLD_APK_NAME}" "${OLD_PKG_DIR}/${OLD_APK_NAME}"
cp "${PKG_DIR}/${BOOTSTRAP_APK_NAME}" "${OLD_PKG_DIR}/${BOOTSTRAP_APK_NAME}"

echo "### Building the package at the current version ###"
"${REPO_ROOT}/scripts/build_device_package.sh"
NEW_APK_NAME=$(basename "$(find "${PKG_DIR}" -maxdepth 1 -name 'controller-agent-[0-9]*.apk' | head -1)")
if [ -z "${NEW_APK_NAME}" ]; then
  echo "ERROR: no new controller-agent*.apk found in ${PKG_DIR} after build"
  exit 1
fi

echo
echo "### Building a real, current OpenWrt userland image ###"
ROOTFS_IMAGE=$("${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh" "${ROOTFS_URL}")

# Stage a directory served over HTTP, split into an "old" and a "new" feed so the
# device can install the old version and then be pointed at the new one.
STAGE_DIR=$(mktemp -d)
mkdir -p "${STAGE_DIR}/old" "${STAGE_DIR}/new"
cp "${OLD_PKG_DIR}/packages.adb" "${STAGE_DIR}/old/packages.adb"
cp "${OLD_PKG_DIR}/${OLD_APK_NAME}" "${STAGE_DIR}/old/${OLD_APK_NAME}"
cp "${OLD_PKG_DIR}/${BOOTSTRAP_APK_NAME}" "${STAGE_DIR}/old/${BOOTSTRAP_APK_NAME}"
cp "${PKG_DIR}/packages.adb" "${STAGE_DIR}/new/packages.adb"
cp "${PKG_DIR}/${NEW_APK_NAME}" "${STAGE_DIR}/new/${NEW_APK_NAME}"
cp "${PKG_DIR}/${BOOTSTRAP_APK_NAME}" "${STAGE_DIR}/new/${BOOTSTRAP_APK_NAME}"

HTTP_PORT=18102
python3 -m http.server "${HTTP_PORT}" --directory "${STAGE_DIR}" >/tmp/test_integration_device_package_upgrade_httpd.log 2>&1 &
HTTPD_PID=$!
trap 'kill "${HTTPD_PID}" >/dev/null 2>&1 || true; rm -rf "${STAGE_DIR}"' EXIT
sleep 1

echo
echo "### no-op upgrade, real upgrade + conditional restart + RAM handling - one device session ###"
"$CONTAINER_ENGINE" run --rm --network=host \
  -v "${SIGNING_PUB}:/etc/apk/keys/apk-repo-signing.pub:ro" \
  -v "${BOOTSTRAP_SCRIPT}:/tmp/bootstrap.sh:ro" \
  -e HTTP_PORT="${HTTP_PORT}" \
  -e NEW_VERSION="${NEW_VERSION}" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    set -e
    mkdir -p /var/lock

    cp /tmp/bootstrap.sh /usr/sbin/controller-agent-bootstrap.sh
    chmod 755 /usr/sbin/controller-agent-bootstrap.sh

    # Throwaway marker "init scripts" (controller-agent'"'"'s own procd-based init
    # script cannot run inside a container) so the test can observe which service
    # actions the upgrade mode performed.
    cat > /etc/init.d/pkgup-uhttpd <<'"'"'EOF'"'"'
#!/bin/sh
printf "uhttpd %s\n" "$1" >> /tmp/pkgup-actions.log
exit 0
EOF
    cat > /etc/init.d/pkgup-ca <<'"'"'EOF'"'"'
#!/bin/sh
printf "controller-agent %s\n" "$1" >> /tmp/pkgup-actions.log
exit 0
EOF
    mkdir -p /tmp/pkgup-bin
    cat > /tmp/pkgup-bin/wifi <<'"'"'EOF'"'"'
#!/bin/sh
printf "wifi %s\n" "$1" >> /tmp/pkgup-actions.log
exit 0
EOF
    chmod 755 /etc/init.d/pkgup-uhttpd /etc/init.d/pkgup-ca /tmp/pkgup-bin/wifi

    export UHTTPD_INIT=/etc/init.d/pkgup-uhttpd
    export CONTROLLER_AGENT_INIT=/etc/init.d/pkgup-ca
    export PATH="/tmp/pkgup-bin:$PATH"
    export NETWORK_WAIT_TRIES=5 NETWORK_WAIT_SEC=0

    # Start on the old feed and install the old version (same major.minor line).
    echo "http://127.0.0.1:${HTTP_PORT}/old/packages.adb" > /etc/apk/repositories.d/controller-agent.list
    apk update >/dev/null
    apk add controller-agent >/dev/null
    apk info -e controller-agent >/dev/null || { echo "FAIL: controller-agent not installed"; exit 1; }

    echo "--- Check 1: a no-op upgrade leaves the version and services alone ---"
    before=$(apk list --installed controller-agent 2>/dev/null)
    : > /tmp/pkgup-actions.log
    /usr/sbin/controller-agent-bootstrap.sh upgrade
    after=$(apk list --installed controller-agent 2>/dev/null)
    [ "$before" = "$after" ] || { echo "FAIL: no-op upgrade changed the version: ${before} -> ${after}"; exit 1; }
    [ -s /tmp/pkgup-actions.log ] && { echo "FAIL: no-op upgrade ran service actions:"; cat /tmp/pkgup-actions.log; exit 1; }
    echo "no-op upgrade: OK"

    echo "--- Check 2: a real upgrade frees RAM, upgrades and restarts the agent ---"
    echo "http://127.0.0.1:${HTTP_PORT}/new/packages.adb" > /etc/apk/repositories.d/controller-agent.list
    before=$(apk list --installed controller-agent 2>/dev/null)
    : > /tmp/pkgup-actions.log
    /usr/sbin/controller-agent-bootstrap.sh upgrade
    after=$(apk list --installed controller-agent 2>/dev/null)
    [ "$before" != "$after" ] || { echo "FAIL: the installed version did not change across the upgrade"; exit 1; }
    echo "$after" | grep -q "${NEW_VERSION}" || { echo "FAIL: installed version is not the new version (${NEW_VERSION}): ${after}"; exit 1; }
    grep -q "uhttpd stop" /tmp/pkgup-actions.log || { echo "FAIL: RAM was not freed before the upgrade"; cat /tmp/pkgup-actions.log; exit 1; }
    grep -q "uhttpd start" /tmp/pkgup-actions.log || { echo "FAIL: RAM services were not restored"; cat /tmp/pkgup-actions.log; exit 1; }
    grep -q "wifi down" /tmp/pkgup-actions.log || { echo "FAIL: wifi was not brought down"; exit 1; }
    grep -q "controller-agent stop" /tmp/pkgup-actions.log || { echo "FAIL: the agent was not stopped before the upgrade"; cat /tmp/pkgup-actions.log; exit 1; }
    grep -q "controller-agent start" /tmp/pkgup-actions.log || { echo "FAIL: the agent was not started after the upgrade"; cat /tmp/pkgup-actions.log; exit 1; }
    echo "restart + RAM handling + version upgraded to ${NEW_VERSION}: OK"

    echo "all package-upgrade checks: OK"
  '

echo
echo "### test_integration_device_package_upgrade.sh PASSED ###"
