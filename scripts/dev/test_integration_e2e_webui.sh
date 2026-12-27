#!/usr/bin/env bash
# Thin wrapper, same shape as test_integration_e2e_device.sh: builds the real
# frontend, brings up the real dev-stack (dev/docker-compose.yml, reused if
# already running), starts a throwaway Selenium/Chrome container, runs the
# WebdriverIO suite under test/e2e-webui/ against all of it. Like every other
# containerized test here, the npm work (server/frontend's build, test/e2e-webui's
# test run) executes inside a throwaway node container - no Node/npm needed, only Docker.
#
# Selenium and the wdio-runner container both join the api container's OWN network
# namespace (`--network container:owrt_controller_api`), not `--network=host`: host
# networking isn't reliably "the real host network" everywhere (rootless Docker and
# Docker Desktop on Mac/Windows have known limitations - a --network=host container
# can be unable to reach another container's host-published port, the
# "net::ERR_CONNECTION_REFUSED from a real browser, though a host curl works fine"
# symptom this rework fixes). Sharing api's namespace means both containers see the
# same loopback api listens on (127.0.0.1:8443 - api's own OWC_WEB_LISTENER, not the
# host's published-port mapping) regardless of host networking - see WEBUI_TARGET_URL
# below for the resulting port 8443 (not 443).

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

# The dev-stack's default admin login (dev/docker-compose.yml seeds "admin"'s
# password from OWC_INITIAL_ADMIN_PWD_HASH, whose fixed default is the hash of
# "dev-admin-password") - passed through so the suite logs in with the same
# credentials the stack was started with.
ADMIN_USERNAME="${ADMIN_USERNAME:-admin}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:-dev-admin-password}"
export OWC_TLS_ENABLED="${OWC_TLS_ENABLED:-true}"

# The api container must write to the bind-mounted dev volumes (./sqlite,
# ./certs/clients), owned by the invoking host user - run it as that user
# (docker-compose.yml's `user:` reads DOCKER_UID/DOCKER_GID, same as run_dev.sh)
# so SQLite/client-cert writes don't fail on a UID mismatch.
export DOCKER_UID="$(id -u)"
export DOCKER_GID="$(id -g)"

# Sourced early (not just before `compose_wrapper up` below) so the client-cert
# directory check can fail fast, before the slow frontend build.
cd "${REPO_ROOT}/dev"
source "${REPO_ROOT}/test/e2e/utils.sh"

# The suite creates a device through the WebUI, whose onboarding writes that
# device's client cert into dev/certs/clients/ from inside the api container -
# fail fast if that directory isn't writable.
assert_client_certs_writable

SELENIUM_CONTAINER="owrt_controller_e2e_webui_chrome"

# Runs on every exit path (success, failed test, or early exit) - `|| true` on
# each step so a benign teardown hiccup never masks the real test result (same
# reasoning as test_integration_e2e_device.sh's cleanup trap).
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
# svelte.config.js's adapter writes its build output outside server/frontend/
# (../backend/web/dist) - mounting only frontend would make that write land
# outside the bind mount, invisible to the host. --user matches the invoking
# host user/group so node_modules/ and the build output stay owned by that
# user; HOME is repointed into the mount (the numeric non-root user has no
# real home in the image, which breaks npm's cache). --network=host: npm install
# needs working DNS; the default bridge's DNS is flaky/broken on some rootless
# setups (EAI_AGAIN) - host networking inherits the host's resolver.
docker run --rm --network=host \
  -v "${REPO_ROOT}/server":/app/server \
  -w /app/server/frontend \
  -e HOME=/app/server/frontend/.npm-home \
  --user "$(id -u):$(id -g)" \
  "$NODE_IMAGE" \
  sh -c "rm -rf node_modules && npm install && npm run init-shadcn && npm run build"

echo "### Ensuring the dev stack is down ###"
compose_wrapper down

# A dedicated, per-run SQLite DB so the manual-testing DB (dev/sqlite/
# controller_sqlite.db) is never touched. OWC_SQLITE_PATH is overridable via env
# interpolation in docker-compose.yml; the file lives in the same bind mount under
# its own name and is removed each run so the suite starts from a clean first-start
# state (the next `up` re-seeds the admin token and global/default groups).
export OWC_SQLITE_PATH="/data/e2e-webui.db"
rm -f "${REPO_ROOT}/dev/sqlite/e2e-webui.db"

echo "### Ensuring the dev stack is up ###"
# Only `api` is needed (it serves the embedded WebUI) - `frontend` is the Vite
# dev server, and `test-device` is the e2e-device suite's simulated device, whose
# base image (localhost/owrt-controller-test-rootfs:local) is only built by
# scripts/dev/test_integration_e2e_device.sh.
compose_wrapper up -d --build api

echo "### Waiting for the API/WebUI to become reachable ###"
if ! wait_for_api_ready 60; then
  fail "ERROR: API never responded on \$API_URL/healthz in time"
  compose_wrapper logs --tail 50 api
  exit 1
fi

# The api container's own listener - not $API_URL (https://localhost:8443), which
# resolves via the HOST's separate port-publish mapping, implemented by the docker
# daemon (not part of any container's namespace - see the top-of-file comment).
# Same port number today, but api's own OWC_WEB_LISTENER just happens to also be 8443.
WEBUI_TARGET_URL="https://localhost:8443"

echo "### Starting a throwaway Selenium/Chrome container ###"
docker rm -f "$SELENIUM_CONTAINER" >/dev/null 2>&1 || true
docker run -d --name "$SELENIUM_CONTAINER" --network container:owrt_controller_api --shm-size=2g \
  selenium/standalone-chrome:latest >/dev/null

echo "### Waiting for Selenium to become ready ###"
# `docker exec` into the container to curl its own status endpoint rather than
# curling from the host/another container - avoids the same host/container-network
# ambiguity this rework exists to get away from. (The image defines no HEALTHCHECK
# of its own to poll, so this - not `docker inspect`'s health status - is the option.)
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
