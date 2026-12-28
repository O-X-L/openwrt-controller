#!/usr/bin/env bash
# Runs `go vet ./...` for the backend inside a throwaway golang container - no
# local Go toolchain needed. Same image tag as server/backend/Dockerfile's build stage.
#
# GOCACHE/GOMODCACHE are redirected into a bind-mounted, gitignored dir under
# server/backend/ so the cache persists across runs (a `--user`-run container's
# default HOME has no writable cache location) - mirrors scripts/dev/test_unit_backend.sh.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh

cd "./server/backend"
BACKEND_DIR="$(pwd)"

# web/embed.go's `go:embed all:dist` needs >=1 file in web/dist; recreate the
# tracked .gitkeep if it was wiped (dist/ is gitignored build output).
mkdir -p web/dist && touch web/dist/.gitkeep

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
