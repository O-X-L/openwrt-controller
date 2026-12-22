#!/usr/bin/env bash

if [[ -z "$SKIP_CLEANUP" ]]
then
  SKIP_CLEANUP=0
fi

set -euo pipefail

cd "$(dirname "$0")"
TEST_DIR="/tmp/openwrt_controller_agent_cleanup_$(date +%s)"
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

# Path to the cleanup script under test
CLEANUP="$(pwd)/../../client/package/controller-agent/files/usr/sbin/controller-agent-cleanup.sh"

if [ ! -f "$CLEANUP" ]; then
    echo "Error: Cleanup script not found at $CLEANUP"
    exit 1
fi

# Ensure it is executable
chmod +x "$CLEANUP"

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

echo "=== Running Controller Agent Cleanup Tests ==="

source ../../client/test/test_unit_cleanup.sh

test_case_1_old_task_file_removed
test_case_2_recent_task_file_kept
test_case_3_backups_below_threshold_kept
test_case_4_stale_backups_purged_relative_to_newest
test_case_5_missing_dirs_do_not_error
test_case_6_orphaned_staged_files_purged
test_case_7_orphaned_firmware_image_purged

printf '%s=== All Cleanup Tests Passed Successfully! ===%s\n' "$C_GREEN" "$C_RESET"
