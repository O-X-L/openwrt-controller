#!/usr/bin/env bash
# E2E test case: proves Vision.md's "Gathering device-stats" flow works
# against the REAL client/package/controller-agent Lua agent - not the
# faster, mocked-timing version in server/backend/test/integration
# (TestEndToEndMonitoringScheduleAndStatsAPI), which drives a simulated MQTT
# agent and its own short synthetic scheduler interval instead. Here,
# internal/scheduler dispatches each internal/monitor.Tasks entry on its own
# real ticker (OWC_MONITOR_INTERVAL_SECONDS - scripts/dev/test_integration_e2e.sh
# overrides the real 60s default down to 5s for the whole suite, so this
# doesn't actually wait a full minute), the real agent runs the actual shell
# command (cat /proc/loadavg / cat /proc/meminfo | head -n 5 / df -P /
# {,/tmp} / cat /proc/net/dev) via handle_generic_task exactly like any
# other generic task, and mqttservice.HandleTaskResponse parses + stores
# the result once it comes back. A wrong value here can only mean a real
# bug in internal/monitor.Parse against the real device's actual command
# output - not a hand-fed fixture.

set -euo pipefail

cd "$(dirname "$0")/../../dev"
source "$(dirname "$0")/utils.sh"

# Sized off whatever interval the stack is actually running (the e2e
# suite's own 5s default, or a caller-set OWC_MONITOR_INTERVAL_SECONDS) -
# generous enough (3 ticks + margin) to tolerate a slow first dispatch
# without hardcoding a number that'd either be needlessly slow at the fast
# default or too short against a longer, manually-chosen interval.
MONITOR_INTERVAL="${OWC_MONITOR_INTERVAL_SECONDS:-60}"
STAT_TIMEOUT=$((MONITOR_INTERVAL * 3 + 15))

RUN_DIR="$(mktemp -d)"

declare -A DEVICE_ID CONNECT_ID CONNECT_KEY

cleanup() {
  echo "### Cleaning up ###"
  docker rm -f test-device-1 >/dev/null 2>&1 || true
  [ -n "${DEVICE_ID[1]:-}" ] && delete_device "${DEVICE_ID[1]}" || true
  rm -rf "$RUN_DIR"
}
trap cleanup EXIT

echo "### Onboarding test device ###"
provision_device 1 "e2e-test-device-monitoring" "$RUN_DIR/device-1" || exit 1

echo "### Starting test device (${CONNECT_ID[1]}) ###"
start_test_device 1 "$RUN_DIR/device-1"

echo "### Waiting for test device to connect ###"
if ! wait_for_device_connected "test-device-1" 15; then
  fail "FAIL: test-device-1 never connected in time"
  dump_container_logs "test-device-1" owrt_controller_api
  exit 1
fi

# assert_stat_field <monitor_type> <jq_path> - waits (via utils.sh's
# wait_for_stat) for monitor_type's first recorded value and checks
# jq_path (a filter starting with ".", e.g. ".used_percent" or the
# ".rx_bytes_per_sec" network-load needs) is present and non-null in it. Every
# check after the first should resolve almost immediately: all of
# monitor.Tasks' tickers are started together (internal/scheduler.Start),
# so once one has fired, the others have too.
assert_stat_field() {
  local monitor_type="$1" jq_path="$2" stats value
  if ! stats=$(wait_for_stat "${DEVICE_ID[1]}" "$monitor_type" "$STAT_TIMEOUT"); then
    fail "FAIL: no $monitor_type stat recorded in time"
    dump_container_logs "test-device-1" owrt_controller_api
    return 1
  fi

  value=$(echo "$stats" | jq -r ".[0].value | fromjson | ${jq_path}")
  if [ -z "$value" ] || [ "$value" = "null" ]; then
    fail "FAIL: $monitor_type stat recorded but missing '$jq_path': $stats"
    return 1
  fi
  pass "  OK: $monitor_type stat recorded ($jq_path=$value)"
}

FAILED=0

echo "### Waiting for cpu-load stats (scheduled every ${MONITOR_INTERVAL}s) ###"
assert_stat_field cpu-load .load1 || FAILED=1

echo "### Waiting for ram-usage stats ###"
assert_stat_field ram-usage .used_percent || FAILED=1

echo "### Waiting for diskspace-usage-main stats ###"
assert_stat_field diskspace-usage-main .used_percent || FAILED=1

echo "### Waiting for diskspace-usage-tmp stats ###"
assert_stat_field diskspace-usage-tmp .used_percent || FAILED=1

echo "### Waiting for network-load stats ###"
assert_stat_field network-load .rx_bytes_per_sec || FAILED=1
assert_stat_field network-load .rx_errs_per_sec || FAILED=1

if [ "$FAILED" -ne 0 ]; then
  fail "### monitoring_stats FAILED ###"
  exit 1
fi

pass "### monitoring_stats PASSED: scheduler -> real agent -> parse -> stats API round trip verified ###"
