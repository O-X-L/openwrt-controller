#!/usr/bin/env bash
# Unit tests for the client agent (controller-agent.lua) and its JSON module. The agent runs on
# lua-eco's Lua 5.4 interpreter (CHANGELOG.md v0.0.43), so the tests run under `eco` too - inside the
# throwaway, real OpenWrt userland per release (so against that release's real lua-eco 3.x/4.x:
# real eco.sys.exec, real shell commands and files; only MQTT and ubus are faked).
#
# The MQTT module (controller-agent-mqtt.lua) has its own, plain-Lua-5.4 suite with a fake eco:
# scripts/dev/test_unit_client_mqtt.sh.
#
# Usage: scripts/dev/test_unit_client_service.sh
# Env:   OPENWRT_RELEASES  space-separated releases to test (default "25.12.6 snapshot")
#        PARALLEL=0        run the releases one after another instead of at the same time

set -euo pipefail

SELF="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"
cd "$(dirname "$0")/../.."
source scripts/dev/util_device_net_lib.sh

RELEASES="${OPENWRT_RELEASES:-25.12.6 snapshot}"
net_dispatch_parallel "$SELF" 0 $RELEASES

net_init

# The unit tests import the agent as a module and never run its startup block, which is exactly where
# a crash (e.g. a wrong argument in the UCI parsing) would leave a device that never connects. So the
# real script is also started once as the init script does (`eco /usr/sbin/controller-agent.lua`),
# against a real ubusd and a real UCI file.
STARTUP_SMOKE='
mkdir -p /var/run /etc/config /etc/controller-agent/certs
/sbin/ubusd & sleep 1
uci_file() { printf "%s\n" "config agent '"'"'main'"'"'" "$@" > /etc/config/controller-agent; }

# (no `timeout` applet on every OpenWrt rootfs) starts the agent; prints "running" if it is still alive
# after $1 seconds (and stops it), else "exit <status>". Its output goes to $2.
run_agent() {
  eco /usr/sbin/controller-agent.lua > "$2" 2>&1 & pid=$!
  i=0
  while kill -0 $pid 2>/dev/null && [ $i -lt $1 ]; do sleep 1; i=$(( i + 1 )); done   # (busybox sleep: whole seconds only)
  if kill -0 $pid 2>/dev/null; then kill $pid; wait $pid 2>/dev/null; echo running; else wait $pid; echo "exit $?"; fi
}

# 1. missing credentials: must exit with status 1 (procd respawns), not hang or crash differently
uci_file "	option server '"'"'127.0.0.1'"'"'"
res="$(run_agent 10 /tmp/out1)"
grep -q "Missing connect_id or connect_key" /tmp/out1 || { echo "FAIL: no missing-credentials message ($res)"; cat /tmp/out1; exit 11; }
[ "$res" = "exit 1" ] || { echo "FAIL: missing credentials: expected exit 1, got: $res"; cat /tmp/out1; exit 12; }
echo "ok: missing credentials -> exit 1"

# 2. valid config (incl. the numeric options parsed with tonumber) but nobody listening: must stay up
#    and keep retrying the connection
uci_file "	option server '"'"'127.0.0.1'"'"'" "	option server_port '"'"'8883'"'"'" "	option connect_id '"'"'dev'"'"'" "	option connect_key '"'"'key'"'"'" "	option max_output_bytes '"'"'1024'"'"'"
res="$(run_agent 8 /tmp/out2)"
grep -q "Agent startup failed" /tmp/out2 && { echo "FAIL: startup crashed"; cat /tmp/out2; exit 13; }
[ "$res" = "running" ] || { echo "FAIL: agent did not stay up: $res"; cat /tmp/out2; exit 14; }
grep -q "reconnecting in" /tmp/out2 || { echo "FAIL: agent never tried to connect"; cat /tmp/out2; exit 15; }
echo "ok: valid config -> starts, keeps retrying the connection"

# 3. forced low-memory profile (thresholds above any real MemAvailable): the switch runs through the real
#    startup path and the real MQTT module (set_limits) without crashing the agent
uci_file "	option server '"'"'127.0.0.1'"'"'" "	option connect_id '"'"'dev'"'"'" "	option connect_key '"'"'key'"'"'" "	option lowmem_enter_kb '"'"'99999999'"'"'" "	option lowmem_exit_kb '"'"'999999999'"'"'"
res="$(run_agent 5 /tmp/out3)"
[ "$res" = "running" ] || { echo "FAIL: agent did not stay up in the low profile: $res"; cat /tmp/out3; exit 16; }
grep -q "memory profile: low (MemAvailable=" /tmp/out3 || { echo "FAIL: no switch to the low profile"; cat /tmp/out3; exit 17; }
echo "ok: UCI thresholds force the low-memory profile"
'

FAILED=0
for REL in $RELEASES; do
  net_prepare_release_image "$REL"
  echo "=== Executing Unit Tests (${ECO_VERSION}) ==="
  SBIN="${NET_REPO_ROOT}/client/package/controller-agent/files/usr/sbin"
  if "$CONTAINER_ENGINE" run --rm \
      -v "${NET_REPO_ROOT}/client/test":/app:ro \
      -v "${SBIN}":/mod:ro \
      -e AGENT_MODULE_DIR=/mod -w /app \
      "$IMAGE" \
      ash -c 'eco test-controller-agent-json.lua && eco test-controller-agent.lua'; then
    echo "=== Unit Tests Completed Successfully (${REL}) ==="
  else
    echo "=== Unit Tests FAILED (${REL}) ==="
    FAILED=1
  fi

  echo "=== Startup smoke test (${ECO_VERSION}) ==="
  # installed exactly as the package lays them out
  if "$CONTAINER_ENGINE" run --rm \
      -v "${SBIN}/controller-agent.lua":/usr/sbin/controller-agent.lua:ro \
      -v "${SBIN}/controller-agent-mqtt.lua":/usr/lib/lua/5.4/controller-agent-mqtt.lua:ro \
      -v "${SBIN}/controller-agent-json.lua":/usr/lib/lua/5.4/controller-agent-json.lua:ro \
      "$IMAGE" ash -c "$STARTUP_SMOKE"; then
    echo "=== Startup smoke test passed (${REL}) ==="
  else
    echo "=== Startup smoke test FAILED (${REL}) ==="
    FAILED=1
  fi
done
exit "$FAILED"
