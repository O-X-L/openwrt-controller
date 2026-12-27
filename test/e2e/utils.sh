#!/usr/bin/env bash
# Shared helpers for the E2E test cases under test/e2e/ - sourced, never executed
# directly. Every test case does:
#
#   cd "$(dirname "$0")/../../dev"
#   source "$(dirname "$0")/utils.sh"
#
# in that order, since these helpers assume dev/ is the working directory
# (docker-compose.yml lives there) and read $PROJECT/$API_URL/$API_TOKEN from the
# environment. `provision_device` and `start_test_device` also assume the caller has
# `declare -A DEVICE_ID CONNECT_ID CONNECT_KEY` at global scope (as every test case
# does) and write into them by index.

PROJECT="${PROJECT:-openwrt-controller}"
API_URL="${API_URL:-https://localhost:8443}"

# ---------------------------------------------------------------------------
# Result formatting - pass/fail() print a line in green/red; everything else
# (the "### ... ###" progress notes) stays plain so the colored lines stand out
# as the actual results. Colors only apply when stdout is a real terminal, so
# piping/redirecting a run's output doesn't litter it with escape codes.
# ---------------------------------------------------------------------------
if [ -t 1 ]; then
  _C_RED=$'\033[31m'; _C_GREEN=$'\033[32m'; _C_RESET=$'\033[0m'; _C_PURPLE=$'\033[1;35m'
else
  _C_RED=""; _C_GREEN=""; _C_RESET=""; _C_PURPLE=""
fi

pass() { printf '%s%s%s\n' "$_C_GREEN" "$*" "$_C_RESET"; }
fail() { printf '%s%s%s\n' "$_C_RED" "$*" "$_C_RESET"; }
heading() { printf '%s%s%s\n' "$_C_PURPLE" "$*" "$_C_RESET"; }

# dump_container_logs <container> [<container> ...] - tails each container's logs
# under a labeled header. Call on a connection/timeout failure instead of guessing
# why - e.g. a device that never connects could be rejected by the broker's mTLS
# listener (owrt_controller_api) or never reach it; only the logs say which.
dump_container_logs() {
  local name
  for name in "$@"; do
    echo "--- $name logs ---"
    docker logs "$name" 2>&1 | tail -30
  done
}

# ---------------------------------------------------------------------------
# API helpers - the only place that knows about URLs/headers/JSON shapes, so
# a new call just means adding a function here.
# ---------------------------------------------------------------------------

# api_call <method> <path> [json-body] -> prints the raw response body
#
# --max-time bounds a single call: if the api container is still starting (rather
# than refusing the connection), a plain curl can hang far longer than any test
# timeout - and every deadline-based wait_for_* helper (wait_for_task included, via
# get_task) polls by calling this in a loop, so one hung call would silently defeat
# the deadline it's counted against.
api_call() {
  local method="$1" path="$2" body="${3:-}"
  local args=(-sk --max-time 10 -X "$method" "$API_URL$path" -H "Content-Type: application/json")
  [ -n "${API_TOKEN:-}" ] && args+=(-H "Authorization: Bearer ${API_TOKEN}")
  [ -n "$body" ] && args+=(-d "$body")
  curl "${args[@]}"
}

# bootstrap_admin_token logs in with the dev admin credentials and creates an API
# token for the test cases' Bearer auth, exporting it as $API_TOKEN. The controller
# no longer seeds a token (auth is username+password now), so this is the one-time
# setup step after the stack is up. Exits non-zero on failure.
bootstrap_admin_token() {
  local jar="${TMPDIR:-/tmp}/owrt-e2e-cookies-$$.txt"
  curl -sk --max-time 10 -c "$jar" -H "Content-Type: application/json" \
    -d "{\"username\":\"${ADMIN_USERNAME:-admin}\",\"password\":\"${ADMIN_PASSWORD:-dev-admin-password}\"}" \
    "$API_URL/a/session" >/dev/null || { rm -f "$jar"; return 1; }
  local csrf
  csrf="$(awk '$6=="csrf"{print $7}' "$jar")"
  local token
  token="$(curl -sk --max-time 10 -b "$jar" -H "X-CSRF-Token: ${csrf}" -H "Content-Type: application/json" \
    -d '{"label":"e2e"}' "$API_URL/a/token" | jq -r '.token')" || { rm -f "$jar"; return 1; }
  rm -f "$jar"
  [ -n "$token" ] && [ "$token" != "null" ] || return 1
  API_TOKEN="$token"
  export API_TOKEN
}

