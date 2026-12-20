#!/usr/bin/env bash
# E2E test case: dispatches a config-update (Design.md's "Config-Update"
# section) to a single device and verifies the happy path - new file content
# gets deployed, the verify command passes, and no rollback occurs - through
# the whole real pipeline (the merged api container's embedded broker -> its
# own API, backed by SQLite by default), the same way
# config_update_rollback.sh verifies the failure path.
#
# See broadcast_task.sh's header for the shared "device" notes - this test
# case relies on the same test-device image (via utils.sh).

set -euo pipefail

cd "$(dirname "$0")/../../dev"
source "$(dirname "$0")/utils.sh"

FILE_PATH="/tmp/e2e-config-test.conf"

RUN_DIR="$(mktemp -d)"

declare -A DEVICE_ID CONNECT_ID CONNECT_KEY

cleanup() {
  echo "### Cleaning up ###"
  docker rm -f test-device-1 >/dev/null 2>&1 || true
  [ -n "${DEVICE_ID[1]:-}" ] && delete_device "${DEVICE_ID[1]}" || true
  rm -rf "$RUN_DIR"
}
trap cleanup EXIT

echo "### Onboarding test device 1 ###"
provision_device 1 "e2e-test-config-update" "$RUN_DIR/device-1" || exit 1

echo "### Starting test device 1 (${CONNECT_ID[1]}) ###"
start_test_device 1 "$RUN_DIR/device-1"

echo "### Waiting for test device to connect ###"
if ! wait_for_device_connected test-device-1 15; then
  fail "FAIL: test-device-1 never connected in time"
  dump_container_logs test-device-1 owrt_controller_api
  exit 1
fi

echo "### Waiting for test device to report a supported hardware model ###"
if ! wait_for_device_managed "${DEVICE_ID[1]}" 15; then
  fail "FAIL: test-device-1 never linked a hardware model (stayed unmanaged) in time"
  dump_container_logs test-device-1 owrt_controller_api
  exit 1
fi

echo "### Dispatching config-update ###"
resp=$(create_config_update "${DEVICE_ID[1]}" "$FILE_PATH" "value=e2e-config-ok" \
  "true" "grep -q e2e-config-ok $FILE_PATH")
task_id=$(echo "$resp" | jq -r '.task_id // empty')
if [ -z "$task_id" ]; then
  fail "FAIL: dispatching config-update failed: $resp"
  exit 1
fi
echo "  -> task $task_id"

echo "### Waiting for config-update completion ###"
if ! task=$(wait_for_task "$task_id" 30); then
  status=$(echo "$task" | jq -r '.status // "none"')
  fail "FAIL: config-update task $task_id did not reach a terminal status in time (last status: $status)"
  dump_container_logs test-device-1
  exit 1
fi

FAILED=0

status=$(echo "$task" | jq -r '.status // "none"')
if [ "$status" = "finished" ]; then
  pass "  OK: task status is finished"
else
  fail "FAIL: expected status=finished, got: $status"
  FAILED=1
fi

assert_task_events "$task" rcv start apply end || FAILED=1

if echo "$task" | jq -r '.events' | grep -q '"rollback_success"'; then
  fail "FAIL: expected no rollback_success field in task events (no rollback attempted), got: $(echo "$task" | jq -r '.events')"
  FAILED=1
else
  pass "  OK: agent reported no rollback attempted"
fi

deployed=$(docker exec test-device-1 cat "$FILE_PATH" 2>&1 || true)
if echo "$deployed" | grep -q e2e-config-ok; then
  pass "  OK: $FILE_PATH on-device content matches what was pushed"
else
  fail "FAIL: $FILE_PATH on-device content unexpected: $deployed"
  FAILED=1
fi

if [ "$FAILED" -ne 0 ]; then
  fail "### config_update FAILED ###"
  exit 1
fi

pass "### config_update PASSED: file deployed, verify passed, no rollback ###"
