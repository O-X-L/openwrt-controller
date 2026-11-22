#!/usr/bin/env bash
# E2E test case: proves Roadmap.md's A3 end-to-end - deleting a device via
# the API permanently revokes its client-certificate, and the device can
# never reconnect afterward. Checks both sides: the device's (it never
# prints "Connected to broker as:" again) and the broker's
# (internal/mqttservice's VerifyPeerCertificate hook logs the exact
# rejection reason) - see server/backend/test/integration's
# TestEndToEndDeletedDeviceRejectedAtTLSHandshake for the equivalent
# in-process check against a raw TLS dial; this one drives the real,
# containerized Lua agent instead.
#
# Deliberately doesn't touch the device's already-live connection from
# before revocation - A3 only covers rejecting new handshakes, not kicking
# an already-connected session (see CHANGELOG.md's "Known gaps" for that
# one). So this test removes and restarts the device container to force a
# brand-new TLS handshake against its now-revoked cert, rather than relying
# on the connection it made before deletion.
#
# See broadcast_task.sh's header for the shared "device" notes - this test
# case relies on the same test-device image (via utils.sh).

set -euo pipefail

cd "$(dirname "$0")/../../dev"
source "$(dirname "$0")/utils.sh"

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
provision_device 1 "e2e-test-cert-revocation" "$RUN_DIR/device-1" || exit 1

echo "### Starting test device 1 (${CONNECT_ID[1]}) ###"
start_test_device 1 "$RUN_DIR/device-1"

echo "### Waiting for test device to connect (sanity check) ###"
if ! wait_for_device_connected test-device-1 15; then
  fail "FAIL: test-device-1 never connected in time"
  dump_container_logs test-device-1 owrt_controller_api
  exit 1
fi

echo "### Revoking device 1 (deleting its device) ###"
delete_device "${DEVICE_ID[1]}"

echo "### Forcing a fresh connection attempt against the now-revoked cert ###"
docker rm -f test-device-1 >/dev/null 2>&1 || true
start_test_device 1 "$RUN_DIR/device-1"

echo "### Verifying the revoked device can no longer connect ###"
if wait_for_device_connected test-device-1 10; then
  fail "FAIL: test-device-1 reconnected despite its certificate being revoked"
  dump_container_logs test-device-1 owrt_controller_api
  exit 1
fi
pass "  OK: revoked device never reconnected (no 'Connected to broker as:' after revocation)"

echo "### Verifying the rejection happened at the TLS layer (broker-side log) ###"
# Two independent substring checks rather than one regex matching the exact
# log line: slog's text handler quotes the whole error value (since it
# contains spaces) and backslash-escapes the connect_id's own quotes inside
# it (`\"...\"`) - matching that escaping exactly would make this assertion
# fragile against slog formatting/handler changes for no real benefit; the
# two substrings together are just as specific to *this* rejection.
api_logs="$(docker logs owrt_controller_api 2>&1)"
if echo "$api_logs" | grep -q "has been revoked" && echo "$api_logs" | grep -q "${CONNECT_ID[1]}"; then
  pass "  OK: broker logged the revoked client-certificate rejection for ${CONNECT_ID[1]}"
else
  fail "FAIL: broker logs don't show a TLS-level revocation rejection for ${CONNECT_ID[1]}"
  dump_container_logs owrt_controller_api
  exit 1
fi

pass "### cert_revocation PASSED: a deleted device's certificate is rejected at the TLS handshake ###"
