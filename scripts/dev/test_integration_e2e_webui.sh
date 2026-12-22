#!/usr/bin/env bash
# Thin wrapper, same shape as test_integration_e2e_device.sh: builds the
# real frontend, brings up the real dev-stack (dev/docker-compose.yml,
# reused if already running), starts a throwaway Selenium/Chrome container,
# then runs the WebdriverIO suite under test/e2e-webui/ against all of it -
# same "no host tooling beyond Docker itself" shape as every other
# containerized test in this repo (e.g. test_unit_client_service.sh's
# bind-mount-and-run-toolchain-inside-a-throwaway-container pattern): both
# npm projects here (server/frontend's build, test/e2e-webui's test run)
# execute inside a throwaway node container too, not on the host - no
# Node/npm required locally, only Docker.
#
# Selenium and the wdio-runner node container both join the dev-stack's
# "api" container's OWN network namespace directly (`--network
# container:owrt_controller_api`), rather than `--network=host`: host
# networking is not reliably "the real host network" on every Docker setup
# (rootless Docker and Docker Desktop on Mac/Windows both have known
# limitations/divergent behavior here - a container with --network=host
# can end up unable to reach another container's host-published port at
# all, which is exactly the "net::ERR_CONNECTION_REFUSED from a real
# browser, even though a plain host-side curl works fine" symptom that
# motivated this). Sharing api's own namespace instead means both
# containers see exactly the same loopback api itself listens on
# (127.0.0.1:8443 - the container's own OWC_WEB_LISTENER, not the host's
# published-port mapping) regardless of the host's networking mode -
# see WEBUI_TARGET_URL below for the resulting port 8443 (not 443).

set -euo pipefail

cd "$(dirname "$0")"
SCRIPT_DIR="$(pwd)"
cd ../..
REPO_ROOT="$(pwd)"
export REPO_ROOT

if ! which docker >/dev/null || ! which curl >/dev/null || ! which jq >/dev/null; then
  echo "ERROR: docker, curl and jq are required"
  exit 1
fi

NODE_IMAGE="docker.io/library/node:24-alpine"

# The dev-stack's own default admin login (dev/docker-compose.yml seeds the
# "admin" user's password from OWC_INITIAL_ADMIN_PWD_HASH, whose fixed default
# is the hash of "dev-admin-password") - passed through to the suite so it
# logs in with the same credentials the stack was actually started with.
ADMIN_USERNAME="${ADMIN_USERNAME:-admin}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:-dev-admin-password}"
export OWC_TLS_ENABLED="${OWC_TLS_ENABLED:-true}"

# The api container must write to the bind-mounted dev volumes (./sqlite,
# ./certs/clients), which are owned by the invoking host user - run it as that
# user (dev/docker-compose.yml's `user:` reads DOCKER_UID/DOCKER_GID, same as
# run_dev.sh) so SQLite/client-cert writes don't fail on a UID mismatch.
export DOCKER_UID="$(id -u)"
export DOCKER_GID="$(id -g)"

SELENIUM_CONTAINER="owrt_controller_e2e_webui_chrome"

# Runs on every exit path (success, a failed test, or an early exit like
# the stack/browser never becoming ready) - `|| true` on each step so a
# benign teardown hiccup never masks the actual test result (same reasoning
# as test_integration_e2e_device.sh's own cleanup trap).
cleanup() {
  echo "### Cleanup ###"
  docker rm -f "$SELENIUM_CONTAINER" >/dev/null 2>&1 || true
  cd "${REPO_ROOT}/dev"
  source "${REPO_ROOT}/test/e2e/utils.sh"
  compose_wrapper down || true
  clean_generated_client_certs || true
}
trap cleanup EXIT

echo "### Building the frontend inside a throwaway node container (server/frontend -> server/backend/web/dist) ###"
# The whole server/ tree is mounted (not just server/frontend/) since
# svelte.config.js's adapter writes its build output to a path *outside*
# server/frontend/ itself (../backend/web/dist) - mounting only the
# frontend directory would make that relative write land outside the
# bind mount, invisible to the host. --user matches the invoking host
# user/group (docs_dev/Testing.md's own container-tooling convention) so
# node_modules/ and the build output stay owned by that user, not root;
# HOME is repointed into the mount since the numeric non-root user has no
# real home directory in the image otherwise, which breaks npm's cache.
# --network=host: npm install needs working DNS; the default bridge's DNS is
# flaky/broken on some rootless setups (EAI_AGAIN) - host networking inherits
# the host's own resolver, same as the device-test containers.
docker run --rm --network=host \
  -v "${REPO_ROOT}/server":/app/server \
  -w /app/server/frontend \
  -e HOME=/app/server/frontend/.npm-home \
  --user "$(id -u):$(id -g)" \
  "$NODE_IMAGE" \
  sh -c "rm -rf node_modules && npm install && npm run init-shadcn && npm run build"

