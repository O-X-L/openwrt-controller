#!/usr/bin/env bash

set -euo pipefail

cd "$(dirname "$0")/../.."
REPO_ROOT="$(pwd)"
export REPO_ROOT
cd "${REPO_ROOT}/dev"

if ! which docker >/dev/null; then
  echo "ERROR: Docker required!"
  exit 1
fi

# The frontend service's bind-mounted node_modules/ should stay owned by
# the invoking host user, not root (see docker-compose.yml's `frontend`
# service).
export DOCKER_UID="$(id -u)"
export DOCKER_GID="$(id -g)"

docker compose -f docker-compose.yml -p openwrt-controller down
# Only the two services local development needs - `test-device` builds the
# e2e-device image, whose base (localhost/owrt-controller-test-rootfs:local) is
# only produced by scripts/dev/test_integration_e2e_device.sh; building it here
# would fail without that image.
docker compose -f docker-compose.yml -p openwrt-controller up --build api frontend
