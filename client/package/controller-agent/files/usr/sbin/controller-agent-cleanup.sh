#!/bin/sh
# Documentation: docs_dev/client/agent.md ("Cleanup script")

TASK_DIR="${TASK_DIR:-/etc/controller-agent/tasks}"
BACKUP_DIR="${BACKUP_DIR:-/etc/controller-agent/config_backup}"
STAGING_DIR="${STAGING_DIR:-/etc/controller-agent/staging}"
UPGRADE_IMAGE_PATH="${UPGRADE_IMAGE_PATH:-/tmp/firmware-upgrade.bin}"

TASK_MAX_AGE_MIN="${TASK_MAX_AGE_MIN:-1440}"
STAGING_MAX_AGE_MIN="${STAGING_MAX_AGE_MIN:-60}"
FIRMWARE_IMAGE_MAX_AGE_MIN="${FIRMWARE_IMAGE_MAX_AGE_MIN:-60}"

BACKUP_COUNT_THRESHOLD="${BACKUP_COUNT_THRESHOLD:-30}"
BACKUP_MAX_AGE_FROM_NEWEST_MIN="${BACKUP_MAX_AGE_FROM_NEWEST_MIN:-30}"

cleanup_task_files() {
    [ -d "$TASK_DIR" ] || return 0

    find "$TASK_DIR" -maxdepth 1 -type f -mmin "+${TASK_MAX_AGE_MIN}" 2>/dev/null | while IFS= read -r f; do
        echo "controller-agent-cleanup: removing orphaned task-file: $f"
        rm -f "$f"
    done
}

newest_backup_age_min() {
    lo=0
    hi=10080
    if ! find "$BACKUP_DIR" -maxdepth 1 -type f -mmin "-${hi}" 2>/dev/null | grep -q .; then
        echo "$hi"
        return 0
    fi
    while [ $((hi - lo)) -gt 1 ]; do
        mid=$(( (lo + hi) / 2 ))
        if find "$BACKUP_DIR" -maxdepth 1 -type f -mmin "-${mid}" 2>/dev/null | grep -q .; then
            hi=$mid
        else
            lo=$mid
        fi
    done
    echo "$hi"
}

cleanup_config_backups() {
    [ -d "$BACKUP_DIR" ] || return 0

    backup_count=$(find "$BACKUP_DIR" -maxdepth 1 -type f 2>/dev/null | wc -l)
    [ "$backup_count" -gt "$BACKUP_COUNT_THRESHOLD" ] || return 0

    newest_age_min=$(newest_backup_age_min)
    cutoff_age_min=$(( newest_age_min + BACKUP_MAX_AGE_FROM_NEWEST_MIN ))
    echo "controller-agent-cleanup: backup_count=${backup_count} newest_age_min=${newest_age_min} cutoff_age_min=${cutoff_age_min}" >&2

    find "$BACKUP_DIR" -maxdepth 1 -type f -mmin "+${cutoff_age_min}" 2>/dev/null | while IFS= read -r f; do
        echo "controller-agent-cleanup: removing stale config-backup: $f"
        rm -f "$f"
    done
}

cleanup_staged_files() {
    [ -d "$STAGING_DIR" ] || return 0

    find "$STAGING_DIR" -maxdepth 1 -type f -mmin "+${STAGING_MAX_AGE_MIN}" 2>/dev/null | while IFS= read -r f; do
        echo "controller-agent-cleanup: removing orphaned staged file: $f"
        rm -f "$f"
    done
}

cleanup_firmware_image() {
    local dir
    dir="$(dirname "$UPGRADE_IMAGE_PATH")"
    [ -d "$dir" ] || return 0

    find "$dir" -maxdepth 1 -type f -name "$(basename "$UPGRADE_IMAGE_PATH")" -mmin "+${FIRMWARE_IMAGE_MAX_AGE_MIN}" 2>/dev/null | while IFS= read -r f; do
        echo "controller-agent-cleanup: removing orphaned firmware image: $f"
        rm -f "$f"
    done
}

cleanup_task_files
cleanup_config_backups
cleanup_staged_files
cleanup_firmware_image
