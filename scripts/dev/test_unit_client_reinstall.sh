#!/usr/bin/env bash

if [[ -z "$SKIP_CLEANUP" ]]
then
  SKIP_CLEANUP=0
fi

set -euo pipefail

cd "$(dirname "$0")"
TEST_DIR="/tmp/openwrt_controller_agent_bootstrap_$(date +%s)"
mkdir -p "$TEST_DIR"

cleanup() {
    if [[ "$SKIP_CLEANUP" == "1" ]]
    then
      return
    fi
    echo "=== Cleaning up test directory: $TEST_DIR ==="
    rm -rf "$TEST_DIR"
}
trap cleanup EXIT

# Path to the script under test
REINSTALL="$(pwd)/../../client/package/controller-agent-bootstrap/files/usr/sbin/controller-agent-bootstrap.sh"

if [ ! -f "$REINSTALL" ]; then
    echo "Error: bootstrap script not found at $REINSTALL"
    exit 1
fi
chmod +x "$REINSTALL"

# A fake $PATH so apk/ip/logger can be stubbed without touching the host.
FAKE_BIN="$TEST_DIR/bin"
mkdir -p "$FAKE_BIN"

cat > "$FAKE_BIN/apk" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "${APK_LOG:?}"
case "$1" in
  info)
    if [ "${FAKE_APK_INSTALLED:-0}" = "1" ]; then echo "controller-agent-1.3.2-r1"; fi
    exit 0
    ;;
  update)
    exit "${FAKE_APK_UPDATE_RC:-0}"
    ;;
  add)
    case "${2:-}" in
      controller-agent)
        [ "${FAKE_APK_ADD_RC:-0}" -eq 0 ] && echo "ok"
        exit "${FAKE_APK_ADD_RC:-0}"
        ;;
      *) exit 1 ;;
    esac
    ;;
  list)
    if [ "${2:-}" = "--installed" ]; then
      [ -s "${APK_STATE_FILE:?}" ] && cat "${APK_STATE_FILE:?}"
    else
      echo "controller-agent-${FAKE_APK_AVAILABLE_VERSION:-1.3.2-r1}"
    fi
    exit 0
    ;;
  upgrade)
    case "${2:-}" in
      controller-agent)
        if [ "${FAKE_APK_UPGRADE_RC:-0}" -eq 0 ]; then
          echo "controller-agent-${FAKE_APK_AVAILABLE_VERSION:-1.3.2-r1}" > "${APK_STATE_FILE:?}"
        fi
        exit "${FAKE_APK_UPGRADE_RC:-0}"
        ;;
      *) exit 1 ;;
    esac
    ;;
esac
exit 0
EOF

cat > "$FAKE_BIN/ip" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "${IP_LOG:?}"
if [ "$1" = "route" ] && [ "$2" = "show" ]; then
  if [ "${FAKE_IP_NO_ROUTE:-0}" != "1" ]; then
    echo "default via 192.0.2.1 dev eth0"
  fi
fi
exit 0
EOF

cat > "$FAKE_BIN/logger" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "${LOGGER_OUT:?}"
exit 0
EOF

cat > "$FAKE_BIN/wifi" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "${WIFI_LOG:?}"
exit 0
EOF

cat > "$FAKE_BIN/uhttpd" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "${UHTTPD_LOG:?}"
exit 0
EOF

cat > "$FAKE_BIN/controller-agent-init" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "${CA_INIT_LOG:?}"
exit 0
EOF

chmod +x "$FAKE_BIN/apk" "$FAKE_BIN/ip" "$FAKE_BIN/logger" "$FAKE_BIN/wifi" "$FAKE_BIN/uhttpd" "$FAKE_BIN/controller-agent-init"

# Shared state the stubs and test cases rely on.
export APK_LOG="$TEST_DIR/apk.log"
export IP_LOG="$TEST_DIR/ip.log"
export LOGGER_OUT="$TEST_DIR/logger.out"
export WIFI_LOG="$TEST_DIR/wifi.log"
export UHTTPD_LOG="$TEST_DIR/uhttpd.log"
export CA_INIT_LOG="$TEST_DIR/ca_init.log"
export APK_STATE_FILE="$TEST_DIR/apk_installed_version"
export REPO_CA_CERT="$TEST_DIR/repo.ca.crt"
export CA_BUNDLE="$TEST_DIR/ca-certificates.crt"
export MEMINFO_FILE="$TEST_DIR/meminfo"
export LOADAVG_FILE="$TEST_DIR/loadavg"
export CPUINFO_FILE="$TEST_DIR/cpuinfo"
export PATH="$FAKE_BIN:$PATH"

# Stub knobs - exported so the fake apk/ip (child processes) see them.
export FAKE_APK_INSTALLED=0
export FAKE_APK_UPDATE_RC=0
export FAKE_APK_ADD_RC=0
export FAKE_APK_AVAILABLE_VERSION=1.3.2-r1
export FAKE_APK_UPGRADE_RC=0
export FAKE_IP_NO_ROUTE=0
export FAKE_MEM_AVAILABLE_KB=0
export FAKE_CPU_LOAD=0.0
export FAKE_CPU_CORES=1

# The bootstrap script's absolute init-script paths, pointed at the stubs.
export UHTTPD_INIT="$FAKE_BIN/uhttpd"
export CONTROLLER_AGENT_INIT="$FAKE_BIN/controller-agent-init"

# Short, deterministic loops (the stubs control the *outcomes*, not real time).
export NETWORK_WAIT_TRIES=60
export NETWORK_WAIT_SEC=0
export REINSTALL_TRIES=3
export REINSTALL_RETRY_SEC=0

# Colors only when stdout is a real terminal, so piping/redirecting a run
# doesn't litter the output with escape codes.
if [ -t 1 ]; then
    C_GREEN="$(printf '\033[32m')"
    C_RED="$(printf '\033[31m')"
    C_RESET="$(printf '\033[0m')"
else
    C_GREEN=""
    C_RED=""
    C_RESET=""
fi

print_result() {
    if [ "$1" -eq 0 ]; then
        printf '%s✅ [PASS] %s%s\n' "$C_GREEN" "$2" "$C_RESET"
    else
        printf '%s❌ [FAIL] %s%s\n' "$C_RED" "$2" "$C_RESET"
        exit 1
    fi
}

# assert <description> <command...> - runs the command (in an `if`, so a failure
# doesn't trip `set -e`) and reports PASS/FAIL.
assert() {
    local desc="$1"
    shift
    if "$@"; then
        print_result 0 "$desc"
    else
        print_result 1 "$desc"
    fi
}

echo "=== Running Controller Agent Bootstrap Tests ==="

source ./test_unit_client_reinstall_base.sh

test_case_1_noop_when_already_installed
test_case_2_reinstalls_latest
test_case_3_retries_then_fails_and_logs
test_case_4_waits_for_default_route_before_installing
test_case_5_reinjects_repo_ca_before_apk_update
test_case_6_repo_ca_injection_is_idempotent
test_case_7_no_repo_ca_is_a_noop
test_case_8_upgrade_noop_when_current
test_case_9_upgrade_stops_and_starts_agent_when_available
test_case_10_upgrade_failure_restores_ram_and_recovers_agent
test_case_11_free_ram_mode
test_case_12_restore_ram_mode
test_case_13_upgrade_skips_free_ram_when_enough_resources
test_case_14_upgrade_frees_ram_when_busy_cpu
test_case_15_upgrade_skips_free_ram_when_load_scales_with_cores

printf '%s=== All Bootstrap Tests Passed Successfully! ===%s\n' "$C_GREEN" "$C_RESET"
