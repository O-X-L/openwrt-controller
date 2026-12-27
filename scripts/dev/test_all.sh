#!/usr/bin/env bash

quiet="1"
if [[ -n "$1" ]] && [[ "$1" == "-v" ]]
then
  quiet="0"
fi

if [ -t 1 ]; then
  _C_RED=$'\033[31m'; _C_GREEN=$'\033[32m'; _C_RESET=$'\033[0m'; _C_PURPLE=$'\033[1;35m'
else
  _C_RED=""; _C_GREEN=""; _C_RESET=""; _C_PURPLE=""
fi

set -u

cd "$(dirname "$0")"

# Everything (titles, verdicts and full per-test output) is also written to
# <repo-root>/tmp/test.log for later reporting. Terminal stays quiet by default
# (verdicts only); the log always captures verbose detail. Override LOG_FILE=<path>.
REPO_ROOT="$(cd ../.. && pwd)"
LOG_FILE="${LOG_FILE:-${REPO_ROOT}/tmp/test.log}"
mkdir -p "$(dirname "$LOG_FILE")"
: > "$LOG_FILE"

echo ''

function log_test_title() {
    prepend=''
    if [[ "$quiet" != "1" ]]
    then
        prepend='  '
        echo ''
        echo ''
        echo '########################################'
        echo '########################################'
    fi
    printf "%s%s%s%s\n" "$prepend" "$_C_PURPLE" "$1" "$_C_RESET"
    printf '===== %s =====\n' "$1" >> "$LOG_FILE"
    if [[ "$quiet" != "1" ]]
    then
        echo '########################################'
        echo '########################################'
        echo ''
    fi
}

function log_test_result() {
    prepend=''
    if [[ "$quiet" != "1" ]]
    then
        prepend='           '
        echo ''
        echo '###############################'
    fi
    if [[ "$1" == "0" ]]
    then
      printf "%s%sSUCCESS%s\n" "$_C_GREEN" "$prepend" "$_C_RESET"
      printf 'RESULT: SUCCESS\n' >> "$LOG_FILE"
    else
      printf "%s%sFAILED%s\n" "$_C_RED" "$prepend" "$_C_RESET"
      printf 'RESULT: FAILED\n' >> "$LOG_FILE"
    fi
    if [[ "$quiet" != "1" ]]
    then
        echo '###############################'
    fi
    echo ''
}

function run_test() {
  test_title="$1"
  test_script="$2"

  log_test_title "$test_title"
  if [[ "$quiet" == "1" ]]
  then
    bash "$test_script" >>"$LOG_FILE" 2>&1
    rc=$?
  else
    bash "$test_script" 2>&1 | tee -a "$LOG_FILE"
    rc=${PIPESTATUS[0]}
  fi
  log_test_result "$rc"
}

run_test 'Unit-Tests: Server Backend' ./test_unit_backend.sh
run_test 'Unit-Tests: Server Frontend' ./test_unit_frontend.sh
run_test 'Integration-Tests: Server Backend' ./test_integration_backend.sh
run_test 'Integration-Tests: End-to-End (WebUI)' ./test_integration_e2e_webui.sh


run_test 'Unit-Tests: Client Cleanup Script' ./test_unit_client_cleanup.sh
run_test 'Unit-Tests: Client Reinstall Script' ./test_unit_client_reinstall.sh
run_test 'Unit-Tests: Client MQTT Module' ./test_unit_client_mqtt.sh

LOG_FILE="$LOG_FILE" bash ./test_device_release_matrix.sh 2>&1 | tee -a "$LOG_FILE"

#run_test 'Integration-Tests: Client Setup' ./test_integration_device_setup.sh
#run_test 'Integration-Tests: Client Cleanup Script' ./test_integration_device_cleanup.sh
#run_test 'Integration-Tests: Client Firmware Upgrade' ./test_integration_device_upgrade.sh
#run_test 'Integration-Tests: Client Package Upgrade' ./test_integration_device_package_upgrade.sh
#run_test 'Integration-Tests: Config Templates' ./test_integration_device_config_templates.sh
#run_test 'Integration-Tests: Client Decrypt' ./test_integration_device_decrypt.sh
#run_test 'Integration-Tests: Client Update Repo' ./test_integration_device_update_repo.sh
#run_test 'Unit-Tests: Client Service' ./test_unit_client_service.sh
#run_test 'Integration-Tests: End-to-End (Device)' ./test_integration_e2e_device.sh
#run_test 'Integration-Tests: Network (Device)' ./test_integration_device_network.sh
#run_test 'Integration-Tests: TLS (Device)' ./test_integration_device_tls.sh
