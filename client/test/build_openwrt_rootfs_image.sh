#!/usr/bin/env bash
# Downloads a real, current OpenWrt userland rootfs tarball and wraps it
# into a minimal, runnable Docker image (Dockerfile.openwrt-rootfs, in this
# same directory) - shared by every scripts/dev/test_integration_device_*.sh /
# test_integration_device_config_templates.sh test that needs a throwaway "real
# device" environment (real busybox find/stat/uci/apk/...) to install the
# real controller-agent apk package into or validate rendered config
# against, rather than trusting the host's own (GNU) tool behavior.
#
# Usage: [OPENWRT_RELEASE=<release>] client/test/build_openwrt_rootfs_image.sh [rootfs-url] [image-tag]
# OPENWRT_RELEASE (snapshot | 25.12.6 | ...) selects url+tag when the arguments are
# omitted; every scripts/dev/test_integration_device_*.sh passes no arguments, so
# OPENWRT_RELEASE=25.12.6 bash scripts/dev/test_integration_device_setup.sh etc. just work.
# Prints the built image tag to stdout on success (all other output goes to
# stderr) - callers should capture it rather than hardcoding a tag
# themselves, e.g.:
#   ROOTFS_IMAGE=$(client/test/build_openwrt_rootfs_image.sh)
#
# Without OPENWRT_RELEASE or arguments, the rootfs is the current x86/64
# *snapshot* tarball (re-run periodically to track upstream). Stable apk-based
# releases (25.12.x and later) exist now and are selected with OPENWRT_RELEASE -
# that's how the device-side suites run against what real devices ship.
# image-tag defaults to a name shared by every caller of the same release, so the
# (identical) image is only ever built once per cache-warm host rather than once
# per test script.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
source "${REPO_ROOT}/scripts/dev/util_container_engine.sh"

source "${REPO_ROOT}/scripts/dev/util_openwrt_release.sh"

# OPENWRT_RELEASE (default: snapshot) picks the rootfs URL and image tag when no
# explicit url/tag argument is given - see scripts/dev/util_openwrt_release.sh.
RELEASE="${OPENWRT_RELEASE:-snapshot}"
ROOTFS_URL="${1:-$(openwrt_rootfs_url "${RELEASE}")}"
IMAGE_TAG="${2:-$(openwrt_rootfs_tag "${RELEASE}")}"

BUILD_DIR=$(mktemp -d)
trap 'rm -rf "${BUILD_DIR}"' EXIT

echo "### Downloading OpenWrt rootfs: ${ROOTFS_URL} ###" >&2
# -f: a mistyped release must fail here, not turn a 404 page into a "rootfs".
curl -sfL -o "${BUILD_DIR}/rootfs.tar.gz" "${ROOTFS_URL}" || { echo "ERROR: could not download ${ROOTFS_URL}" >&2; exit 1; }

echo "### Building ${IMAGE_TAG} ###" >&2
"$CONTAINER_ENGINE" build -t "${IMAGE_TAG}" -f "${SCRIPT_DIR}/Dockerfile.openwrt-rootfs" "${BUILD_DIR}" >&2

echo "${IMAGE_TAG}"