# wait_for_api_ready <timeout_sec> - polls the unauthenticated GET /healthz
# endpoint on the api container until it responds.
wait_for_api_ready() {
  local timeout="$1"
  local deadline=$((SECONDS + timeout))
  while [ "$SECONDS" -lt "$deadline" ]; do
    curl -sfk --max-time 3 "$API_URL/healthz" 2>/dev/null | grep -q '"status":"ok"' && return 0
    sleep 1
  done
  return 1
}

# onboard_device <name> -> prints the raw onboarding JSON (id, connect_id,
# connect_key, ca_cert_pem, client_cert_pem, client_key_pem, ...)
onboard_device() {
  api_call POST "/api/devices" "$(jq -nc --arg name "$1" '{name: $name}')"
}

# delete_device <device_id>
delete_device() {
  api_call DELETE "/api/devices/$1" >/dev/null
}

# create_generic_task <device_id> <shell-command> -> prints the raw task JSON
create_generic_task() {
  local device_id="$1" cmd="$2"
  api_call POST "/api/devices/$device_id/tasks" "$(jq -nc --arg task "$cmd" '{task: $task, triggers: ["end"]}')"
}

# create_config_update <device_id> <file_path> <file_content> <apply_cmd> <verify_cmd>
# -> prints the raw task JSON. One file / one apply / one verify command, since
# that's all today's test cases need - call api_call directly for more of each.
create_config_update() {
  local device_id="$1" file_path="$2" file_content="$3" apply_cmd="$4" verify_cmd="$5"
  api_call POST "/api/devices/$device_id/config" "$(jq -nc \
    --arg path "$file_path" --arg content "$file_content" \
    --arg apply "$apply_cmd" --arg verify "$verify_cmd" \
    '{files: {($path): $content}, apply: [$apply], verify: [$verify]}')"
}

# get_task <task_id> -> prints the raw task JSON
get_task() {
  api_call GET "/api/tasks/$1"
}

# wait_for_task <task_id> <timeout_sec> -> prints the last-seen task JSON on stdout;
# exit status reflects whether it reached ANY terminal status
# (finished/failed/failed_rolled_back/timed_out) within the timeout - only that the
# task stopped moving, not that it succeeded. Callers re-inspect .status/.events
# afterward to assert the *specific* outcome they expect.
wait_for_task() {
  local task_id="$1" timeout="$2"
  local deadline=$((SECONDS + timeout))
  local status="" task=""
  while [ "$SECONDS" -lt "$deadline" ]; do
    task=$(get_task "$task_id")
    status=$(echo "$task" | jq -r '.status // empty')
    case "$status" in
      finished|failed|failed_rolled_back|timed_out) break ;;
    esac
    sleep 0.5
  done
  echo "$task"
  case "$status" in
    finished|failed|failed_rolled_back|timed_out) return 0 ;;
    *) return 1 ;;
  esac
}

# get_last_stats <device_id> <monitor_type> [n] -> prints the raw stats JSON array
# (see internal/apiserver/stat.HandleGetLast), most-recent first. n defaults to 1 -
# every caller today only needs the latest value.
get_last_stats() {
  local device_id="$1" monitor_type="$2" n="${3:-1}"
  api_call GET "/api/stats_device/$device_id/last/$monitor_type?n=$n"
}

