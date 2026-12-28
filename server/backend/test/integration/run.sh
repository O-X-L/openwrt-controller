#!/usr/bin/env bash
# Spins up Postgres, runs the integration test-suite against it (the MQTT
# broker is embedded in-process by the code under test, so no separate
# broker container is needed), then tears the stack down. Requires Docker
# (Compose v2 plugin).
#
# NOTE: These tests need a container engine, which is not available in every
# environment this repo is edited from - run this script yourself wherever
# Docker is available.

set -euo pipefail

cd "$(dirname "$0")"

if ! which docker >/dev/null; then
  echo "ERROR: Docker required!"
  exit 1
fi

cleanup() {
  echo '### TEARING DOWN integration test stack ###'
  # Best-effort: under `set -e`, an EXIT trap's own failing command replaces
  # the script's real exit status with its own - so a benign teardown
  # hiccup (already-removed network/volume, a stray warning, ...) would
  # silently turn a passing test run into a reported failure. Teardown
  # issues are worth seeing in the log, never worth masking the actual
  # test result.
  docker compose down -v --remove-orphans || true
}
trap cleanup EXIT

# Guard against a container/volume left over from a previous run that never
# reached the EXIT trap above (killed, crashed, ...) - the compose file pins
# a fixed container_name, so `up -d` would otherwise just reuse whatever's
# still sitting there (stale schema and all) instead of starting fresh.
cleanup

echo '### STARTING integration test stack (postgres) ###'
# --force-recreate/--renew-anon-volumes: belt-and-braces on top of the
# cleanup above, so this is always a brand-new container and data volume
# even if compose thinks nothing changed.
docker compose up -d --wait --force-recreate --renew-anon-volumes

echo '### RUNNING integration tests ###'
cd ../..
# web/embed.go's `go:embed all:dist` needs >=1 file in web/dist; recreate the
# tracked .gitkeep if it was wiped (dist/ is gitignored build output).
mkdir -p web/dist && touch web/dist/.gitkeep
go test -tags=integration ./test/integration/... -v
