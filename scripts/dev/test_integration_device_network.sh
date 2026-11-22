#!/usr/bin/env bash
# Network-failure behavior of the client agent's MQTT layer, against the REAL
# controller (embedded mochi-mqtt broker: mTLS, auth hook, task/status handling),
# on a real OpenWrt userland per release - so it exercises the lua-eco version that
# release actually ships (CHANGELOG.md v0.0.43: e.g. 25.12.x ships lua-eco 3.x, the
# snapshot 4.x, with different behavior).
#
# Why this exists: applying a network config-update cuts the device's own MQTT
# connection mid-task (Design.md "Config-Update"), and lua-eco - unlike libmosquitto -
# neither queues publishes while disconnected, nor reconnects, nor reliably detects a
# silently dead link. controller-agent-mqtt.lua has to supply all of that, identically
# on every eco version. Found while spiking A6 (all of this was observed, not assumed):
#   - eco 3.x and 4.x: publish() while offline returns false, nothing is queued
#   - eco 4.x: every packet we send re-arms the keepalive timer, so an agent that publishes
#     more often than its keepalive never pings and never notices a dead link
#   - eco 4.x: ssl.connect() blocks forever against a peer that accepts TCP but never
#     answers TLS, and cannot be aborted
#   - the controller rejects any CONNECT carrying an LWT (Will) on purpose
#
# Scenarios (per OpenWrt release), driven through test/network/fixtures/fault_proxy.py
# sitting between a simulated agent and the controller:
#   baseline   task round-trip through the real API -> finished
#   hard-drop  link severed (FIN/RST) while the agent is about to answer a task; the reply
#              is made while offline -> must be queued and delivered after reconnect
#   silent     link goes dark with NO FIN/RST -> agent must notice, reconnect once the link is
#              back (in-process or by exiting for procd's respawn) and be usable again; the
#              reply written into the dead socket should survive too (reported as WARN if
#              not - the simulated agent, unlike the real one, does not persist its end-events
#              (docs_dev/client/agent.md), so this is information, not a test failure)
#   blackhole  agent starts while the peer accepts TCP but never answers TLS -> must connect
#              once the link is healthy again (eco 4.x: via the stuck-connect watchdog)
#   soak       a message generator publishes QoS1 messages nonstop (tiny ones, then large ones, alternating) while the
#              link is down for SOAK_SECONDS, then while it flaps for SOAK_SECONDS. Asserts what a device's
#              RAM depends on: the offline queue never exceeds its message/byte caps (and the caps are really
#              hit), process RSS and the live Lua heap stay flat within each phase (no leak per message or
#              per reconnect), the agent process never restarts, and everything is flushed and usable
#              again once the link is back
#
# The agent under test is test/network/fixtures/agent_sim.lua, which only ever uses the
# controller-agent-mqtt abstraction (client/package/controller-agent/files/usr/sbin/).
#
# Usage: scripts/dev/test_integration_device_network.sh
# Env:   OPENWRT_RELEASES  space-separated releases to test (default "25.12.6 snapshot")
#        SCENARIOS         subset to run (default "baseline hard-drop silent blackhole soak")
#        SOAK_SECONDS      length of each soak phase (offline, then flapping), >= 30 (default 60)
#        SOAK_MAX_GROWTH_KB / SOAK_MAX_LUA_GROWTH_KB / SOAK_MAX_RSS_KB
#                          soak thresholds: process RSS growth within a phase (1024), live Lua heap growth within a
#                          phase (512), absolute RSS ceiling (12288)
#        PARALLEL=0        run the releases one after another instead of at the same time (default:
#                          parallel - each release gets its own controller, device, proxy and ports)
#        API_PORT / MQTT_PORT / PROXY_PORT  (base ports, default 28443 / 28883 / 28884; +10 per release)
# Needs: podman or docker, go, curl, jq, python3. Takes roughly 5 minutes per release.

set -euo pipefail

SELF="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"
cd "$(dirname "$0")/../.."
source scripts/dev/util_device_net_lib.sh

RELEASES="${OPENWRT_RELEASES:-25.12.6 snapshot}"
SCENARIOS="${SCENARIOS:-baseline hard-drop silent blackhole soak}"
PROXY_PORT="${PROXY_PORT:-28884}"

net_dispatch_parallel "$SELF" 1 $RELEASES

net_init go curl jq python3
net_select_module
net_build_controller
net_start_controller
net_onboard_device