# wait_for_stat <device_id> <monitor_type> <timeout_sec> -> prints the last-seen
# stats array on stdout; exit status reflects whether at least one value was recorded
# within the timeout. Monitoring-tasks (internal/monitor.Tasks) are dispatched on
# internal/scheduler's own ticker, not on-demand like create_generic_task - size
# timeout off the interval the stack is actually running (OWC_MONITOR_INTERVAL_SEC -
# see monitoring_stats.sh), not a hardcoded value.
wait_for_stat() {
  local device_id="$1" monitor_type="$2" timeout="$3"
  local deadline=$((SECONDS + timeout))
  local stats="[]"
  while [ "$SECONDS" -lt "$deadline" ]; do
    stats=$(get_last_stats "$device_id" "$monitor_type")
    [ "$(echo "$stats" | jq 'length')" -gt 0 ] && break
    sleep 1
  done
  echo "$stats"
  [ "$(echo "$stats" | jq 'length')" -gt 0 ]
}

# get_device <device_id> -> prints the raw device JSON
get_device() {
  api_call GET "/api/devices/$1"
}

# wait_for_device_managed <device_id> <timeout_sec> -> polls until the device has a
# hardware model linked (types.Device.Model, non-null) - internal/monitor
# .TypeHardwareModel is a scheduled monitoring-task like any other (scheduler ticker,
# not on-demand), so a freshly-connected device needs at least one tick before it
# links - same timing caveat as wait_for_stat. A device with no model stays
# "unmanaged": config-update dispatch is rejected outright
# (internal/apiserver/task.HandleCreateConfig) - callers must wait for this before
# create_config_update.
wait_for_device_managed() {
  local device_id="$1" timeout="$2"
  local deadline=$((SECONDS + timeout))
  local device="{}"
  while [ "$SECONDS" -lt "$deadline" ]; do
    device=$(get_device "$device_id")
    [ "$(echo "$device" | jq -r '.model // empty')" != "" ] && break
    sleep 0.5
  done
  echo "$device"
  [ "$(echo "$device" | jq -r '.model // empty')" != "" ]
}

# assert_task_events <task_json> <event1> [event2 ...] - fails unless the task's
# events array is EXACTLY the given sequence of "event" values, in order. Exact
# sequence (not "contains") on purpose: for a config update, a wrong count or order
# (e.g. "apply" before "start", or "start" sent but "apply" silently dropped) is a
# real bug in the agent's handle_config_update flow (controller-agent.lua), not a
# test-assertion nuance - see Design.md's "Config-Update" for why the step-by-step
# reporting exists. Each stored event is a raw JSON object appended verbatim
# (internal/db/store_task.go's AppendTaskEvent) into that array - but the task's
# `events` field (internal/types.Task's EventsJSON) is a plain Go string, so the API
# returns a JSON *string* containing that array's text, not a nested array - hence
# the `fromjson` before indexing.
assert_task_events() {
  local task_json="$1"; shift
  local expected got
  expected=$(printf '%s\n' "$@" | jq -R . | jq -sc .)
  got=$(echo "$task_json" | jq -c '[(.events | fromjson)[].event]')
  if [ "$got" != "$expected" ]; then
    fail "FAIL: expected config-update events $expected, got $got"
    return 1
  fi
  pass "  OK: agent sent exactly the expected events: $expected"
}

# ---------------------------------------------------------------------------
# Device helpers - onboarding via the API and starting/waiting on the real
# containerized agent. The embedded broker (internal/mqttservice.EmbeddedBroker)
# authenticates devices directly against the devices table, so a normal
# onboard_device call is all the provisioning a device ever needs - no separate
# broker-side credential step exists anymore.
# ---------------------------------------------------------------------------

# provision_device <index> <name> <certs_dir> -> onboards <name> and writes
# its certs into <certs_dir>. Populates DEVICE_ID/CONNECT_ID/CONNECT_KEY[<index>]
# in the caller's arrays.
provision_device() {
  local idx="$1" name="$2" certs_dir="$3"
  local resp id
  resp=$(onboard_device "$name")
  id=$(echo "$resp" | jq -r '.id // empty')
  if [ -z "$id" ]; then
    fail "FAIL: onboarding $name failed: $resp"
    return 1
  fi
  DEVICE_ID[$idx]="$id"
  CONNECT_ID[$idx]=$(echo "$resp" | jq -r '.connect_id')
  CONNECT_KEY[$idx]=$(echo "$resp" | jq -r '.connect_key')

  mkdir -p "$certs_dir"
  echo "$resp" | jq -r '.ca_cert_pem' > "$certs_dir/ca.crt"
  echo "$resp" | jq -r '.client_cert_pem' > "$certs_dir/client.crt"
  echo "$resp" | jq -r '.client_key_pem' > "$certs_dir/client.key"
}

