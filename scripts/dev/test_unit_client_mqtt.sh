#!/usr/bin/env bash
# Unit tests for client/.../controller-agent-mqtt.lua (CHANGELOG.md v0.0.43) under Lua 5.4 - the
# interpreter lua-eco runs on (same as the agent itself, which runs under `eco` in
# scripts/dev/test_unit_client_service.sh). lua-eco is replaced by a fake with virtual time, so this
# needs nothing but plain Lua; the real lua-eco 3.x/4.x behavior is covered by
# scripts/dev/test_integration_device_network.sh and scripts/dev/test_integration_device_tls.sh.

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh
BASE_PATH="$(pwd)"

echo "=== Spawning Container & Executing Unit Tests (Lua 5.4) ==="

"$CONTAINER_ENGINE" run --rm \
  -v "${BASE_PATH}/client/test":/app:ro \
  -v "${BASE_PATH}/client/package/controller-agent/files/usr/sbin":/mod:ro \
  -w /app \
  alpine:latest \
  sh -c "
    apk add --no-cache lua5.4 >/dev/null || exit 1
    AGENT_MODULE_DIR=/mod lua5.4 test-controller-agent-mqtt.lua
  "

echo "=== Unit Tests Completed Successfully ==="
