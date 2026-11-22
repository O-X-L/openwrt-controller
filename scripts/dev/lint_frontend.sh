#!/usr/bin/env bash
# Runs `npm run check` (svelte-check: types + template errors) for the WebUI
# inside a throwaway node container - no local Node needed, only a container
# engine. Same image as dev/docker-compose.yml's `frontend` service.
#
# Unlike scripts/dev/test_unit_frontend.sh (whose tests import nothing but Node
# built-ins), svelte-check needs node_modules/ installed - run
# scripts/dev/init_dev.sh (make ct_init) once first so
# server/frontend/node_modules exists on the host; it is bind-mounted here.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh

NODE_IMAGE="docker.io/library/node:24-alpine"

echo "### Running svelte-check in a throwaway container ###"
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS \
  -v "$(pwd)/server/frontend":/app \
  -w /app \
  -e HOME=/app/.npm-home \
  --user "$(id -u):$(id -g)" \
  "$NODE_IMAGE" \
  npm run check
