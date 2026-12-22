#!/usr/bin/env bash
# Builds the client apk-package fresh (scripts/build_device_package.sh) and
# exercises update_repo.sh inside a throwaway, real OpenWrt userland container
# (built via client/test/build_openwrt_rootfs_image.sh) - the same "real device"
# environment the other device integration tests use, so assertions run against
# the real busybox apk/base64, not the host's GNU tools.
#
# Three things are checked:
#
#   1. Argument validation (pure parsing, no device): missing args print usage
#      and exit non-zero; `public <url>` is rejected (a custom URL is always
#      `internal`); an unknown kind is rejected.
#   2. `internal <url> <repo-pubkey-b64>`: the operator-supplied base64 key is
#      decoded, written to /etc/apk/keys/controller-agent.pem, the URL to
#      /etc/apk/repositories.d/controller-agent.list, and the trailing
#      `apk update && apk list controller-agent` succeeds against a locally
#      served, dev-signed feed - proving the re-pointed repo actually works.
#   3. `internal <url>` without a pubkey: the script falls back to the baked-in
#      project key, prints a notice, and still writes the URL/key (the trailing
#      apk update then fails against the dev-signed feed, as expected - the
#      project key doesn't sign it).
#
# Usage: scripts/dev/test_integration_device_update_repo.sh [openwrt-rootfs-url]
#   openwrt-rootfs-url is forwarded as-is to
#   client/test/build_openwrt_rootfs_image.sh, whose own default applies
#   when omitted.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

ROOTFS_URL="${1:-}" # see client/test/build_openwrt_rootfs_image.sh for the default
PKG_DIR="${REPO_ROOT}/build/pkg"
SIGNING_KEY="${REPO_ROOT}/dev/certs/apk-repo-signing.key"
SIGNING_PUB="${REPO_ROOT}/dev/certs/apk-repo-signing.pub"

if [ ! -f "${SIGNING_KEY}" ] || [ ! -f "${SIGNING_PUB}" ]; then
  echo "ERROR: apk repo-signing keypair not found - run scripts/dev/init_dev.sh (or scripts/dev/generate_apk_signing_key.sh) first"
  exit 1
fi

echo "### Building the package fresh ###"
# Pin the dev keypair explicitly so a stale APK_REPO_SIGNING_KEY/_PUB in the
# environment can't point the build at a different (or missing) key, and so the
# dev-signed feed below matches the REPO_PUBKEY_B64 passed in Check 2.
APK_REPO_SIGNING_KEY="${SIGNING_KEY}" APK_REPO_SIGNING_PUB="${SIGNING_PUB}" \
  "${REPO_ROOT}/scripts/build_device_package.sh"

UPDATE_REPO_SCRIPT="${PKG_DIR}/update_repo.sh"
if [ ! -f "${UPDATE_REPO_SCRIPT}" ]; then
  echo "ERROR: ${UPDATE_REPO_SCRIPT} not found after build"
  exit 1
fi

echo
echo "### Building a real, current OpenWrt userland image ###"
ROOTFS_IMAGE=$("${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh" "${ROOTFS_URL}")

echo
echo "### Check 1: argument validation (pure parsing, no device) ###"
if sh "${UPDATE_REPO_SCRIPT}" >/tmp/update_repo_noargs.out 2>&1; then
  echo "FAIL: no arguments should exit non-zero"; cat /tmp/update_repo_noargs.out; exit 1
fi
grep -q "Usage:" /tmp/update_repo_noargs.out || { echo "FAIL: no-args should print usage"; exit 1; }

if sh "${UPDATE_REPO_SCRIPT}" bogus github >/tmp/update_repo_badkind.out 2>&1; then
  echo "FAIL: an unknown kind should exit non-zero"; cat /tmp/update_repo_badkind.out; exit 1
fi