# ---------------------------------------------------------------------------
# Fault proxy between agent and controller
# ---------------------------------------------------------------------------
python3 "${FIXTURES_DIR}/fault_proxy.py" "$PROXY_PORT" "$MQTT_PORT" >"${WORK}/proxy.log" 2>&1 &
PROXY_PID=$!
stop_proxy() { kill "$PROXY_PID" 2>/dev/null || true; }
net_on_cleanup stop_proxy
sleep 1
kill -0 "$PROXY_PID" 2>/dev/null || { fail "fault proxy did not start"; cat "${WORK}/proxy.log"; exit 1; }
proxy_normal()    { kill -HUP  "$PROXY_PID"; }
proxy_refuse()    { kill -USR2 "$PROXY_PID"; }
proxy_blackhole() { kill -USR1 "$PROXY_PID"; }

# ---------------------------------------------------------------------------
# Scenarios
# ---------------------------------------------------------------------------
scenario_baseline() {
  heading "[$REL] baseline: task round-trip through the proxy"
  proxy_normal; net_start_sim "$IMAGE" localhost "$PROXY_PORT"
  if ! net_wait_sim_connected 40; then fail "agent never connected"; net_sim_log | tail -8; net_stop_sim; return; fi
  local tid; tid="$(net_create_task)"
  if net_wait_task_finished "$tid" 20; then pass "task finished"; else fail "task did not finish (status: $(net_task_status "$tid"))"; fi
  net_stop_sim
}

scenario_hard_drop() {
  heading "[$REL] hard-drop: link severed, reply made while offline"
  proxy_normal; net_start_sim "$IMAGE" localhost "$PROXY_PORT"
  if ! net_wait_sim_connected 40; then fail "agent never connected"; net_stop_sim; return; fi
  local tid; tid="$(net_create_task)"
  sleep 2; proxy_refuse          # link dies 2s after the task arrived; the agent replies at +6s
  sleep 7; proxy_normal          # link returns
  if net_wait_task_finished "$tid" 45; then pass "reply queued while offline, delivered after reconnect (task finished)"
  else fail "reply lost (task status: $(net_task_status "$tid"))"; net_sim_log | tail -12; fi
  if net_sim_has 'publish -> true queued'; then pass "publish while offline was queued (not dropped)"
  else fail "publish while offline was not queued"; fi
  net_stop_sim
}

scenario_silent() {
  heading "[$REL] silent: link goes dark without FIN/RST"
  proxy_normal; net_start_sim "$IMAGE" localhost "$PROXY_PORT"
  if ! net_wait_sim_connected 40; then fail "agent never connected"; net_stop_sim; return; fi
  local before; before="$(net_sim_log | grep -c 'connected to ' || true)"
  local tid; tid="$(net_create_task)"
  sleep 2; proxy_blackhole       # reply at +6s is written into the dead link
  sleep 28; proxy_normal         # outage longer than every detection timeout
  # The controller publishes tasks at QoS 0 (E17), so a task sent to a device that is still
  # reconnecting is dropped for good - only create the next one once the agent is back.
  if net_wait_sim_connected 100 $((before + 1)); then
    pass "agent noticed the dead link and reconnected"
    local tid2; tid2="$(net_create_task)"
    if net_wait_task_finished "$tid2" 30; then pass "agent usable again (new task finished)"
    else fail "agent reconnected but did not process a new task (status: $(net_task_status "$tid2"))"; fi
  else
    fail "agent never recovered after the link came back"; net_sim_log | tail -15
  fi
  if net_wait_task_finished "$tid" 15; then pass "reply written into the dead link was not lost"
  else warn "reply written into the dead link was lost (task: $(net_task_status "$tid")) - the simulated agent, unlike the real one, does not persist end-events (docs_dev/client/agent.md)"; fi
  net_stop_sim
}

scenario_blackhole() {
  heading "[$REL] blackhole: peer accepts TCP but never answers TLS at startup"
  proxy_blackhole; net_start_sim "$IMAGE" localhost "$PROXY_PORT"
  sleep 40; proxy_normal
  if net_wait_sim_connected 100; then
    pass "agent connected once the link was healthy"
    if net_sim_has 'STUCK'; then pass "stuck connect attempt was detected (watchdog exit + respawn)"; fi
  else
    fail "agent never connected after the link was healthy again"; net_sim_log | tail -15
  fi
  net_stop_sim
}

