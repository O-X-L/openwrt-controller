#!/usr/bin/env bash
# Build a custom OpenWrt firmware image for one of this project's
# supported device models, the way the firmware-selector does: given a
# device-model id (the OpenWrt profile id = OpenWRTModel.FirmwareID, e.g.
# "cudy_ap3000outdoor-v1"), resolve its target platform from the existing
# config in server/backend/internal/config/openwrt_models/*.go, download the
# matching Image Builder, and run `make image` with a custom package set.
#
# The build runs inside a throwaway container: the only thing the host needs
# is a container engine (podman or docker). No build tools, Image Builder
# prerequisites (make, gcc/g++, gawk, ...) or download tools (curl, tar,
# xz/zstd) have to be installed locally.
#
# The device-model id is the single source of truth for *which* image to
# build; the target platform (FirmwarePlatform) is resolved from
# supported_device_models/* (a symlink to the Go config dir), so only models
# already configured there are valid inputs - see `--list`.
#
# Packages: pass extra/pre-installed packages with --packages, prefixing a
# stock package with '-' to remove it from the image (exactly the Image
# Builder's PACKAGES semantics the firmware-selector uses).
#
# Usage:
#   scripts/build_firmware_image.sh --list
#   scripts/build_firmware_image.sh cudy_ap3000outdoor-v1 [options]
#
# Options:
#   --version VERSION   OpenWrt release to build (required), e.g. 24.10.1, or
#                       "snapshot"; some models only exist in snapshot
#                       (e.g. cudy_ap3000outdoor-v1).
#   --packages "..."    Space-separated packages to add; "-pkg" removes pkg.
#   --files DIR         Overlay files from DIR into the rootfs (FILES=).
#   --output DIR        Output directory for the built images
#                       (default: build/firmware/<model-id>/).
#
# Requires: a container engine (podman or docker) - see scripts/dev/util_container_engine.sh.
#
# Note: You can set the env-vars CONTAINER_NETWORK and/or CONTAINER_ENGINE_FORCE to change the build-container runtime:
#   Example for using docker bridge-network: CONTAINER_NETWORK=default CONTAINER_ENGINE_FORCE=docker
#   Example for using podman host-network: CONTAINER_NETWORK=host CONTAINER_ENGINE_FORCE=podman

set -euo pipefail

cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"
MODELS_DIR="${REPO_ROOT}/server/backend/internal/config/openwrt_models"
CACHE_DIR="${REPO_ROOT}/build/imagebuilder-cache"
DEFAULT_OUT_DIR="${REPO_ROOT}/build/firmware"
IMAGEBUILDER_IMAGE="openwrt-imagebuilder:local"
IMAGEBUILDER_DOCKERFILE="${REPO_ROOT}/client/Dockerfile.imagebuilder"

source "${REPO_ROOT}/scripts/dev/util_container_engine.sh"

# ---------------------------------------------------------------------------
# CLI parsing
# ---------------------------------------------------------------------------
LIST=0
VERSION=""
PACKAGES=""
FILES_DIR=""
OUT_DIR=""
MODEL_ID=""

usage() {
  sed -n '2,/^$/p' "$0" | sed 's/^# \{0,1\}//'
}

while [ $# -gt 0 ]; do
  case "$1" in
    --list)     LIST=1 ;;
    --version)  VERSION="${2:?--version needs a value}"; shift ;;
    --packages) PACKAGES="${2:?--packages needs a value}"; shift ;;
    --files)    FILES_DIR="${2:?--files needs a value}"; shift ;;
    --output)   OUT_DIR="${2:?--output needs a value}"; shift ;;
    -h|--help)  usage; exit 0 ;;
    -*)         echo "ERROR: unknown option '$1'" >&2; usage >&2; exit 1 ;;
    *)          MODEL_ID="$1" ;;
  esac
  shift
done

