#!/usr/bin/env bash
# One-shot dev bootstrap: builds the dev PKI (root CA, sub-CA, server certs)
# and the apk repo-signing keypair that the rest of the dev stack - the api
# service, scripts/build_device_package.sh - expects under dev/certs/. See
# server/backend/cmd/devcerts and scripts/dev/generate_apk_signing_key.sh for
# what each actually produces.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh

BASE_DIR="$(pwd)"

echo "### CERTIFICATES ###"
(
  cd "${BASE_DIR}/server/backend"
  go run ./cmd/devcerts -dir "${BASE_DIR}/dev/certs"
)
bash "${BASE_DIR}/scripts/dev/generate_apk_signing_key.sh"

echo "### SERVER BACKEND ###"
cd "${BASE_DIR}/server/backend"
go mod tidy

echo "### SERVER FRONTEND ###"
NODE_IMAGE="docker.io/library/node:24-alpine"
for dir in "${BASE_DIR}/server/frontend" "${BASE_DIR}/test/e2e-webui"; do
  echo "--- npm install: ${dir#"${BASE_DIR}"/} ---"
  "$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS \
    -v "${dir}":/app \
    -w /app \
    -e HOME=/app/.npm-home \
    --user "$(id -u):$(id -g)" \
    "$NODE_IMAGE" \
    npm install
done

echo "--- regenerating server/frontend/shadcn/ (shadcn-svelte components) ---"
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS \
  -v "${BASE_DIR}/server/frontend":/app \
  -w /app \
  -e HOME=/app/.npm-home \
  --user "$(id -u):$(id -g)" \
  "$NODE_IMAGE" \
  npm run init-shadcn
