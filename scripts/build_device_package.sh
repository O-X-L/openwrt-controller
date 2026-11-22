#!/usr/bin/env bash
# Builds the controller-agent OpenWrt package
# (client/package/controller-agent) using the OpenWrt SDK image
# (client/Dockerfile.openwrt-sdk), and writes the resulting .apk - plus a
# signed apk repo index (packages.adb) - to build/pkg/.
#
# The package has no compiled code (pure Lua + shell) and is declared
# architecture-independent (PKGARCH:=all in the Makefile's Package/
# definition block, which apk's build tooling turns into `arch: noarch`
# automatically - confirmed, no Makefile changes needed) - so a single
# build, against any one SDK target, produces one .apk that installs on
# every OpenWrt device regardless of its own CPU architecture. x86_64 is
# used below purely because its SDK is the smallest/fastest to build; it
# has no bearing on which devices can install the result.
#
# Output is .apk (Alpine-style apk-tools format), not .ipk: OpenWrt >=25
# (main branch) ships apk only, and 24.10-and-earlier ships opkg only -
# the two package managers are never both present on one device, and this
# project only targets apk-based devices going forward (opkg support was
# dropped - see CHANGELOG.md's "Known gaps"). See client/Dockerfile.openwrt-sdk
# for why this doesn't use the official `openwrt/sdk` Docker Hub image.
#
# The apk package + repo index are signed with this project's own
# persistent keypair (dev/certs/apk-repo-signing.{key,pub} - see
# scripts/dev/generate_apk_signing_key.sh), not the SDK's own ephemeral
# build-time key (confirmed: the SDK auto-signs with a throwaway key that
# `apk` reports as an untrusted signature). The public half is baked into
# client/setup.sh's REPO_PUBKEY_B64 placeholder here at build time (not
# passed through the per-device onboarding command - see
# internal/onboarding.SetupScriptURL) so a device trusts the real, signed
# repo without --allow-untrusted once it fetches and runs setup.sh.
#
# Usage: scripts/build_device_package.sh [sdk-tarball-url]

set -euo pipefail

cd "$(dirname "$0")/.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

SDK_URL="${1:-https://downloads.openwrt.org/snapshots/targets/x86/64/openwrt-sdk-x86-64_gcc-14.4.0_musl.Linux-x86_64.tar.zst}"
SDK_IMAGE="controller-agent-openwrt-sdk:local"
# Host-side cache for the (slow, ~250MB) SDK tarball, so it survives
# `docker build --no-cache` and image-layer prunes, and only re-downloads when
# SDK_URL changes. Overridable via SDK_CACHE_DIR.
SDK_CACHE_DIR="${SDK_CACHE_DIR:-${REPO_ROOT}/build/sdk-cache}"
SDK_TARBALL="${SDK_CACHE_DIR}/sdk.tar.zst"
SDK_URL_FILE="${SDK_CACHE_DIR}/sdk.url"

PKG_SRC_DIR="${REPO_ROOT}/client/package/controller-agent"
SETUP_SCRIPT="${REPO_ROOT}/client/setup.sh"
UPDATE_REPO_SCRIPT="${REPO_ROOT}/client/update_repo.sh"
OUT_DIR="${REPO_ROOT}/build/pkg"
# Overridable so scripts/build_agent_repo.sh can point these at a persistent
# keypair outside the source checkout (/etc/openwrt-controller/repo.{key,pub}).
SIGNING_KEY="${APK_REPO_SIGNING_KEY:-${REPO_ROOT}/dev/certs/apk-repo-signing.key}"
SIGNING_PUB="${APK_REPO_SIGNING_PUB:-${REPO_ROOT}/dev/certs/apk-repo-signing.pub}"
# Optional: server-side path to the repo's CA cert (the root CA ca.crt, or a
# custom CA) to bake into update_repo.sh so devices can refresh their repo trust
# without re-onboarding. build_agent_repo.sh sets it; leave unset to publish an
# update_repo.sh that only refreshes the signing key + URL.
REPO_CA_FILE="${REPO_CA_FILE:-}"

if [ ! -f "${SIGNING_KEY}" ] || [ ! -f "${SIGNING_PUB}" ]; then
  echo "ERROR: apk repo-signing keypair not found - run scripts/dev/init_dev.sh (or scripts/dev/generate_apk_signing_key.sh) first"
  exit 1
fi

