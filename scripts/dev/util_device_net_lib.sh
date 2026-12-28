#!/usr/bin/env bash
# Sourced (never executed) by scripts/dev/test_integration_device_network.sh and
# scripts/dev/test_integration_device_tls.sh: everything those two share - the real
# controller built from source and run on the host with the dev PKI, device
# onboarding through the real API, a per-OpenWrt-release image with lua-eco
# preinstalled, and the simulated agent (test/network/fixtures/agent_sim.lua,
# which only ever uses the controller-agent-mqtt abstraction).
#
# The caller must `set -euo pipefail`, then `source` this file, then call
# net_init. Ports are overridable via API_PORT / MQTT_PORT.

NET_REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "${NET_REPO_ROOT}/scripts/dev/util_container_engine.sh"
source "${NET_REPO_ROOT}/scripts/dev/util_openwrt_release.sh"

API_PORT="${API_PORT:-28443}"
MQTT_PORT="${MQTT_PORT:-28883}"
PROXY_PORT="${PROXY_PORT:-28884}"
REPO_PORT="${REPO_PORT:-28444}"
FIRMWARE_PORT="${FIRMWARE_PORT:-28445}"
API_URL="https://127.0.0.1:${API_PORT}"
ADMIN_USERNAME="admin"
ADMIN_PASSWORD="dev-admin-password"
# Fixed hash of $ADMIN_PASSWORD (scripts/hash-password.sh) - the same value
# dev/docker-compose.yml defaults to, kept in single quotes so the $ is literal.
ADMIN_PWD_HASH='$argon2d$v=19$m=65536,t=3,p=2$UTcfFHVGziE3ral9iuBm4g$/f5QoW8NgYKByaZtInjE9MKg2/OLXb8CF+xzvaiIHeE'
API_TOKEN=""   # bootstrapped in net_start_controller (login + create a token)
NET_ONBOARDING_PASSPHRASE="test-onboarding-passphrase"   # what the controller encrypts onboarding blobs with
SIM_NAME="owrt-net-sim-$$"
FIXTURES_DIR="${NET_REPO_ROOT}/test/network/fixtures"

if [ -t 1 ]; then
  C_RED=$'\033[31m'; C_GREEN=$'\033[32m'; C_YELLOW=$'\033[33m'; C_PURPLE=$'\033[1;35m'; C_RESET=$'\033[0m'
else
  C_RED=""; C_GREEN=""; C_YELLOW=""; C_PURPLE=""; C_RESET=""
fi
PASSED=0; FAILED=0; WARNED=0
pass() { PASSED=$((PASSED + 1)); printf '%s  PASS%s %s\n' "$C_GREEN" "$C_RESET" "$*"; }
fail() { FAILED=$((FAILED + 1)); printf '%s  FAIL%s %s\n' "$C_RED" "$C_RESET" "$*"; }
warn() { WARNED=$((WARNED + 1)); printf '%s  WARN%s %s\n' "$C_YELLOW" "$C_RESET" "$*"; }
heading() { printf '%s%s%s\n' "$C_PURPLE" "$*" "$C_RESET"; }

WORK=""
CONTROLLER_PID=""
NET_CLEANUP_FNS=()

net_cleanup() {
  net_stop_sim
  net_stop_controller
  local fn
  for fn in "${NET_CLEANUP_FNS[@]}"; do "$fn" || true; done
  [ -n "$WORK" ] && rm -rf "$WORK"
}

# net_init <tool>... - checks tools, creates $WORK, installs the cleanup trap.
net_init() {
  local tool
  for tool in "$CONTAINER_ENGINE" "$@"; do
    command -v "$tool" >/dev/null || { echo "ERROR: $tool is required"; exit 1; }
  done
  WORK="$(mktemp -d)"
  trap net_cleanup EXIT
}

# net_on_cleanup <function> - extra teardown (e.g. killing a proxy) run by the trap.
net_on_cleanup() { NET_CLEANUP_FNS+=("$1"); }

# The module under test is always the real one, mounted into the simulated agent's container.
net_select_module() {
  # NET_MODULE_DIR: point the tests at a modified copy of the sbin dir, to check they can fail
  MODULE_DIR="${NET_MODULE_DIR:-${NET_REPO_ROOT}/client/package/controller-agent/files/usr/sbin}"
  [ -f "${MODULE_DIR}/controller-agent-mqtt.lua" ] || { echo "ERROR: ${MODULE_DIR}/controller-agent-mqtt.lua not found"; exit 1; }
  echo "### Module under test: client/package/controller-agent/files/usr/sbin/controller-agent-mqtt.lua ###"
}

