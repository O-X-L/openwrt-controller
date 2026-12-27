#!/usr/bin/env bash
# Maintainer tool: build the controller-agent package and publish its artifacts
# into this repo's own apk/ directory (<repo-root>/apk), keeping every published
# package version so devices' apk can install older versions too. The repo root is
# resolved from this script's own location (scripts/dev/ -> ../..).
#
# The apk repo-signing key is supplied via the environment (never committed):
#   APK_REPO_SIGNING_KEY  PEM *content* of the EC private key   [required]
#   APK_REPO_SIGNING_PUB  PEM *content* of the matching public key [optional -
#                                                                loaded from apk/
#                                                                signing.crt if unset]
#   SDK_URL / SDK_CACHE_DIR  forwarded to scripts/build_device_package.sh   [optional]
#
# The build is append-only for the .apk: after building the new package it copies
# the .apk into apk/ next to already-published versions, then re-signs one
# packages.adb index over ALL of them - so `apk add controller-agent~<x.y>` (and
# `apk add controller-agent=<ver>`) resolve against the full history.
#
# Usage:
#   APK_REPO_SIGNING_KEY="$(cat /etc/openwrt-controller/repo.key)" scripts/dev/build_apk_repo.sh

set -euo pipefail

cd "$(dirname "$0")/../.."
source scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

: "${APK_REPO_SIGNING_KEY:?APK_REPO_SIGNING_KEY must contain the repo-signing private key PEM}"

# The key arrives as PEM content (not a path) - write it to a temp file, since
# build_device_package.sh and the SDK container expect paths.
KEY_FILE="$(mktemp)"
printf '%s\n' "$APK_REPO_SIGNING_KEY" > "$KEY_FILE"

# The public half: APK_REPO_SIGNING_PUB (content) when given, else this repo's
# already-published apk/signing.crt (the key is never rotated, so it always
# matches the private key above).
if [ -n "${APK_REPO_SIGNING_PUB:-}" ]; then
  PUB_FILE="$(mktemp)"
  printf '%s\n' "$APK_REPO_SIGNING_PUB" > "$PUB_FILE"
  trap 'rm -f "$KEY_FILE" "$PUB_FILE"' EXIT
else
  PUB_FILE="$REPO_ROOT/apk/signing.crt"
  trap 'rm -f "$KEY_FILE"' EXIT
fi
[ -f "$PUB_FILE" ] || { echo "ERROR: repo public key not found at $PUB_FILE (set APK_REPO_SIGNING_PUB)" >&2; exit 1; }

# Rebind the vars to the file paths build_device_package.sh expects.
APK_REPO_SIGNING_KEY="$KEY_FILE"
APK_REPO_SIGNING_PUB="$PUB_FILE"

APK_DIR="$REPO_ROOT/apk"
BUILD_DIR="$REPO_ROOT/build/pkg"
SDK_IMAGE="controller-agent-openwrt-sdk:local"

# 1. Build the package + a (single-version) signed index into build/pkg/.
export APK_REPO_SIGNING_KEY APK_REPO_SIGNING_PUB
bash "$REPO_ROOT/scripts/build_device_package.sh"

# 2. Stage into apk/ - append-only for the .apk (older versions stay), overwrite
#    the scripts and the public key.
mkdir -p "$APK_DIR"
# The SDK container's build user (see client/Dockerfile.openwrt-sdk) writes the
# index below; make the dir world-writable for it (same tradeoff as build/pkg/).
chmod 777 "$APK_DIR"
cp "$BUILD_DIR"/controller-agent*.apk "$APK_DIR/"
cp "$BUILD_DIR"/setup.sh "$BUILD_DIR"/update_repo.sh "$APK_DIR/"
cp "$BUILD_DIR"/signing.crt "$APK_DIR/"

# 3. Re-sign a single index over ALL historical .apk files (multi-version), so
#    devices see every published version and can pin/upgrade within their line.
APK_FILES="$(find "$APK_DIR" -maxdepth 1 -name 'controller-agent*.apk' -printf '%f ' | sed 's/ $//')"
[ -n "$APK_FILES" ] || { echo "ERROR: no controller-agent*.apk in $APK_DIR" >&2; exit 1; }
echo "### Rebuilding the multi-version apk index over: $APK_FILES ###"
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS --network=host \
  -v "$APK_DIR:/repo:rw" \
  -v "$APK_REPO_SIGNING_KEY:/keys/apk-repo-signing.key:ro" \
  -v "$APK_REPO_SIGNING_PUB:/keys/apk-repo-signing.pub:ro" \
  "$SDK_IMAGE" \
  bash -c "cd /repo && /sdk/staging_dir/host/bin/apk mkndx --keys-dir /keys --sign-key /keys/apk-repo-signing.key --output packages.adb ${APK_FILES}"

# 4. Emit a plaintext package list (one "<name>-<version>-<release>" per line), so
#    the controller can discover the newest available controller-agent and
#    controller-agent-bootstrap without probing the binary packages.adb.
find "$APK_DIR" -maxdepth 1 -name '*.apk' -printf '%f\n' | sed 's/\.apk$//' | sort > "$APK_DIR/packages.txt"

echo "### Done - $APK_DIR now contains: ###"
ls -la "$APK_DIR"
