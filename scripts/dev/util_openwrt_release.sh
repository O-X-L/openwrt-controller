#!/usr/bin/env bash
# Sourced helper: maps an OpenWrt release name to its x86/64 rootfs tarball URL
# and to the local image tag client/test/build_openwrt_rootfs_image.sh builds it
# under. "snapshot" keeps the original, shared tag every device-side suite has
# always used, so existing behavior (and image cache) is unchanged when no
# release is requested.
#
#   openwrt_rootfs_url <release>   e.g. snapshot | 25.12.6
#   openwrt_rootfs_tag <release>
#
# Suites select a release with OPENWRT_RELEASE=<release> (default: snapshot);
# see docs_dev/Testing.md. Releases differ in what their feeds ship (e.g. lua-eco 3.x on
# 25.12.x vs 4.x on the snapshot), which is why this exists (CHANGELOG.md v0.0.43).

openwrt_rootfs_url() {
  local release="${1:-snapshot}"
  if [ "$release" = "snapshot" ]; then
    echo "https://downloads.openwrt.org/snapshots/targets/x86/64/openwrt-x86-64-rootfs.tar.gz"
  else
    echo "https://downloads.openwrt.org/releases/${release}/targets/x86/64/openwrt-${release}-x86-64-rootfs.tar.gz"
  fi
}

openwrt_rootfs_tag() {
  local release="${1:-snapshot}"
  if [ "$release" = "snapshot" ]; then
    echo "localhost/owrt-controller-test-rootfs:local"
  else
    echo "localhost/owrt-controller-test-rootfs-${release}:local"
  fi
}