compose_wrapper() {
  docker compose -p "$PROJECT" --progress quiet \
  -f "${REPO_ROOT}/dev/docker-compose.yml" \
  "$@"
}

# clean_generated_client_certs removes every onboarding-generated client cert/key
# from dev/certs/clients/ (see internal/pki.WriteClientCert, written by the api
# container - as its own container user, controllersvc uid 10001, server/backend/
# Dockerfile - into its /data/pki/clients bind mount). `docker compose down` alone
# never touches this: it's a bind mount, not a named volume, so nothing about tearing
# the stack down removes host content.
#
# A plain host-side `rm` works despite the uid mismatch - deleting a file only
# requires write+execute permission on its *parent directory*, never on the file
# itself. cmd/devcerts leaves this directory world-writable (777, no sticky bit) for
# exactly this reason, so no same-uid container is needed to delete.
clean_generated_client_certs() {
  rm -f "${REPO_ROOT}/dev/certs/clients/"*.crt "${REPO_ROOT}/dev/certs/clients/"*.key
}

# assert_client_certs_writable fails fast - before the stack is brought up and
# any test case runs - if dev/certs/clients/ (the bind mount the api container
# writes onboarded devices' client certs into, running as DOCKER_UID/GID = the
# invoking host user) isn't writable. A wrong owner/mode here (e.g. the directory
# was recreated by Docker as nobody/755) makes every device onboarding fail with a
# late, confusing "Failed to create device", so surface it up front instead.
assert_client_certs_writable() {
  local clients_dir="${REPO_ROOT}/dev/certs/clients"
  local probe
  if [ ! -d "$clients_dir" ]; then
    echo "ERROR: $clients_dir does not exist." >&2
    echo "       The API container writes onboarded device client certificates there" >&2
    echo "       (docker-compose.yml mounts it at /data/pki/clients/); without it every" >&2
    echo "       device onboarding fails with 'Failed to create device'." >&2
    echo "       Fix: run scripts/dev/init_dev.sh to generate the dev PKI and this directory." >&2
    exit 1
  fi
  if ! probe="$(mktemp "${clients_dir}/.write-probe.XXXXXX" 2>/dev/null)"; then
    echo "ERROR: $clients_dir is not writable by the current user ($(id -un), uid $(id -u))." >&2
    echo "       The API container runs as DOCKER_UID/DOCKER_GID ($(id -u)/$(id -g)) and writes" >&2
    echo "       onboarded device client certificates there, so device onboarding fails with" >&2
    echo "       'Failed to create device'." >&2
    echo "       Fix: chmod 777 $clients_dir   (or run scripts/dev/init_dev.sh)." >&2
    exit 1
  fi
  rm -f "$probe"
}

# start_test_device <index> <certs_dir> - starts a "test-device" container for the
# device at CONNECT_ID/CONNECT_KEY[<index>] (see provision_device). Connects straight
# to api (the merged container - both the HTTP API and the embedded MQTT broker live
# there; no reverse-proxy in front of either).
start_test_device() {
  local idx="$1" certs_dir="$2"
  compose_wrapper run -d --rm --name "test-device-$idx" \
    -e AGENT_SERVER=api \
    -e AGENT_SERVER_PORT=8883 \
    -e AGENT_CONNECT_ID="${CONNECT_ID[$idx]}" \
    -e AGENT_CONNECT_KEY="${CONNECT_KEY[$idx]}" \
    -v "$certs_dir:/etc/controller-agent/certs:ro" \
    test-device >/dev/null
}

# wait_for_device_connected <container_name> <timeout_sec>
wait_for_device_connected() {
  local name="$1" timeout="$2"
  local deadline=$((SECONDS + timeout))
  while [ "$SECONDS" -lt "$deadline" ]; do
    docker logs "$name" 2>&1 | grep -q "Connected to broker as:" && return 0
    sleep 0.5
  done
  return 1
}