if sh "${UPDATE_REPO_SCRIPT}" public 'https://example.com/apk' >/tmp/update_repo_puburl.out 2>&1; then
  echo "FAIL: 'public <url>' should exit non-zero"; cat /tmp/update_repo_puburl.out; exit 1
fi
grep -q "internal" /tmp/update_repo_puburl.out || { echo "FAIL: 'public <url>' should point at 'internal'"; cat /tmp/update_repo_puburl.out; exit 1; }
echo "argument validation: OK"

echo
echo "### Serving the built feed locally ###"
HTTP_PORT=18123
python3 -m http.server "${HTTP_PORT}" --directory "${PKG_DIR}" >/tmp/test_update_repo_httpd.log 2>&1 &
HTTPD_PID=$!
trap 'kill "${HTTPD_PID}" >/dev/null 2>&1 || true' EXIT
sleep 1

REPO_PUBKEY_B64=$(base64 -w0 < "${SIGNING_PUB}")

echo
echo "### Check 2: internal <url> with a custom signing key (end-to-end) ###"
# Deliberately no $CONTAINER_ENGINE_ARGS (Podman's --userns=keep-id): the
# script writes to root-owned /etc/apk/..., so it needs a real root session.
"$CONTAINER_ENGINE" run --rm --network=host \
  -e HTTP_PORT="${HTTP_PORT}" \
  -e REPO_PUBKEY_B64="${REPO_PUBKEY_B64}" \
  -v "${UPDATE_REPO_SCRIPT}:/tmp/update_repo.sh:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    set -e
    mkdir -p /var/lock
    sh /tmp/update_repo.sh internal "http://127.0.0.1:'"${HTTP_PORT}"'" "$REPO_PUBKEY_B64" >/tmp/out 2>&1

    [ "$(cat /etc/apk/repositories.d/controller-agent.list)" = "http://127.0.0.1:'"${HTTP_PORT}"'/packages.adb" ] \
      || { echo "FAIL: repository URL not written correctly"; exit 1; }
    grep -q "controller-agent" /tmp/out \
      || { echo "FAIL: controller-agent not listed after the re-point:"; cat /tmp/out; exit 1; }
    echo "custom-key re-point: OK"
  '

echo
echo "### Check 3: internal <url> without a pubkey keeps the project key (and says so) ###"
"$CONTAINER_ENGINE" run --rm --network=host \
  -e HTTP_PORT="${HTTP_PORT}" \
  -v "${UPDATE_REPO_SCRIPT}:/tmp/update_repo.sh:ro" \
  -v "${SIGNING_PUB}:/tmp/dev-key.pub:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    set -e
    mkdir -p /var/lock

    # The fallback keeps the project key, which does not sign this dev-signed
    # local feed, so the trailing apk update must fail - but only after the
    # key and URL were already written.
    if sh /tmp/update_repo.sh internal "http://127.0.0.1:'"${HTTP_PORT}"'" >/tmp/out 2>&1; then
      echo "FAIL: expected the fallback run to fail at apk update (project key vs dev-signed feed)"; exit 1
    fi
    grep -q "No repo-pubkey supplied" /tmp/out || { echo "FAIL: no fallback notice printed"; cat /tmp/out; exit 1; }
    grep -q "BEGIN PUBLIC KEY" /etc/apk/keys/controller-agent.pem || { echo "FAIL: no signing key written"; exit 1; }
    cmp -s /etc/apk/keys/controller-agent.pem /tmp/dev-key.pub \
      && { echo "FAIL: fallback wrote the dev key, not the project key"; exit 1; }
    [ "$(cat /etc/apk/repositories.d/controller-agent.list)" = "http://127.0.0.1:'"${HTTP_PORT}"'/packages.adb" ] \
      || { echo "FAIL: repository URL not written"; exit 1; }
    echo "fallback re-point: OK"
  '

kill "${HTTPD_PID}" >/dev/null 2>&1 || true
trap - EXIT

echo
echo "### test_integration_device_update_repo.sh PASSED ###"
