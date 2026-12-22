function test_case_1_old_task_file_removed() {
	# -------------------------------------------------------------
	# Test 1: A task-file older than 1 day is removed
	# -------------------------------------------------------------
        echo "=> [TEST] 1"
	TASK_DIR="${TEST_DIR}/test_1_tasks"
	BACKUP_DIR="${TEST_DIR}/test_1_backups"
	mkdir -p "$TASK_DIR" "$BACKUP_DIR"

	OLD_FILE="${TASK_DIR}/config_old"
	touch -d "@$(( $(date +%s) - 2 * 86400 ))" "$OLD_FILE"

	TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" "$CLEANUP"

	[ ! -f "$OLD_FILE" ]
	print_result $? "1 | Task-file older than 1 day is removed"
}

function test_case_2_recent_task_file_kept() {
	# -------------------------------------------------------------
	# Test 2: A recent task-file is left alone
	# -------------------------------------------------------------
        echo "=> [TEST] 2"
	TASK_DIR="${TEST_DIR}/test_2_tasks"
	BACKUP_DIR="${TEST_DIR}/test_2_backups"
	mkdir -p "$TASK_DIR" "$BACKUP_DIR"

	RECENT_FILE="${TASK_DIR}/generic_recent"
	touch "$RECENT_FILE"

	TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" "$CLEANUP"

	[ -f "$RECENT_FILE" ]
	print_result $? "2 | Recent task-file is kept"
}

function test_case_3_backups_below_threshold_kept() {
	# -------------------------------------------------------------
	# Test 3: <= 30 config-backups: nothing purged, regardless of age
	# -------------------------------------------------------------
        echo "=> [TEST] 3"
	TASK_DIR="${TEST_DIR}/test_3_tasks"
	BACKUP_DIR="${TEST_DIR}/test_3_backups"
	mkdir -p "$TASK_DIR" "$BACKUP_DIR"

	for i in $(seq 1 30); do
		f="${BACKUP_DIR}/%etc%config%file${i}"
		touch -d "@$(( $(date +%s) - i * 3600 ))" "$f"
	done

	TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" "$CLEANUP"

	COUNT=$(find "$BACKUP_DIR" -maxdepth 1 -type f | wc -l)
	[ "$COUNT" -eq 30 ]
	print_result $? "3 | At exactly 30 backups (not over threshold), none purged (found $COUNT)"
}

function test_case_4_stale_backups_purged_relative_to_newest() {
	# -------------------------------------------------------------
	# Test 4: > 30 config-backups, some far older than the newest one:
	# only the stale ones (older than 30min before the newest) are purged
	# -------------------------------------------------------------
        echo "=> [TEST] 4"
	TASK_DIR="${TEST_DIR}/test_4_tasks"
	BACKUP_DIR="${TEST_DIR}/test_4_backups"
	mkdir -p "$TASK_DIR" "$BACKUP_DIR"

	NOW=$(date +%s)

	# 5 stale files: clearly older than 30min before the newest file
	for i in $(seq 1 5); do
		touch -d "@$(( NOW - 7200 - i ))" "${BACKUP_DIR}/%etc%config%stale${i}"
	done

	# 30 fresh files: all within the same batch/minute as the newest file
	for i in $(seq 1 30); do
		touch -d "@$(( NOW - i ))" "${BACKUP_DIR}/%etc%config%fresh${i}"
	done

	TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" "$CLEANUP"

	STALE_LEFT=$(find "$BACKUP_DIR" -maxdepth 1 -type f -name '%etc%config%stale*' | wc -l)
	FRESH_LEFT=$(find "$BACKUP_DIR" -maxdepth 1 -type f -name '%etc%config%fresh*' | wc -l)

	[ "$STALE_LEFT" -eq 0 ] && [ "$FRESH_LEFT" -eq 30 ]
	print_result $? "4 | Stale backups purged (found $STALE_LEFT), fresh batch kept (found $FRESH_LEFT)"
}

function test_case_5_missing_dirs_do_not_error() {
	# -------------------------------------------------------------
	# Test 5: Neither dir existing yet is a no-op, not an error
	# -------------------------------------------------------------
        echo "=> [TEST] 5"
	TASK_DIR="${TEST_DIR}/test_5_tasks_missing"
	BACKUP_DIR="${TEST_DIR}/test_5_backups_missing"

	TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" "$CLEANUP"

	[ "$?" -eq 0 ]
	print_result $? "5 | Missing task/backup dirs handled without error"
}

function test_case_6_orphaned_staged_files_purged() {
	# -------------------------------------------------------------
	# Test 6: A staged file older than 60 min is removed, a fresh one kept
	# -------------------------------------------------------------
        echo "=> [TEST] 6"
	TASK_DIR="${TEST_DIR}/test_6_tasks"
	BACKUP_DIR="${TEST_DIR}/test_6_backups"
	STAGING_DIR="${TEST_DIR}/test_6_staging"
	mkdir -p "$TASK_DIR" "$BACKUP_DIR" "$STAGING_DIR"

	OLD_FILE="${STAGING_DIR}/%etc%config%network"
	FRESH_FILE="${STAGING_DIR}/%etc%config%wireless"
	touch -d "@$(( $(date +%s) - 2 * 3600 ))" "$OLD_FILE"
	touch "$FRESH_FILE"

	TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" STAGING_DIR="$STAGING_DIR" "$CLEANUP"

	[ ! -f "$OLD_FILE" ] && [ -f "$FRESH_FILE" ]
	print_result $? "6 | Orphaned staged file is removed, a fresh one is kept"
}

function test_case_7_orphaned_firmware_image_purged() {
	# -------------------------------------------------------------
	# Test 7: A firmware image older than 60 min is removed, a fresh one kept
	# -------------------------------------------------------------
        echo "=> [TEST] 7"
	TASK_DIR="${TEST_DIR}/test_7_tasks"
	BACKUP_DIR="${TEST_DIR}/test_7_backups"
	mkdir -p "$TASK_DIR" "$BACKUP_DIR"

	OLD_IMG="${TEST_DIR}/test_7_firmware_old.bin"
	FRESH_IMG="${TEST_DIR}/test_7_firmware_fresh.bin"
	touch -d "@$(( $(date +%s) - 2 * 3600 ))" "$OLD_IMG"
	touch "$FRESH_IMG"

	TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" UPGRADE_IMAGE_PATH="$OLD_IMG" "$CLEANUP"
	TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" UPGRADE_IMAGE_PATH="$FRESH_IMG" "$CLEANUP"

	[ ! -f "$OLD_IMG" ] && [ -f "$FRESH_IMG" ]
	print_result $? "7 | Orphaned firmware image is removed, a fresh one is kept"
}