cd "${REPO_ROOT}/dev"
source "${REPO_ROOT}/test/e2e/utils.sh"

echo "### Ensuring the dev stack is down ###"
compose_wrapper down

# A dedicated, per-run SQLite DB so the manual-testing DB (dev/sqlite/
# controller_sqlite.db) is never touched. The path is OWC_SQLITE_PATH - made
# overridable via env interpolation in dev/docker-compose.yml - and the file
# lives in the same bind mount but under its own name. It is removed each run
# so the suite starts from a clean first-start state (the next `up` re-seeds
# the admin token and the global/default groups).
export OWC_SQLITE_PATH="/data/e2e-webui.db"
rm -f "${REPO_ROOT}/dev/sqlite/e2e-webui.db"

echo "### Ensuring the dev stack is up ###"
# Only `api` is needed (it serves the embedded WebUI) - `frontend` is the Vite
# dev server, and `test-device` is the e2e-device suite's simulated device,
# whose base image (localhost/owrt-controller-test-rootfs:local) is only built
# by scripts/dev/test_integration_e2e_device.sh.
compose_wrapper up -d --build api

echo "### Waiting for the API/WebUI to become reachable ###"
if ! wait_for_api_ready 60; then
  fail "ERROR: API never responded on \$API_URL/healthz in time"
  compose_wrapper logs --tail 50 api
  exit 1
fi

# The api container's actual own listener - not $API_URL (https://localhost:8443),
# which resolves via the HOST's separate port-publish mapping, not the
# mapping itself (that mapping isn't part of any container's namespace -
# it's implemented by the docker daemon/host, see this file's top-of-file
# comment). Same port number as $API_URL today, but a different resolution
# path - api's own OWC_WEB_LISTENER just happens to also be 8443.
WEBUI_TARGET_URL="https://localhost:8443"

echo "### Starting a throwaway Selenium/Chrome container ###"
docker rm -f "$SELENIUM_CONTAINER" >/dev/null 2>&1 || true
docker run -d --name "$SELENIUM_CONTAINER" --network container:owrt_controller_api --shm-size=2g \
  selenium/standalone-chrome:latest >/dev/null

echo "### Waiting for Selenium to become ready ###"
# `docker exec` into the container itself to curl its own status endpoint
# (confirmed present in this image) rather than curling from the host or
# another container - avoids the exact same host/container-network-mode
# ambiguity this whole rework exists to get away from. (The image defines
# no HEALTHCHECK of its own to poll instead - confirmed by inspecting it -
# so this, not `docker inspect`'s health status, is the only option.)
deadline=$((SECONDS + 60))
until [ "$(docker exec "$SELENIUM_CONTAINER" curl -sf --max-time 3 http://localhost:4444/status 2>/dev/null | jq -r '.value.ready // empty')" = "true" ]; do
  if [ "$SECONDS" -ge "$deadline" ]; then
    fail "ERROR: Selenium/Chrome never became ready in time"
    docker logs --tail 50 "$SELENIUM_CONTAINER" || true
    exit 1
  fi
  sleep 1
done

echo "### Running the WebdriverIO WebUI suite inside a throwaway node container ###"
if docker run --rm \
  --network container:owrt_controller_api \
  -v "${REPO_ROOT}/test/e2e-webui":/app \
  -w /app \
  -e HOME=/app/.npm-home \
  -e ADMIN_USERNAME="$ADMIN_USERNAME" \
  -e ADMIN_PASSWORD="$ADMIN_PASSWORD" \
  -e WEBUI_BASE_URL="$WEBUI_TARGET_URL" \
  --user "$(id -u):$(id -g)" \
  "$NODE_IMAGE" \
  sh -c "rm -rf node_modules && npm install && npm test"; then
  pass "✅ [PASS] | webui.spec.js"
  exit 0
else
  fail "❌ [FAIL] | webui.spec.js"
  exit 1
fi
