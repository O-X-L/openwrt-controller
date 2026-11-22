#!/usr/bin/env bash
# Runs `go vet ./...` for the backend inside a throwaway golang container - no
# local Go toolchain needed, only a container engine. Same image tag as
# server/backend/Dockerfile's own build stage, for consistency.
#
# GOCACHE/GOMODCACHE are redirected into a bind-mounted, gitignored directory
# under server/backend/ so the build/module cache persists across runs (a
# `--user`-run container's default HOME has no writable cache location of its
# own otherwise) - mirroring scripts/dev/test_unit_backend.sh.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh

cd "./server/backend"
BACKEND_DIR="$(pwd)"

GO_IMAGE="docker.io/library/golang:1.27-alpine"
CACHE_DIR="${BACKEND_DIR}/.gocache"
mkdir -p "${CACHE_DIR}/build" "${CACHE_DIR}/mod"

echo "### Running go vet in a throwaway container ###"
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS \
  -v "${BACKEND_DIR}":/app \
  -w /app \
  -e HOME=/app/.gocache \
  -e GOCACHE=/app/.gocache/build \
  -e GOMODCACHE=/app/.gocache/mod \
  --user "$(id -u):$(id -g)" \
  "$GO_IMAGE" \
  go vet ./...