# --- soak helpers: the simulator logs "STATS rss_kb=.. lua_kb=.. queued=.. bytes=.. dropped=.. connected=.." every 5s
soak_latest() { net_sim_log | grep 'STATS' | tail -1 || true; }
soak_field() { sed -n "s/.* $2=\([^ ]*\).*/\1/p" <<<"$1" | head -1; }                 # <stats-line> <field>
soak_max()   { net_sim_log | grep 'STATS' | sed -n "s/.* $1=\([0-9]*\).*/\1/p" | sort -n | tail -1 || true; }

scenario_soak() {
  heading "[$REL] soak: link down, then flapping, with a message generator - memory must stay flat"
  local secs="${SOAK_SECONDS:-60}" max_growth="${SOAK_MAX_GROWTH_KB:-1024}"
  local max_lua_growth="${SOAK_MAX_LUA_GROWTH_KB:-512}" max_rss="${SOAK_MAX_RSS_KB:-12288}"
  if [ "$secs" -lt 30 ]; then fail "SOAK_SECONDS must be >= 30 (got $secs)"; return; fi

  proxy_normal
  NET_SIM_EXTRA_ENV="SOAK=1" net_start_sim "$IMAGE" localhost "$PROXY_PORT"
  if ! net_wait_sim_connected 40; then fail "agent never connected"; net_sim_log | tail -8; net_stop_sim; return; fi
  sleep 12                                   # baseline: connected, generator running, everything acked
  local base_line; base_line="$(soak_latest)"

  # phase 1: link down for $secs - the queue hits its caps within seconds, then must stay put
  proxy_refuse
  sleep 20;               local a_line; a_line="$(soak_latest)"       # warmed up: queue at its cap
  sleep $((secs - 20));   local b_line; b_line="$(soak_latest)"

  # phase 2: flapping for $secs - many connect / flush / disconnect cycles
  local connects_before; connects_before="$(net_sim_log | grep -c 'connected to ' || true)"
  local end=$((SECONDS + secs))
  while [ "$SECONDS" -lt "$end" ]; do proxy_normal; sleep 4; proxy_refuse; sleep 4; done
  local d_line; d_line="$(soak_latest)"
  local connects_after; connects_after="$(net_sim_log | grep -c 'connected to ' || true)"

  # recovery: link stays up; the queue must drain and the agent must be usable
  proxy_normal; sleep 25
  local e_line; e_line="$(soak_latest)"

  if [ -z "$base_line$a_line$b_line$d_line$e_line" ] || [ -z "$a_line" ] || [ -z "$b_line" ] || [ -z "$d_line" ] || [ -z "$e_line" ]; then
    fail "the simulator reported no STATS lines (soak mode did not start?)"; net_sim_log | tail -10; net_stop_sim; return
  fi
  echo "  INFO RSS kB: baseline $(soak_field "$base_line" rss_kb) | offline warm $(soak_field "$a_line" rss_kb) -> end $(soak_field "$b_line" rss_kb) | flapping end $(soak_field "$d_line" rss_kb) | recovered $(soak_field "$e_line" rss_kb)"
  echo "  INFO live Lua heap kB: offline warm $(soak_field "$a_line" lua_kb) -> end $(soak_field "$b_line" lua_kb) | flapping end $(soak_field "$d_line" lua_kb) | queue at offline end: $(soak_field "$b_line" queued) msgs / $(soak_field "$b_line" bytes) B, dropped $(soak_field "$b_line" dropped)"

  # the offline queue stays within its caps - and the caps were really reached
  local limits msgs_cap bytes_cap
  limits="$(net_sim_log | grep 'LIMITS' | head -1)"
  msgs_cap="$(sed -n 's/.*msgs=\([0-9]*\).*/\1/p' <<<"$limits")"; bytes_cap="$(sed -n 's/.*bytes=\([0-9]*\).*/\1/p' <<<"$limits")"
  if [ -z "$msgs_cap" ] || [ -z "$bytes_cap" ]; then fail "no LIMITS line from the simulator"; net_stop_sim; return; fi
  local max_q max_b; max_q="$(soak_max queued)"; max_b="$(soak_max bytes)"
  if [ "${max_q:-0}" -le "$msgs_cap" ] && [ "${max_b:-0}" -le "$bytes_cap" ]; then
    pass "queue never exceeded its caps (max ${max_q} msgs of ${msgs_cap}, max ${max_b} B of ${bytes_cap})"
  else fail "queue exceeded its caps (max ${max_q} msgs of ${msgs_cap}, max ${max_b} B of ${bytes_cap})"; fi
  # both caps must have been the binding one at some point (tiny messages -> count cap, large ones -> byte cap)
  local hits count_hit byte_hit
  hits="$(net_sim_log | grep 'STATS' | awk -v mc="$msgs_cap" -v bc="$bytes_cap" '{ for (i = 1; i <= NF; i++) { split($i, kv, "="); v[kv[1]] = kv[2] } if (v["queued"] == mc) c = 1; if (v["bytes"] >= bc - 16100) b = 1 } END { print c + 0, b + 0 }')"
  count_hit="${hits% *}"; byte_hit="${hits#* }"
  if [ "$count_hit" = "1" ]; then pass "the message-count cap (${msgs_cap}) was reached"; else fail "the message-count cap was never reached - the soak did not exercise it"; fi
  if [ "$byte_hit" = "1" ]; then pass "the byte cap (${bytes_cap} B) was reached"; else fail "the byte cap was never reached - the soak did not exercise it"; fi
  if [ "$(soak_field "$b_line" dropped)" -gt 0 ] 2>/dev/null; then pass "oldest messages were dropped as designed ($(soak_field "$b_line" dropped) by the end of the offline phase)"
  else fail "no message was ever dropped"; fi

  # memory flat within each phase
  local g1 g2 l1 l2
  g1=$(( $(soak_field "$b_line" rss_kb) - $(soak_field "$a_line" rss_kb) ))
  l1=$(( $(soak_field "$b_line" lua_kb) - $(soak_field "$a_line" lua_kb) ))
  g2=$(( $(soak_field "$d_line" rss_kb) - $(soak_field "$b_line" rss_kb) ))
  l2=$(( $(soak_field "$d_line" lua_kb) - $(soak_field "$b_line" lua_kb) ))
  if [ "$g1" -le "$max_growth" ] && [ "$l1" -le "$max_lua_growth" ]; then pass "offline phase: RSS grew ${g1} kB, live Lua heap ${l1} kB (limits ${max_growth} / ${max_lua_growth})"
  else fail "offline phase: RSS grew ${g1} kB (limit ${max_growth}), live Lua heap ${l1} kB (limit ${max_lua_growth})"; fi
  if [ "$g2" -le "$max_growth" ] && [ "$l2" -le "$max_lua_growth" ]; then pass "flapping phase: RSS grew ${g2} kB, live Lua heap ${l2} kB (limits ${max_growth} / ${max_lua_growth})"
  else fail "flapping phase: RSS grew ${g2} kB (limit ${max_growth}), live Lua heap ${l2} kB (limit ${max_lua_growth})"; fi
  if [ $((connects_after - connects_before)) -ge 2 ]; then pass "flapping really cycled the connection ($((connects_after - connects_before)) reconnects)"
  else fail "flapping caused only $((connects_after - connects_before)) reconnect(s) - the phase did not stress reconnecting"; fi
  local max_r; max_r="$(soak_max rss_kb)"
  if [ "${max_r:-0}" -le "$max_rss" ]; then pass "peak RSS ${max_r} kB (ceiling ${max_rss})"; else fail "peak RSS ${max_r} kB exceeds the ceiling ${max_rss}"; fi

  # the process was never restarted (that would reset memory and hide a leak)
  if [ "$(net_sim_log | grep -c 'AGENT EXITED' || true)" -eq 0 ]; then pass "the agent process never restarted"
  else fail "the agent process restarted during the soak"; net_sim_log | grep -B3 'AGENT EXITED' | head -12; fi

  # recovered: connected, queue drained, still usable
  if [ "$(soak_field "$e_line" connected)" = "true" ] && [ "$(soak_field "$e_line" queued)" = "0" ]; then pass "recovered: connected and the queue is drained"
  else fail "not recovered 25s after the link came back (connected=$(soak_field "$e_line" connected), queued=$(soak_field "$e_line" queued))"; fi
  local tid; tid="$(net_create_task)"
  if net_wait_task_finished "$tid" 30; then pass "agent usable after the soak (new task finished)"
  else fail "agent not usable after the soak (task status: $(net_task_status "$tid"))"; fi
  net_stop_sim
}

for REL in $RELEASES; do
  net_prepare_release_image "$REL"
  for s in $SCENARIOS; do
    case "$s" in
      baseline)   scenario_baseline ;;
      hard-drop)  scenario_hard_drop ;;
      silent)     scenario_silent ;;
      blackhole)  scenario_blackhole ;;
      soak)       scenario_soak ;;
      *) fail "unknown scenario: $s" ;;
    esac
  done
done

net_summary
