#!/bin/bash

set -eo pipefail

cd "$(dirname "$0")"

PATH_SRC="$(pwd)"
PATH_OUT="${PATH_SRC}/../../build/openwrt-controller"
if [[ -n "$1" ]]
then
  PATH_OUT="$1"
fi

set -u

echo 'Building OpenWRT-controller binary..'

export CGO_ENABLED=0
# The version is normally read from the VERSION file (kept in sync with
# CHANGELOG.md); the release workflow sets the VERSION env var to the release
# tag so the built binary always matches the release it is attached to.
VERSION_OVERRIDE="controller/internal/version.Version=${VERSION:-$(cat VERSION)}"
go build -trimpath -ldflags "-s -w -X ${VERSION_OVERRIDE}" -o "$PATH_OUT" ./cmd/controller
echo "Built to: ${PATH_OUT}"
