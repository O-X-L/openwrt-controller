#!/usr/bin/env bash
# Maintainer tool: build the controller-agent package and publish the apk/
# directory (all historical versions, append-only) to the `latest` branch of
# the public repo, which the default public apk-mirror serves over
# raw.githubusercontent / raw.codeberg.org (see config.ENV_REPO_MIRROR).
#
# Prerequisites:
#   * docker/podman + the OpenWrt SDK (downloaded automatically)
#   * the project release signing key (APK_REPO_SIGNING_KEY/_PUB, else the
#     dev keypair dev/certs/apk-repo-signing.*)
#   * push access to the `latest` branch on the github + codeberg remotes
#
# Usage: scripts/publish_repo.sh

set -euo pipefail

cd "$(dirname "$0")/.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

APK_DIR="${REPO_ROOT}/apk"
BUILD_DIR="${REPO_ROOT}/build/pkg"
SDK_IMAGE="controller-agent-openwrt-sdk:local"
SIGNING_KEY="${APK_REPO_SIGNING_KEY:-${REPO_ROOT}/dev/certs/apk-repo-signing.key}"
SIGNING_PUB="${APK_REPO_SIGNING_PUB:-${REPO_ROOT}/dev/certs/apk-repo-signing.pub}"

# 1. Build the package + a (single-version) signed index.
bash "${REPO_ROOT}/scripts/build_device_package.sh"

# 2. Stage into apk/ - append-only for the .apk files (so old controller
#    versions stay installable), overwrite the rest.
mkdir -p "${APK_DIR}"
cp "${BUILD_DIR}"/controller-agent*.apk "${APK_DIR}/"
cp "${BUILD_DIR}"/setup.sh "${BUILD_DIR}"/update_repo.sh "${APK_DIR}/"
cp "${SIGNING_PUB}" "${APK_DIR}/signing.crt"

# 3. Rebuild the signed index over ALL historical .apk files, so the one
#    packages.adb lists every published version.
echo "### Rebuilding the multi-version apk index ###"
APK_FILES="$(find "${APK_DIR}" -maxdepth 1 -name 'controller-agent*.apk' -printf '%f ')"
[ -n "${APK_FILES}" ] || { echo "ERROR: no .apk files found in ${APK_DIR}" >&2; exit 1; }
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS --network=host \
  -v "${APK_DIR}:/repo:rw" \
  -v "${SIGNING_KEY}:/keys/apk-repo-signing.key:ro" \
  -v "${SIGNING_PUB}:/keys/apk-repo-signing.pub:ro" \
  "${SDK_IMAGE}" \
  bash -c "cd /repo && /sdk/staging_dir/host/bin/apk mkndx --keys-dir /keys --sign-key /keys/apk-repo-signing.key --output packages.adb ${APK_FILES}"

# 4. Commit apk/ and push to the mirrors (run this on the `latest` branch).
echo "### Committing and pushing apk/ ###"
git add "${APK_DIR}"
if git diff --cached --quiet; then
  echo "No changes to publish."
  exit 0
fi
NEW_APK="$(basename "$(ls "${BUILD_DIR}"/controller-agent*.apk | head -1)")"
git commit -m "publish agent package ${NEW_APK}"
git push origin latest
# The codeberg mirror is a second remote; push it too when configured.
if git remote get-url codeberg >/dev/null 2>&1; then
  git push codeberg latest
fi