# ---------------------------------------------------------------------------
# Real controller
# ---------------------------------------------------------------------------
# web/embed.go's `go:embed all:dist` needs >=1 file in web/dist; recreate the
# tracked .gitkeep if it was wiped (dist/ is gitignored build output).
net_ensure_web_placeholder() {
  mkdir -p "${NET_REPO_ROOT}/server/backend/web/dist"
  touch "${NET_REPO_ROOT}/server/backend/web/dist/.gitkeep"
}

net_build_controller() {
  mkdir -p "${WORK}/pki" "${WORK}/db" "${WORK}/dev"
  cp "${NET_REPO_ROOT}"/dev/certs/{ca.crt,subca.crt,subca.key,api.crt,api.key} "${WORK}/pki/"
  if [ -n "${NET_CONTROLLER_BIN:-}" ] && [ -x "$NET_CONTROLLER_BIN" ]; then
    # parallel mode: net_run_parallel built it once for every release
    cp "$NET_CONTROLLER_BIN" "${WORK}/controller"
  else
    echo "### Building the controller ###"
    net_ensure_web_placeholder
    (cd "${NET_REPO_ROOT}/server/backend" && go build -o "${WORK}/controller" ./cmd/controller)
  fi
}

# net_start_controller [tls-cert tls-key] - (re)starts the controller, same DB and PKI each time.
# The cert/key given here is what the device-facing mTLS listener presents (default: the dev
# server cert). A cert file may hold a chain (leaf first).
net_start_controller() {
  local cert="${1:-${WORK}/pki/api.crt}" key="${2:-${WORK}/pki/api.key}" port
  net_stop_controller
  # Fail fast on a port that is already taken: otherwise the new controller dies on bind while a
  # stale one keeps answering /healthz (and serving ITS certs/DB) - the test would silently run
  # against the wrong controller.
  for port in "$API_PORT" "$MQTT_PORT"; do
    if (echo >"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
      echo "ERROR: port ${port} is already in use (stale controller?) - free it or set API_PORT/MQTT_PORT"; exit 1
    fi
  done
  OWC_WEB_LISTENER="127.0.0.1:${API_PORT}" OWC_TLS_ENABLED=true \
  OWC_TLS_CERT="$cert" OWC_TLS_KEY="$key" \
  OWC_MQTT_LISTENER="127.0.0.1:${MQTT_PORT}" OWC_INITIAL_ADMIN_PWD_HASH="$ADMIN_PWD_HASH" \
  OWC_REPO_LISTENER="127.0.0.1:${REPO_PORT}" \
  OWC_FIRMWARE_LISTENER="127.0.0.1:${FIRMWARE_PORT}" \
  OWC_DB_DRIVER=sqlite OWC_SQLITE_PATH="${WORK}/db/controller_sqlite.db" \
  OWC_ROOT_CA_CERT="${WORK}/pki/ca.crt" OWC_CA_CERT_PATH="${WORK}/pki/subca.crt" OWC_CA_KEY_PATH="${WORK}/pki/subca.key" \
  OWC_DEVICE_CONTROLLER_ENDPOINT=localhost OWC_DEVICE_CONTROLLER_PORT="$MQTT_PORT" \
  OWC_DEVICE_ONBOARDING_PASSPHRASE="$NET_ONBOARDING_PASSPHRASE" OWC_MONITOR_INTERVAL_SEC=3600 \
    "${WORK}/controller" >>"${WORK}/controller.log" 2>&1 &
  CONTROLLER_PID=$!
  local deadline=$((SECONDS + 30))
  until curl -sfk --max-time 3 "${API_URL}/healthz" 2>/dev/null | grep -q '"status":"ok"'; do
    if [ "$SECONDS" -ge "$deadline" ]; then
      fail "controller never became healthy"; tail -20 "${WORK}/controller.log"; exit 1
    fi
    sleep 1
  done
  kill -0 "$CONTROLLER_PID" 2>/dev/null || { fail "controller exited right after start"; tail -20 "${WORK}/controller.log"; exit 1; }

  # Auth is username+password now - log in and create an API token for the
  # test cases' Bearer auth.
  local jar="${WORK}/cookies.txt"
  curl -sk --max-time 10 -c "$jar" -H 'Content-Type: application/json' \
    -d "{\"username\":\"${ADMIN_USERNAME}\",\"password\":\"${ADMIN_PASSWORD}\"}" "${API_URL}/a/session" >/dev/null \
    || { fail "failed to log in as admin"; tail -20 "${WORK}/controller.log"; exit 1; }
  local csrf
  csrf="$(awk '$6=="csrf"{print $7}' "$jar")"
  API_TOKEN="$(curl -sk --max-time 10 -b "$jar" -H "X-CSRF-Token: ${csrf}" -H 'Content-Type: application/json' \
    -d '{"label":"e2e"}' "${API_URL}/a/token" | jq -r '.token')"
  [ -n "$API_TOKEN" ] && [ "$API_TOKEN" != "null" ] || { fail "failed to create an admin API token"; tail -20 "${WORK}/controller.log"; exit 1; }
}

net_stop_controller() {
  if [ -n "$CONTROLLER_PID" ]; then
    kill "$CONTROLLER_PID" 2>/dev/null || true
    wait "$CONTROLLER_PID" 2>/dev/null || true
    CONTROLLER_PID=""
  fi
}

# Number of devices the broker has authenticated so far (for "did the device send credentials?").
net_auth_count() { grep -c 'mqtt device authenticated' "${WORK}/controller.log" 2>/dev/null || true; }

net_api() { # net_api <method> <path> [json-body]
  local args=(-sk --max-time 10 -H "Authorization: Bearer ${API_TOKEN}" -X "$1" "${API_URL}$2" -H 'Content-Type: application/json')
  [ -n "${3:-}" ] && args+=(-d "$3")
  curl "${args[@]}"
}

# Onboards one device through the real API and leaves its identity in ${WORK}/dev/.
net_onboard_device() {
  echo "### Onboarding a device through the real API ###"
  net_api POST /api/devices '{"name":"network-test"}' >"${WORK}/dev/onboarding.json"
  DEVICE_ID="$(jq -r .id "${WORK}/dev/onboarding.json")"
  jq -r .ca_cert_pem "${WORK}/dev/onboarding.json" >"${WORK}/dev/ca.crt"
  jq -r .client_cert_pem "${WORK}/dev/onboarding.json" >"${WORK}/dev/client.crt"
  jq -r '.client_key_pem // empty' "${WORK}/dev/onboarding.json" >"${WORK}/dev/client.key"
  [ -s "${WORK}/dev/client.key" ] || { fail "onboarding response did not contain client_key_pem"; exit 1; }
  jq -r '[.id, .connect_id, .connect_key] | @tsv' "${WORK}/dev/onboarding.json" >"${WORK}/dev/ids.tsv"
  chmod 644 "${WORK}"/dev/*
}

# ---------------------------------------------------------------------------
# Per-release image with lua-eco preinstalled. Sets IMAGE, ECO_VERSION, ECO_MAJOR.
# ---------------------------------------------------------------------------
net_prepare_release_image() { # <release>
  local rel="$1" rootfs
  rootfs="$(OPENWRT_RELEASE="$rel" bash "${NET_REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh")"
  IMAGE="${rootfs%:local}-eco:local"
  # eco + our runtime deps preinstalled once per release, instead of an apk install per run
  printf 'FROM %s\nRUN apk update >/dev/null && apk add lua-eco lua-eco-mqtt lua-eco-ssl lua-eco-dns lua-eco-ubus lua-eco-uci lua-cjson-lua5.4 >/dev/null\n' "$rootfs" \
    | "$CONTAINER_ENGINE" build -q -t "$IMAGE" -f - "$WORK" >/dev/null
  ECO_VERSION="$("$CONTAINER_ENGINE" run --rm "$IMAGE" eco -v 2>&1 | tail -1)"
  ECO_MAJOR="$(echo "$ECO_VERSION" | sed -n 's/.*eco \([0-9]*\)\..*/\1/p')"
  echo
  heading "=== OpenWrt ${rel}: ${ECO_VERSION} ==="
}

# ---------------------------------------------------------------------------
# Simulated agent
# ---------------------------------------------------------------------------
#
# The container starts with an explicit file-based log driver (net_start_sim): podman's default
# (journald) can't be read on some hosts ("initial journal cursor: failed to get cursor"), so a
# failing `logs` looked like an agent that never connected. If it fails anyway, that's said once
# (a flag file - this runs in $(...) subshells) and the error text is NOT returned as log.
net_sim_log() {
  local out rc=0
  out="$("$CONTAINER_ENGINE" logs "$SIM_NAME" 2>&1)" || rc=$?
  if [ "$rc" -ne 0 ]; then
    if [ ! -e "${WORK}/.logs-failed" ]; then
      : >"${WORK}/.logs-failed"
      echo "### WARNING: '${CONTAINER_ENGINE} logs ${SIM_NAME}' failed - the tests read the agent's output from there, so they will report it as never connected: ${out} ###" >&2
    fi
    return 0
  fi
  printf '%s\n' "$out"
}
# net_sim_has <pattern> - NOT `net_sim_log | grep -q`: grep -q exits at the first match, the
# writer then dies of SIGPIPE, and under pipefail the whole pipeline reports failure.
net_sim_has() { local log; log="$(net_sim_log)"; grep -q -- "$1" <<<"$log"; }

# Subject CN of the server certificate the broker presents on the device-facing listener
# (no client cert needed to read it) - lets a test verify its own setup.
net_presented_cn() {
  echo | openssl s_client -connect "127.0.0.1:${MQTT_PORT}" -servername localhost 2>/dev/null \
    | openssl x509 -noout -subject 2>/dev/null | sed -n 's/.*CN *= *//p' || true
}

# net_start_sim <image> <host> <port> [lifetime-seconds]
#   lifetime 0 (default) = forever, in a respawn loop like procd's
#   (client/package/controller-agent/files/etc/init.d/controller-agent: respawn after 5s);
#   lifetime > 0 = run once and exit after that many seconds.
net_start_sim() {
  local image="$1" host="$2" port="$3" lifetime="${4:-0}" cmd
  net_stop_sim
  if [ "$lifetime" = "0" ]; then
    cmd="while true; do eco /fx/agent_sim.lua /d $host $port 0; echo \"AGENT EXITED rc=\$? - respawning\"; sleep 2; done"
  else
    cmd="eco /fx/agent_sim.lua /d $host $port $lifetime"
  fi
  local extra=() kv
  for kv in ${NET_SIM_EXTRA_ENV:-}; do extra+=(-e "$kv"); done   # e.g. NET_SIM_EXTRA_ENV="SOAK=1 SOAK_INTERVAL=0.2"
  "$CONTAINER_ENGINE" run -d --name "$SIM_NAME" --log-driver json-file --network=host --add-host localhost:127.0.0.1 \
    -e REPLY_DELAY=6 ${extra[@]+"${extra[@]}"} \
    -v "${WORK}/dev":/d:ro -v "${FIXTURES_DIR}":/fx:ro -v "${MODULE_DIR}":/mod:ro "$image" \
    ash -c "$cmd" >/dev/null
}
net_stop_sim() { "$CONTAINER_ENGINE" rm -f "$SIM_NAME" >/dev/null 2>&1 || true; }

net_wait_sim_connected() { # <timeout-sec> [min-connect-count]
  local deadline=$((SECONDS + $1)) want="${2:-1}"
  while [ "$SECONDS" -lt "$deadline" ]; do
    [ "$(net_sim_log | grep -c 'connected to ' || true)" -ge "$want" ] && return 0
    sleep 1
  done
  return 1
}

# ---------------------------------------------------------------------------
# Tasks through the real API
# ---------------------------------------------------------------------------
net_create_task() { net_api POST "/api/devices/${DEVICE_ID}/tasks" '{"task":"echo hi","triggers":["end"]}' | jq -r .task_id; }
net_task_status() { net_api GET "/api/tasks/$1" | jq -r '.status // empty'; }
net_wait_task_finished() { # <task_id> <timeout-sec>
  local deadline=$((SECONDS + $2))
  while [ "$SECONDS" -lt "$deadline" ]; do
    [ "$(net_task_status "$1")" = "finished" ] && return 0
    sleep 1
  done
  return 1
}

# ---------------------------------------------------------------------------
# Releases in parallel
#
# net_last_step <logfile> - the latest progress marker a run printed ("[snapshot] soak: ..." or a "###" step),
# or "starting" if it printed none yet.
net_last_step() {
  local step
  step="$(grep -E '^(\[[^]]+\] |### )' "$1" 2>/dev/null | tail -1 | cut -c1-110)" || true
  echo "${step:-starting}"
}

# net_run_parallel <script> <needs-controller 0|1> <release>...
#
# Runs <script> once per release, in parallel - each as its own process with its own temp dir,
# ports (base + 10/release), controller, device and containers (no shared state). The controller is
# compiled ONCE and handed to every run. Output is buffered per release and printed when it finishes;
# meanwhile a status line per unfinished release is printed every NET_PROGRESS_SECONDS (default 30) -
# minutes of silence is indistinguishable from a hang. Non-zero exit if any release failed. Never returns.
#
# Call from a script started without NET_CHILD, when PARALLEL != 0 and >1 release:
#   net_dispatch_parallel "$SELF" 1 $RELEASES
# ---------------------------------------------------------------------------
net_run_parallel() {
  local script="$1" needs_controller="$2"; shift 2
  local rels=("$@") tmp bin="" i rel rc=0 j remaining
  local -a pids=() reported=()
  tmp="$(mktemp -d)"
  # (|| true: under set -e a failing command in an EXIT trap - kill of an already-finished pid - would
  # replace the script's real exit status with its own)
  trap 'kill "${pids[@]}" 2>/dev/null || true; rm -rf "$tmp" || true' EXIT
  trap 'exit 130' INT TERM

  if [ "$needs_controller" = "1" ]; then
    command -v go >/dev/null || { echo "ERROR: go is required"; exit 1; }
    echo "### Building the controller once for all releases ###"
    net_ensure_web_placeholder
    (cd "${NET_REPO_ROOT}/server/backend" && go build -o "${tmp}/controller" ./cmd/controller) || exit 1
    bin="${tmp}/controller"
  fi

  echo "### Running ${#rels[@]} releases in parallel: ${rels[*]} ###"
  echo "### (each release's output is shown when it finishes, with a status line every ${NET_PROGRESS_SECONDS:-30}s meanwhile; PARALLEL=0 runs them one after another and shows everything live) ###"
  i=0
  for rel in "${rels[@]}"; do
    (
      # the if/else matters: this subshell inherits set -e, so a plain `bash script; echo $? > rc` would
      # abort on a failing release BEFORE writing its status - and the loop below would wait forever
      if NET_CHILD=1 NET_CONTROLLER_BIN="$bin" OPENWRT_RELEASES="$rel" \
         API_PORT=$((API_PORT + i * 10)) MQTT_PORT=$((MQTT_PORT + i * 10)) PROXY_PORT=$((PROXY_PORT + i * 10)) REPO_PORT=$((REPO_PORT + i * 10)) FIRMWARE_PORT=$((FIRMWARE_PORT + i * 10)) \
           bash "$script" >"${tmp}/${i}.log" 2>&1; then
        echo 0 >"${tmp}/${i}.rc"
      else
        echo $? >"${tmp}/${i}.rc"
      fi
    ) &
    pids+=($!)
    i=$((i + 1))
  done

  remaining=${#rels[@]}
  local started=$SECONDS last_status=$SECONDS
  while [ "$remaining" -gt 0 ]; do
    for j in "${!rels[@]}"; do
      # a run that was killed (OOM, signal) never writes its status: don't wait for it forever
      if [ ! -f "${tmp}/${j}.rc" ] && ! kill -0 "${pids[$j]}" 2>/dev/null; then
        echo 255 >"${tmp}/${j}.rc"
        echo "(the run for ${rels[$j]} ended without reporting a result)" >>"${tmp}/${j}.log"
      fi
      if [ -f "${tmp}/${j}.rc" ] && [ -z "${reported[$j]:-}" ]; then
        reported[$j]=1
        remaining=$((remaining - 1))
        echo
        echo "##################### ${rels[$j]}: finished with exit status $(cat "${tmp}/${j}.rc") #####################"
        cat "${tmp}/${j}.log"
        [ "$(cat "${tmp}/${j}.rc")" -eq 0 ] || rc=1
      fi
    done
    if [ "$remaining" -gt 0 ]; then
      if [ $((SECONDS - last_status)) -ge "${NET_PROGRESS_SECONDS:-30}" ]; then
        last_status=$SECONDS
        for j in "${!rels[@]}"; do
          [ -z "${reported[$j]:-}" ] && echo "### still running ($((SECONDS - started))s) - $(net_last_step "${tmp}/${j}.log") ###"
        done
      fi
      sleep 2
    fi
  done
  wait

  echo
  echo "### All releases done: $([ "$rc" -eq 0 ] && echo 'every release passed' || echo 'AT LEAST ONE RELEASE FAILED') ###"
  exit "$rc"
}

# net_dispatch_parallel <script-path> <needs-controller> <release>... - goes parallel when it should
net_dispatch_parallel() {
  local script="$1" needs_controller="$2"; shift 2
  if [ -z "${NET_CHILD:-}" ] && [ "${PARALLEL:-1}" != "0" ] && [ "$#" -gt 1 ]; then
    net_run_parallel "$script" "$needs_controller" "$@"
  fi
}

net_summary() {
  echo
  echo "### Result: ${PASSED} passed, ${FAILED} failed, ${WARNED} warnings ###"
  [ "$FAILED" -eq 0 ]
}
