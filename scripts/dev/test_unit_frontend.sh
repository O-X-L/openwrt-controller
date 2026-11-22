#!/usr/bin/env bash
# Runs the WebUI's unit tests (server/frontend/src/lib/*.test.ts - the pure
# logic: connection state, filters, timestamp formatting, polling) with
# Node's built-in test runner inside a throwaway node container - no local
# Node needed, only a container engine. Same image as dev/docker-compose.yml's
# `frontend` service. The tests import nothing but Node built-ins and the
# modules under test, so no node_modules/ is required.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh

NODE_IMAGE="docker.io/library/node:24-alpine"

echo "### Running WebUI unit tests in a throwaway container ###"
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS \
  -v "$(pwd)/server/frontend":/app:ro \
  -w /app \
  --user "$(id -u):$(id -g)" \
  "$NODE_IMAGE" \
  node --test 'src/lib/**/*.test.ts'