# ---------------------------------------------------------------------------
# Resolve FirmwareID -> FirmwarePlatform from the Go model config
# ---------------------------------------------------------------------------
# The config is regular: every entry lists FirmwarePlatform immediately
# followed by FirmwareID, both quoted. Models without firmware details (the
# DUMMY test entries) simply don't match and are excluded.
extract_models() {
  awk '
    /FirmwarePlatform:[ \t]*"/ { p=$0; sub(/^.*FirmwarePlatform:[ \t]*"/,"",p); sub(/".*$/,"",p); }
    /FirmwareID:[ \t]*"/       { i=$0; sub(/^.*FirmwareID:[ \t]*"/,"",i);       sub(/".*$/,"",i);       if (p != "") { print i "\t" p; p="" } }
  ' "$MODELS_DIR"/*.go
}

if [ "$LIST" -eq 1 ]; then
  echo "Supported device-model ids (target platform):"
  extract_models | sort | while IFS=$'\t' read -r id platform; do
    printf '  %-42s %s\n' "$id" "$platform"
  done
  exit 0
fi

if [ -z "$MODEL_ID" ]; then
  echo "ERROR: missing device-model id" >&2
  usage >&2
  exit 1
fi

if [ -z "$VERSION" ]; then
  echo "ERROR: missing required --version (OpenWrt release, e.g. '24.10.1', or 'snapshot')" >&2
  usage >&2
  exit 1
fi

TARGET=""
while IFS=$'\t' read -r id platform; do
  if [ "$id" = "$MODEL_ID" ]; then TARGET="$platform"; break; fi
done < <(extract_models)

if [ -z "$TARGET" ]; then
  echo "ERROR: '$MODEL_ID' is not a supported device-model id" >&2
  echo "Run '$(basename "$0") --list' for valid ids (from supported_device_models/*)." >&2
  exit 1
fi

# ---------------------------------------------------------------------------
# Locate the Image Builder tarball
# ---------------------------------------------------------------------------
TARGET_DASH="${TARGET//\//-}"

if [ "$VERSION" = "snapshot" ]; then
  BASE_URL="https://downloads.openwrt.org/snapshots/targets/${TARGET}"
  TARBALLS="openwrt-imagebuilder-${TARGET_DASH}.Linux-x86_64.tar.zst"
else
  BASE_URL="https://downloads.openwrt.org/releases/${VERSION}/targets/${TARGET}"
  # Newer OpenWrt releases ship the Image Builder as .tar.zst, older ones as
  # .tar.xz. Try both, in order, and use whichever actually downloads.
  TARBALLS="openwrt-imagebuilder-${VERSION}-${TARGET_DASH}.Linux-x86_64.tar.zst
openwrt-imagebuilder-${VERSION}-${TARGET_DASH}.Linux-x86_64.tar.xz"
fi

OUT_DIR="${OUT_DIR:-${DEFAULT_OUT_DIR}/${MODEL_ID}}"
mkdir -p "$CACHE_DIR" "$OUT_DIR"

# --files is bind-mounted read-only into the container, so it has to resolve
# to a real absolute path on the host now.
if [ -n "$FILES_DIR" ]; then
  [ -d "$FILES_DIR" ] || { echo "ERROR: --files dir '$FILES_DIR' not found" >&2; exit 1; }
  FILES_DIR="$(cd "$FILES_DIR" && pwd)"
fi

# The Image Builder refuses to run as root and its own build user (uid 1000)
# may differ from the host user writing these bind-mounts, so make the two
# writable dirs world-writable - the same tradeoff as scripts/build_device_package.sh.
chmod 777 "$CACHE_DIR" "$OUT_DIR"

echo "### Resolved model '$MODEL_ID' -> target '$TARGET' (profile: $MODEL_ID) ###"
echo "### Image Builder candidates:"
while IFS= read -r tb; do echo "###   ${BASE_URL}/${tb}"; done <<< "$TARBALLS"

# ---------------------------------------------------------------------------
# Build the Image Builder container image (download + extract + make image
# all happen inside it). The Dockerfile has no COPY steps, so it is built
# from an empty context.
# ---------------------------------------------------------------------------
build_context="$(mktemp -d)"
trap 'rm -rf "$build_context"' EXIT

echo "### Building the Image Builder container image ###"
"$CONTAINER_ENGINE" build \
  --network="$CONTAINER_NETWORK" \
  -f "$IMAGEBUILDER_DOCKERFILE" \
  -t "$IMAGEBUILDER_IMAGE" \
  "$build_context"

