#!/usr/bin/env bash
# Thin wrapper: prepares the real dev-stack (dev/docker-compose.yml) for the
# E2E suite, then runs every test case, which live under test/e2e/ (not
# here) - see test/e2e/README.md for what the suite exercises.
#
# "Preparing" means: checking the tools the suite needs are on PATH, making
# sure the dev-stack is up (reused if already running) and actually
# reachable (docker compose up -d only waits for containers to *start*, not
# for the app inside to be serving - see wait_for_api_ready in utils.sh), and
# building the test-device image. Splitting this out keeps that boilerplate
# out of the test cases themselves, and keeps each one runnable directly
# (from dev/) without going through this wrapper.

set -euo pipefail

# Resolved once, up front: everything below changes directory, and the test
# cases are invoked by path further down, after that cd.
cd "$(dirname "$0")"
SCRIPT_DIR="$(pwd)"
cd ../..
REPO_ROOT="$(pwd)"
export REPO_ROOT
cd "${REPO_ROOT}/dev"

if ! which docker >/dev/null || ! which curl >/dev/null || ! which jq >/dev/null; then
  echo "ERROR: docker, curl and jq are required"
  exit 1
fi

export OWC_MONITOR_INTERVAL_SEC="${OWC_MONITOR_INTERVAL_SEC:-5}"

# The dev-stack's own default admin login (dev/docker-compose.yml seeds the
# "admin" user's password from OWC_INITIAL_ADMIN_PWD_HASH, whose fixed default
# is the hash of "dev-admin-password"). There is no seeded API token anymore:
# after the stack is up, bootstrap_admin_token (utils.sh) logs in with these
# credentials and creates one for the test cases' Bearer auth.
ADMIN_USERNAME="${ADMIN_USERNAME:-admin}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:-dev-admin-password}"
export OWC_TLS_ENABLED="${OWC_TLS_ENABLED:-true}"

# The api container must write to the bind-mounted dev volumes (./sqlite,
# ./certs/clients), which are owned by the invoking host user - run it as that
# user (dev/docker-compose.yml's `user:` reads DOCKER_UID/DOCKER_GID, same as
# run_dev.sh) so SQLite/client-cert writes don't fail on a UID mismatch.
export DOCKER_UID="$(id -u)"
export DOCKER_GID="$(id -g)"

# Pulls in `compose` (and $PROJECT's default) - the same helpers every test
# case uses, so there's exactly one place that knows how to invoke it.
source "${SCRIPT_DIR}/../../test/e2e/utils.sh"

# Runs on every exit path (success, a failed test case, or an early exit
# like wait_for_api_ready timing out below) - not just the happy path a
# plain end-of-script call would cover. `|| true` on each step: under
# set -e, an EXIT trap's own failing command replaces the script's real
# exit status with its own, so a benign teardown hiccup must never mask
# the actual test result.
cleanup() {
  echo "### Cleanup ###"
  compose_wrapper down || true
  clean_generated_client_certs || true
}
trap cleanup EXIT

# The simulated device is the real agent on the apk rootfs of the OpenWrt release under test
# (OPENWRT_RELEASE, default snapshot - so it runs that release's own lua-eco, CHANGELOG.md v0.0.43).
# docker compose builds the device image, so the rootfs image must live in docker's storage even
# on a host that also has podman (hence the forced engine).
echo "### Building the OpenWrt ${OPENWRT_RELEASE:-snapshot} rootfs image for the test device ###"
ROOTFS_IMAGE="$(CONTAINER_ENGINE_FORCE=docker bash "${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh")"
export ROOTFS_IMAGE

echo "### Ensuring the dev stack is down ###"
compose_wrapper down

echo "### Ensuring the dev stack is up ###"
compose_wrapper up -d --build

echo "### Waiting for the API to become reachable ###"
if ! wait_for_api_ready 60; then
  fail "ERROR: API never responded on \$API_URL/healthz in time"
  compose_wrapper logs --tail 50 api
  exit 1
fi

echo "### Bootstrapping the admin API token ###"
if ! bootstrap_admin_token; then
  fail "ERROR: failed to log in and create an admin API token"
  compose_wrapper logs --tail 50 api
  exit 1
fi

# Each of these is an independent, self-contained test case (see
# test/e2e/utils.sh for the helpers they share) - add new ones here.
TEST_CASES=(
  broadcast_task.sh
  config_update.sh
  config_update_rollback.sh
  cert_revocation.sh
  monitoring_stats.sh
)

FAILED=0
for tc in "${TEST_CASES[@]}"; do
  echo
  heading "=== Running test case: $tc ==="
  if "${SCRIPT_DIR}/../../test/e2e/$tc"; then
    pass "✅ [PASS] | $tc ==="
  else
    fail "❌ [FAIL] | $tc"
    FAILED=1
  fi
done

exit "$FAILED"
