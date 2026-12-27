#!/usr/bin/env bash
# Builds the controller-agent and controller-agent-bootstrap OpenWrt packages
# (client/package/controller-agent, client/package/controller-agent-bootstrap)
# using the OpenWrt SDK image (client/Dockerfile.openwrt-sdk), and writes the
# resulting .apk files - plus a signed apk repo index (packages.adb) - to build/pkg/.
#
# The package has no compiled code (pure Lua + shell) and is arch-independent
# (PKGARCH:=all -> apk's `arch: noarch`, automatically), so one build against any
# one SDK target produces one .apk that installs on every OpenWrt device regardless
# of CPU arch. x86_64 is used purely because its SDK is smallest/fastest to build.
#
# Output is .apk (Alpine apk-tools format), not .ipk: OpenWrt >=25 ships apk only,
# 24.10-and-earlier opkg only - never both on one device, and this project targets
# apk only (opkg dropped - see CHANGELOG.md's "Known gaps"). See
# client/Dockerfile.openwrt-sdk for why not the official `openwrt/sdk` image.
#
# The apk package + index are signed with this project's persistent keypair
# (dev/certs/apk-repo-signing.{key,pub} - see scripts/dev/generate_apk_signing_key.sh),
# not the SDK's ephemeral build-time key (which `apk` reports as an untrusted
# signature). The public half is copied out as signing.crt. setup.sh is generic
# (values ride in the onboarding blob) and published verbatim; update_repo.sh has
# the public mirrors baked in. setup.sh also handles offline onboarding itself
# (`sh setup.sh local`) - see docs/source/usage/local_apk_repo.rst.
#
# Usage: scripts/build_device_package.sh [sdk-tarball-url]

set -euo pipefail

cd "$(dirname "$0")/.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

# Snapshot SDKs 404 once OpenWrt rotates the toolchain to a newer GCC - keep a
# project-hosted copy of the same tarball as a fallback for when that happens.
SDK_URL="${1:-https://downloads.openwrt.org/snapshots/targets/x86/64/openwrt-sdk-x86-64_gcc-15.3.0_musl.Linux-x86_64.tar.zst}"
SDK_FALLBACK_URL="https://openwrt-controller.oxl.app/file/openwrt-sdk.tar.zst"
SDK_IMAGE="controller-agent-openwrt-sdk:local"
# Host-side cache for the (slow, ~250MB) SDK tarball, so it survives
# `docker build --no-cache` and layer prunes, and only re-downloads when
# SDK_URL changes. Overridable via SDK_CACHE_DIR.
SDK_CACHE_DIR="${SDK_CACHE_DIR:-${REPO_ROOT}/build/sdk-cache}"
SDK_TARBALL="${SDK_CACHE_DIR}/sdk.tar.zst"
SDK_URL_FILE="${SDK_CACHE_DIR}/sdk.url"

PKG_SRC_DIR="${REPO_ROOT}/client/package/controller-agent"
PKG_SRC_BOOTSTRAP_DIR="${REPO_ROOT}/client/package/controller-agent-bootstrap"
SETUP_SCRIPT="${REPO_ROOT}/apk/setup.sh"
UPDATE_REPO_SCRIPT="${REPO_ROOT}/apk/update_repo.sh"
OUT_DIR="${REPO_ROOT}/build/pkg"
# Optional override of the controller-agent package version for this build only
# (the Makefile's PKG_VERSION, applied to the copy inside the SDK - the source
# tree is never touched). Used by scripts/dev/test_integration_device_package_upgrade.sh
# to build an "old" and a "new" version so a real apk upgrade can be exercised.
# Defaults to empty = keep the Makefile's own version.
PKG_VERSION_OVERRIDE="${PKG_VERSION_OVERRIDE:-}"
# Overridable so scripts/build_local_apk_repo.sh can point these at a persistent
# keypair outside the source checkout (/etc/openwrt-controller/repo.{key,pub}).
SIGNING_KEY="${APK_REPO_SIGNING_KEY:-${REPO_ROOT}/dev/certs/apk-repo-signing.key}"
SIGNING_PUB="${APK_REPO_SIGNING_PUB:-${REPO_ROOT}/dev/certs/apk-repo-signing.pub}"

if [ ! -f "${SIGNING_KEY}" ] || [ ! -f "${SIGNING_PUB}" ]; then
  echo "ERROR: apk repo-signing keypair not found - run scripts/dev/init_dev.sh (or scripts/dev/generate_apk_signing_key.sh) first"
  exit 1
fi

mkdir -p "${OUT_DIR}"
# The image's build user (see client/Dockerfile.openwrt-sdk) isn't necessarily
# this host user, so bind-mounted dirs it writes to need to be world-writable
# (same tradeoff already made for dev/certs/clients/ and dev/).
chmod 777 "${OUT_DIR}"
# build/pkg/ holds exactly this build's artifacts - clear a stale .apk/index from
# a previous run. (The append-only multi-version repo is publish_repo.sh's apk/ dir.)
rm -f "${OUT_DIR}"/controller-agent*.apk "${OUT_DIR}"/packages.adb