mkdir -p "${OUT_DIR}"
# The image's build user (see client/Dockerfile.openwrt-sdk) isn't
# necessarily this host user, so bind-mounted dirs it writes to need to be
# world-writable - same tradeoff already made for dev/certs/clients/ and
# dev/.
chmod 777 "${OUT_DIR}"

mkdir -p "${SDK_CACHE_DIR}"
CACHED_SDK_URL=""
[ -f "${SDK_URL_FILE}" ] && CACHED_SDK_URL="$(< "${SDK_URL_FILE}")"
if [ ! -f "${SDK_TARBALL}" ] || [ "${CACHED_SDK_URL}" != "${SDK_URL}" ]; then
  echo "### Downloading OpenWrt SDK tarball (cached in ${SDK_CACHE_DIR}) ###"
  command -v curl >/dev/null 2>&1 || { echo "ERROR: curl is required to download the SDK tarball" >&2; exit 1; }
  rm -f "${SDK_TARBALL}"
  curl -fL --retry 3 --retry-delay 2 -o "${SDK_TARBALL}" "${SDK_URL}"
  printf '%s' "${SDK_URL}" > "${SDK_URL_FILE}"
else
  echo "### Using cached OpenWrt SDK tarball (${SDK_TARBALL}) ###"
fi

echo "### Building the OpenWrt SDK image ###"
"$CONTAINER_ENGINE" build \
  --network=host \
  -f "${REPO_ROOT}/client/Dockerfile.openwrt-sdk" \
  -t "${SDK_IMAGE}" \
  "${SDK_CACHE_DIR}"

echo "### Building controller-agent (arch: noarch) ###"
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS \
  --network=host \
  -v "${PKG_SRC_DIR}:/pkg-src:ro" \
  -v "${REPO_ROOT}/scripts/dev/util_strip_test_hooks.sh:/strip-hooks.sh:ro" \
  -v "${OUT_DIR}:/out:rw" \
  -v "${SIGNING_KEY}:/keys/apk-repo-signing.key:ro" \
  -v "${SIGNING_PUB}:/keys/apk-repo-signing.pub:ro" \
  "${SDK_IMAGE}" \
  bash -c '
    set -e
    cp -r /pkg-src package/controller-agent
    # Strip unit-test hooks from the shipped agent (build-tree copy only)
    bash /strip-hooks.sh package/controller-agent/files/usr/sbin/controller-agent.lua
    make package/controller-agent/compile

    APK_PATH=$(find bin -iname "controller-agent*.apk" | head -1)
    [ -n "${APK_PATH}" ] || { echo "ERROR: no controller-agent*.apk produced"; exit 1; }
    APK_NAME=$(basename "${APK_PATH}")
    cp "${APK_PATH}" "/out/${APK_NAME}"

    cd /out
    /sdk/staging_dir/host/bin/apk adbsign --allow-untrusted --sign-key /keys/apk-repo-signing.key "${APK_NAME}"
    /sdk/staging_dir/host/bin/apk mkndx --keys-dir /keys --sign-key /keys/apk-repo-signing.key --output packages.adb "${APK_NAME}"
  '

echo "### Publishing setup.sh + update_repo.sh (with the real apk repo-signing pubkey baked in) ###"
PUBKEY_B64=$(base64 -w0 < "${SIGNING_PUB}")
sed "s|^REPO_PUBKEY_B64=.*|REPO_PUBKEY_B64=\"${PUBKEY_B64}\"|" "${SETUP_SCRIPT}" > "${OUT_DIR}/setup.sh"
chmod 755 "${OUT_DIR}/setup.sh"

REPO_CERT_B64=""
if [ -n "${REPO_CA_FILE}" ]; then
  [ -f "${REPO_CA_FILE}" ] || { echo "ERROR: REPO_CA_FILE not found: ${REPO_CA_FILE}" >&2; exit 1; }
  REPO_CERT_B64=$(base64 -w0 < "${REPO_CA_FILE}")
fi
sed -e "s|^REPO_PUBKEY_B64=.*|REPO_PUBKEY_B64=\"${PUBKEY_B64}\"|" \
    -e "s|^REPO_CERT_B64=.*|REPO_CERT_B64=\"${REPO_CERT_B64}\"|" \
    "${UPDATE_REPO_SCRIPT}" > "${OUT_DIR}/update_repo.sh"
chmod 755 "${OUT_DIR}/update_repo.sh"

echo "### Done - build/pkg/ now contains: ###"
ls -la "${OUT_DIR}"