# ---------------------------------------------------------------------------
# Run the build inside the throwaway container
# ---------------------------------------------------------------------------
run_args=(--rm $CONTAINER_ENGINE_ARGS --network="$CONTAINER_NETWORK")
[ -n "$FILES_DIR" ] && run_args+=(-v "${FILES_DIR}:/files:ro")
run_args+=(
  -e VERSION="$VERSION"
  -e TARGET="$TARGET"
  -e TARGET_DASH="$TARGET_DASH"
  -e TARBALLS="$TARBALLS"
  -e BASE_URL="$BASE_URL"
  -e MODEL_ID="$MODEL_ID"
  -e PACKAGES="$PACKAGES"
  -e FILES="${FILES_DIR:+/files}"
  -v "${CACHE_DIR}:/cache:rw"
  -v "${OUT_DIR}:/out:rw"
  "$IMAGEBUILDER_IMAGE"
  bash -c '
    set -euo pipefail

    # Pick a cached tarball if one of the candidates is already present.
    TARBALL=""
    for candidate in $TARBALLS; do
      if [ -f "/cache/$candidate" ]; then TARBALL="$candidate"; break; fi
    done

    if [ -z "$TARBALL" ]; then
      echo "### Downloading Image Builder (cached in /cache) ###"
      for candidate in $TARBALLS; do
        url="${BASE_URL}/${candidate}"
        echo "### Trying: $url"
        if curl -fL --retry 3 --retry-delay 2 -o "/cache/$candidate" "$url"; then
          TARBALL="$candidate"
          break
        fi
        echo "### (404 or network error for $url, trying next candidate)"
      done
      if [ -z "$TARBALL" ]; then
        echo "ERROR: failed to download Image Builder (HTTP 404 or network error) from any of:" >&2
        for candidate in $TARBALLS; do echo "  ${BASE_URL}/${candidate}" >&2; done
        echo "This usually means the OpenWrt version '$VERSION' does not exist," >&2
        echo "or the target '$TARGET' is not published for that release." >&2
        echo "Check available versions at https://downloads.openwrt.org/releases/" >&2
        echo "and targets at https://downloads.openwrt.org/releases/$VERSION/targets/" >&2
        echo "(for 'snapshot' versions, check https://downloads.openwrt.org/snapshots/targets/)." >&2
        exit 1
      fi
    else
      echo "### Using cached Image Builder (/cache/$TARBALL) ###"
    fi

    TARBALL_PATH="/cache/$TARBALL"

    IB_DIR="/cache/ib-${VERSION}-${TARGET_DASH}"
    if [ ! -d "$IB_DIR" ]; then
      echo "### Extracting Image Builder ###"
      mkdir -p "$IB_DIR"
      case "$TARBALL" in
        *.tar.zst) tar --zstd -xf "$TARBALL_PATH" -C "$IB_DIR" ;;
        *.tar.xz)  tar -xJf "$TARBALL_PATH" -C "$IB_DIR" ;;
        *)         tar -xf "$TARBALL_PATH" -C "$IB_DIR" ;;
      esac
    fi

    # The tarball extracts to a single openwrt-imagebuilder-* directory.
    IB_ROOT="$(find "$IB_DIR" -maxdepth 1 -type d -name "openwrt-imagebuilder-*" -print -quit)"
    [ -n "$IB_ROOT" ] || { echo "ERROR: could not find extracted imagebuilder in $IB_DIR" >&2; exit 1; }

    make_args=(image "PROFILE=$MODEL_ID" "BIN_DIR=/out")
    [ -n "$PACKAGES" ] && make_args+=("PACKAGES=$PACKAGES")
    [ -n "$FILES" ] && make_args+=("FILES=$FILES")

    echo "### Building image (profile=$MODEL_ID, packages=${PACKAGES:-<stock>}) ###"
    ( cd "$IB_ROOT" && make "${make_args[@]}" )

    echo "### Done - images written to /out ###"
    ls -la /out
  '
)

"$CONTAINER_ENGINE" run "${run_args[@]}"

echo
echo "### Done - images written to $OUT_DIR ###"
ls -la "$OUT_DIR"
