#!/usr/bin/env bash
# E2E test case: broadcasts a "cpu-load status" task to DEVICE_COUNT devices
# and verifies each one's result comes back through the whole real pipeline
# (the merged api container's embedded broker -> its own API, backed by
# SQLite by default) - see Design.md's
# "Example Flow: Broadcasting a Task". Driven from outside exactly the way an
# admin/device would: HTTPS and real mTLS both go straight to the merged
# `api` container - there's no reverse-proxy/haproxy component at all.
#
# "Device" here (test/e2e/device/) is the real
# client/package/controller-agent Lua agent, containerized - not a
# reimplementation of it - fed the same on-disk cert layout and UCI-shaped
# config a real onboarded device gets. See test/e2e/README.md.
#
# Normally run as part of scripts/dev/test_e2e.sh, which brings up the dev-stack
# and builds the test-device image first. This script only assumes both
# already exist, so it's also runnable directly (e.g. re-running just this
# test case against a stack you already have up).

set -euo pipefail

cd "$(dirname "$0")/../../dev"
source "$(dirname "$0")/utils.sh"

DEVICE_COUNT="${DEVICE_COUNT:-2}"

RUN_DIR="$(mktemp -d)"

declare -A DEVICE_ID CONNECT_ID CONNECT_KEY TASK_ID

cleanup() {
  echo "### Cleaning up ###"
  for i in $(seq 1 "$DEVICE_COUNT"); do
    docker rm -f "test-device-$i" >/dev/null 2>&1 || true
    [ -n "${DEVICE_ID[$i]:-}" ] && delete_device "${DEVICE_ID[$i]}" || true
  done
  rm -rf "$RUN_DIR"
}
trap cleanup EXIT

for i in $(seq 1 "$DEVICE_COUNT"); do
  echo "### Onboarding test device $i ###"
  provision_device "$i" "e2e-test-device-$i" "$RUN_DIR/device-$i" || exit 1
done

for i in $(seq 1 "$DEVICE_COUNT"); do
  echo "### Starting test device $i (${CONNECT_ID[$i]}) ###"
  start_test_device "$i" "$RUN_DIR/device-$i"
done

echo "### Waiting for test devices to connect ###"
for i in $(seq 1 "$DEVICE_COUNT"); do
  if ! wait_for_device_connected "test-device-$i" 15; then
    fail "FAIL: test-device-$i never connected in time"
    dump_container_logs "test-device-$i" owrt_controller_api
    exit 1
  fi
done

echo "### Broadcasting a cpu-load status task to all $DEVICE_COUNT devices ###"
for i in $(seq 1 "$DEVICE_COUNT"); do
  resp=$(create_generic_task "${DEVICE_ID[$i]}" "echo cpu-load-ok-$i")
  task_id=$(echo "$resp" | jq -r '.task_id // empty')
  if [ -z "$task_id" ]; then
    fail "FAIL: dispatching task to device $i failed: $resp"
    exit 1
  fi
  TASK_ID[$i]="$task_id"
  echo "  device $i -> task ${TASK_ID[$i]}"
done

echo "### Waiting for task completion + verifying output ###"
FAILED=0
for i in $(seq 1 "$DEVICE_COUNT"); do
  if ! task=$(wait_for_task "${TASK_ID[$i]}" 20); then
    status=$(echo "$task" | jq -r '.status // "none"')
    fail "FAIL: device $i task ${TASK_ID[$i]} did not reach a terminal status in time (last status: $status)"
    dump_container_logs "test-device-$i"
    FAILED=1
    continue
  fi

  status=$(echo "$task" | jq -r '.status // "none"')
  if [ "$status" != "finished" ]; then
    fail "FAIL: device $i task ${TASK_ID[$i]} expected status=finished, got: $status"
    FAILED=1
    continue
  fi

  if echo "$task" | jq -r '.events' | grep -q "cpu-load-ok-$i"; then
    pass "  OK: device $i (task ${TASK_ID[$i]} finished, output verified)"
  else
    fail "FAIL: device $i task finished but output missing expected marker. events: $(echo "$task" | jq -r '.events')"
    FAILED=1
  fi
done

if [ "$FAILED" -ne 0 ]; then
  fail "### broadcast_task FAILED ###"
  exit 1
fi

pass "### broadcast_task PASSED: $DEVICE_COUNT devices broadcast -> pull -> execute -> respond ###"
