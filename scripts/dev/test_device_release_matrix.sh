#!/usr/bin/env bash
# Runs the device-side integration suites against every OpenWrt release in the matrix
# (Roadmap A7), so a regression that only shows on one release's userland or feed
# contents (e.g. lua-eco 3.x on 25.12.x vs 4.x on the snapshot) is caught, and prints
# one summary table.
#
# Suites exercising one rootfs run once per release via OPENWRT_RELEASE (the variable
# client/test/build_openwrt_rootfs_image.sh reads): setup, cleanup, update_repo, upgrade,
# config_templates, e2e_device. The unit_client, network, tls and decrypt suites loop over
# releases themselves (OPENWRT_RELEASES), so they run once.
#
# Usage: scripts/dev/test_device_release_matrix.sh
# Env:   OPENWRT_RELEASES  releases to test (default "25.12.6 snapshot")
#        SUITES            subset/order of: unit_client config_templates network tls decrypt e2e_device setup cleanup update_repo upgrade
#                          (default: all - setup, cleanup, update_repo and upgrade build the apk package first and take minutes each)
#        -v                show each suite's full output instead of just the verdict

set -uo pipefail

cd "$(dirname "$0")"

RELEASES="${OPENWRT_RELEASES:-25.12.6 snapshot}"
SUITES="${SUITES:-unit_client config_templates network tls decrypt e2e_device setup cleanup update_repo upgrade}"
VERBOSE=0; [ "${1:-}" = "-v" ] && VERBOSE=1
# LOG_FILE, when set, receives each suite's full output in quiet mode (instead of
# /dev/null) so scripts/dev/test_all.sh can capture the device-test detail in the
# same log it writes its own verdicts to - see its `tee` of this script.
LOG_FILE="${LOG_FILE:-}"

declare -A RESULT
OVERALL=0

if [[ "$VERBOSE" == "1" ]]
then
  quiet="0"
else
  quiet="1"
fi

if [ -t 1 ]; then
  _C_RED=$'\033[31m'; _C_GREEN=$'\033[32m'; _C_RESET=$'\033[0m'; _C_PURPLE=$'\033[1;35m'
else
  _C_RED=""; _C_GREEN=""; _C_RESET=""; _C_PURPLE=""
fi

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
    else
      printf "%s%sFAILED%s\n" "$_C_RED" "$prepend" "$_C_RESET"
    fi
    if [[ "$quiet" != "1" ]]
    then
        echo '###############################'
    fi
    echo ''
}

run_matrix_test() { # <label> <script> [env assignments...]
  local title="$1" script="$2"; shift 2
  log_test_title "$title"
  if [ "$VERBOSE" = 1 ]; then
    env "$@" bash "./${script}"
  elif [ -n "$LOG_FILE" ]; then
    env "$@" bash "./${script}" >>"$LOG_FILE" 2>&1
  else
    env "$@" bash "./${script}" >/dev/null 2>&1
  fi
  local rc=$?
  RESULT["$title"]=$rc
  [ "$rc" -eq 0 ] || OVERALL=1
  log_test_result "$rc"
}

for suite in $SUITES; do
  case "$suite" in
    unit_client)
      title="Unit-Tests: Client Service"
      run_matrix_test "${title} @ OpenWRT ${RELEASES// /|}" "test_unit_client_service.sh" "OPENWRT_RELEASES=${RELEASES}" ;;

    setup)
      title="Integration-Tests: Client Setup"
      for rel in $RELEASES;
      do
        run_matrix_test "${title} @ OpenWRT ${rel}" "test_integration_device_${suite}.sh" "OPENWRT_RELEASE=${rel}";
      done ;;

    cleanup)
      title="Integration-Tests: Client Cleanup Script"
      for rel in $RELEASES;
      do
        run_matrix_test "${title} @ OpenWRT ${rel}" "test_integration_device_${suite}.sh" "OPENWRT_RELEASE=${rel}";
      done ;;

    update_repo)
      title="Integration-Tests: Client update_repo.sh"
      for rel in $RELEASES;
      do
        run_matrix_test "${title} @ OpenWRT ${rel}" "test_integration_device_${suite}.sh" "OPENWRT_RELEASE=${rel}";
      done ;;

    upgrade)
      title="Integration-Tests: Client Firmware Upgrade"
      for rel in $RELEASES;
      do
        run_matrix_test "${title} @ OpenWRT ${rel}" "test_integration_device_upgrade.sh" "OPENWRT_RELEASE=${rel}";
      done ;;

    config_templates)
      title="Integration-Tests: Config Templates"
      for rel in $RELEASES;
      do
        run_matrix_test "${title} @ OpenWRT ${rel}" "test_integration_device_${suite}.sh" "OPENWRT_RELEASE=${rel}";
      done ;;

    e2e_device)
      title="Integration-Tests: End-to-End (Device)"
      for rel in $RELEASES;
      do
        run_matrix_test "${title} @ OpenWRT ${rel}" "test_integration_e2e_device.sh" "OPENWRT_RELEASE=${rel}";
      done ;;

    network)
      title="Integration-Tests: Network (Device)"
      run_matrix_test "${title} @ OpenWRT ${RELEASES// /|}" "test_integration_device_${suite}.sh" "OPENWRT_RELEASES=${RELEASES}" ;;

    tls)
      title="Integration-Tests: TLS (Device)"
      run_matrix_test "${title} @ OpenWRT ${RELEASES// /|}" "test_integration_device_${suite}.sh" "OPENWRT_RELEASES=${RELEASES}" ;;

    decrypt)
      title="Integration-Tests: Onboarding Decrypt (Device)"
      run_matrix_test "${title} @ OpenWRT ${RELEASES// /|}" "test_integration_device_${suite}.sh" "OPENWRT_RELEASES=${RELEASES}" ;;

    *) echo "unknown suite: ${suite}"; OVERALL=1 ;;
  esac
done

exit "$OVERALL"
