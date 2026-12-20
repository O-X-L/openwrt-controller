#!/usr/bin/env bash
# E2E test case: dispatches a config-update whose verify command always
# fails, and checks the agent's automatic-rollback safety net actually
# works - see Design.md's "Config-Update" section ("the system-status is
# checked... after the config-change... if the check fails, the config is
# rolled-back to the previous state"). This is arguably the single most
# important behavior in the whole config-update path (a bad config-update
# with no working rollback can strand a real device), so it gets its own
# test case rather than only the happy path in config_update.sh.
#
# See broadcast_task.sh's header for the shared "device" notes - this test
# case relies on the same test-device image (via utils.sh).

set -euo pipefail

cd "$(dirname "$0")/../../dev"
source "$(dirname "$0")/utils.sh"

FILE_PATH="/tmp/e2e-config-test.conf"
ORIGINAL_CONTENT="value=original"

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
provision_device 1 "e2e-test-config-rollback" "$RUN_DIR/device-1" || exit 1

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

echo "### Seeding pre-existing config content (so a rollback has something to restore) ###"
docker exec test-device-1 sh -c "echo '$ORIGINAL_CONTENT' > $FILE_PATH"

echo "### Dispatching a config-update with an always-failing verify command ###"
resp=$(create_config_update "${DEVICE_ID[1]}" "$FILE_PATH" "value=broken" \
  "true" "false")
task_id=$(echo "$resp" | jq -r '.task_id // empty')
if [ -z "$task_id" ]; then
  fail "FAIL: dispatching config-update failed: $resp"
  exit 1
fi
echo "  -> task $task_id"

echo "### Waiting for config-update completion (apply + verify + rollback all take a few seconds) ###"
if ! task=$(wait_for_task "$task_id" 40); then
  status=$(echo "$task" | jq -r '.status // "none"')
  fail "FAIL: config-update task $task_id did not reach a terminal status in time (last status: $status)"
  dump_container_logs test-device-1
  exit 1
fi

FAILED=0

status=$(echo "$task" | jq -r '.status // "none"')
if [ "$status" = "failed_rolled_back" ]; then
  pass "  OK: task status is failed_rolled_back"
else
  fail "FAIL: expected status=failed_rolled_back, got: $status"
  FAILED=1
fi

assert_task_events "$task" rcv start apply end || FAILED=1

if echo "$task" | jq -r '.events' | grep -q '"rollback_success":true'; then
  pass "  OK: agent reported a successful rollback"
else
  fail "FAIL: expected rollback_success:true in task events (verify was rigged to fail), got: $(echo "$task" | jq -r '.events')"
  FAILED=1
fi

restored=$(docker exec test-device-1 cat "$FILE_PATH" 2>&1 || true)
if echo "$restored" | grep -q "$ORIGINAL_CONTENT"; then
  pass "  OK: $FILE_PATH on-device content was restored to its pre-update value"
else
  fail "FAIL: $FILE_PATH was not restored - on-device content: $restored"
  FAILED=1
fi

if [ "$FAILED" -ne 0 ]; then
  fail "### config_update_rollback FAILED ###"
  exit 1
fi

pass "### config_update_rollback PASSED: failed verify triggered a real rollback ###"