mkdir -p "${SDK_CACHE_DIR}"
CACHED_SDK_URL=""
[ -f "${SDK_URL_FILE}" ] && CACHED_SDK_URL="$(< "${SDK_URL_FILE}")"
if [ ! -f "${SDK_TARBALL}" ] || [ "${CACHED_SDK_URL}" != "${SDK_URL}" ]; then
  echo "### Downloading OpenWrt SDK tarball (cached in ${SDK_CACHE_DIR}) ###"
  command -v curl >/dev/null 2>&1 || { echo "ERROR: curl is required to download the SDK tarball" >&2; exit 1; }
  rm -f "${SDK_TARBALL}"
  if ! curl -fL --retry 3 --retry-delay 2 -o "${SDK_TARBALL}" "${SDK_URL}"; then
    echo "### Primary SDK URL unavailable - falling back to the project-hosted copy ###"
    rm -f "${SDK_TARBALL}"
    if ! curl -fL --retry 3 --retry-delay 2 -o "${SDK_TARBALL}" "${SDK_FALLBACK_URL}"; then
      echo "ERROR: failed to download the OpenWrt SDK from ${SDK_URL} or ${SDK_FALLBACK_URL}" >&2
      exit 1
    fi
  fi
  # Cache the tarball under the primary URL, so a later run with the same primary
  # (even after it 404s and the fallback was used) hits the cache.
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

echo "### Building controller-agent + controller-agent-bootstrap (arch: noarch) ###"
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS \
  --network=host \
  -v "${PKG_SRC_DIR}:/pkg-src-agent:ro" \
  -v "${PKG_SRC_BOOTSTRAP_DIR}:/pkg-src-bootstrap:ro" \
  -v "${REPO_ROOT}/scripts/dev/util_strip_test_hooks.sh:/strip-hooks.sh:ro" \
  -v "${OUT_DIR}:/out:rw" \
  -v "${SIGNING_KEY}:/keys/apk-repo-signing.key:ro" \
  -v "${SIGNING_PUB}:/keys/apk-repo-signing.pub:ro" \
  -e PKG_VERSION_OVERRIDE="${PKG_VERSION_OVERRIDE}" \
  "${SDK_IMAGE}" \
  bash -c '
    set -e
    cp -r /pkg-src-agent package/controller-agent
    cp -r /pkg-src-bootstrap package/controller-agent-bootstrap
    # Optional version override (applied to the copy only, never the source).
    if [ -n "${PKG_VERSION_OVERRIDE}" ]; then
      sed -i "s/^PKG_VERSION:=.*/PKG_VERSION:=${PKG_VERSION_OVERRIDE}/" package/controller-agent/Makefile
    fi
    # Strip unit-test hooks from the shipped agent (build-tree copy only)
    bash /strip-hooks.sh package/controller-agent/files/usr/sbin/controller-agent.lua
    make package/controller-agent/compile package/controller-agent-bootstrap/compile

    APK_PATH=$(find bin -iname "controller-agent-[0-9]*.apk" | head -1)
    [ -n "${APK_PATH}" ] || { echo "ERROR: no controller-agent*.apk produced"; exit 1; }
    APK_NAME=$(basename "${APK_PATH}")
    cp "${APK_PATH}" "/out/${APK_NAME}"

    BOOTSTRAP_APK_PATH=$(find bin -iname "controller-agent-bootstrap*.apk" | head -1)
    [ -n "${BOOTSTRAP_APK_PATH}" ] || { echo "ERROR: no controller-agent-bootstrap*.apk produced"; exit 1; }
    BOOTSTRAP_APK_NAME=$(basename "${BOOTSTRAP_APK_PATH}")
    cp "${BOOTSTRAP_APK_PATH}" "/out/${BOOTSTRAP_APK_NAME}"

    cd /out
    /sdk/staging_dir/host/bin/apk adbsign --allow-untrusted --sign-key /keys/apk-repo-signing.key "${APK_NAME}" "${BOOTSTRAP_APK_NAME}"
    /sdk/staging_dir/host/bin/apk mkndx --keys-dir /keys --sign-key /keys/apk-repo-signing.key --output packages.adb "${APK_NAME}" "${BOOTSTRAP_APK_NAME}"
  '

echo "### Publishing setup.sh + update_repo.sh + signing.crt ###"
# Publish verbatim: setup.sh is generic (values ride in the onboarding blob);
# update_repo.sh has the public mirrors baked in. setup.sh also handles offline
# onboarding itself (`sh setup.sh local`).
cp "${SETUP_SCRIPT}" "${OUT_DIR}/setup.sh"
chmod 755 "${OUT_DIR}/setup.sh"
cp "${UPDATE_REPO_SCRIPT}" "${OUT_DIR}/update_repo.sh"
chmod 755 "${OUT_DIR}/update_repo.sh"

# The repo-signing public key, alongside the artifacts (safe to publish).
cp "${SIGNING_PUB}" "${OUT_DIR}/signing.crt"
chmod 644 "${OUT_DIR}/signing.crt"

echo "### Done - build/pkg/ now contains: ###"
ls -la "${OUT_DIR}"
