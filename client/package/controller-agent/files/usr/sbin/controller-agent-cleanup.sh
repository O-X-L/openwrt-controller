#!/bin/sh
# Hourly safety-net cleanup for orphaned task-files, config-backups and staged files left
# behind by an interrupted controller-agent run (crash, kill -9, power loss).
# Under normal operation both are already removed by controller-agent.lua
# itself at the end of every task (unregister_task/cleanup_config_backups) -
# this only ever has anything to do after that path was never reached.
# Installed as an hourly cron job by the controller-agent apk package's
# postinst (see client/package/controller-agent/Makefile).

TASK_DIR="${TASK_DIR:-/etc/controller-agent/tasks}"
BACKUP_DIR="${BACKUP_DIR:-/etc/controller-agent/config_backup}"
STAGING_DIR="${STAGING_DIR:-/etc/controller-agent/staging}"
# The firmware image the upgrade handler downloads to (controller-agent.lua's
# UPGRADE_IMAGE_PATH). On abort the agent removes it itself; this only catches
# a download interrupted by a crash/kill -9, when that path was never reached.
UPGRADE_IMAGE_PATH="${UPGRADE_IMAGE_PATH:-/tmp/firmware-upgrade.bin}"

# A real task never takes anywhere near this long (COMMAND_TIMEOUT_SEC=1800s/
# 30min max, CONFIG_LOCK_TIMEOUT_MIN=60min for a stuck config lock) - a
# task-file older than this is orphaned. Env-overridable (like TASK_DIR/
# BACKUP_DIR above) so tests can use short, real elapsed-time windows
# instead of fabricating file timestamps.
TASK_MAX_AGE_MIN="${TASK_MAX_AGE_MIN:-1440}" # 1 day

# Only act once backups have piled up past a normal single batch, and even
# then only purge files clearly older than the most recent backup - not a
# fixed "keep the last N" count. backup_changed_files() backs up every
# changed file of one config-update together, so a healthy in-progress (or
# just-finished) batch's files all land within moments of each other; a gap
# bigger than this window from the newest file means those older ones are
# leftovers from a previous, never-cleaned-up run.
# A staged file only exists between its write and its rename (moments) - one
# older than this was left by an interrupted config-update.
STAGING_MAX_AGE_MIN="${STAGING_MAX_AGE_MIN:-60}"

# A firmware download is bounded by the server's 10-minute upgrade timeout, so
# an image file older than this can only be a partial download left by an
# interrupted run (the agent removes it on any normal abort).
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

# The newest backup file's age in whole minutes (find -mmin's own
# granularity) - deliberately not `stat`-based: real-device testing found
# this image's busybox `stat` doesn't yield a usable mtime via `-c '%Y'`
# (either the flag or the applet itself isn't there), which used to make
# cleanup_config_backups() silently no-op forever. `find -mmin` is already
# relied on elsewhere in this script and confirmed working, so this uses
# only that: a binary search over minute-thresholds (~14 `find` calls to
# cover a full week) for the smallest N where "younger than N minutes" has
# a match, rather than a single stat/date read per file.
newest_backup_age_min() {
    lo=0
    hi=10080 # 1 week cap - if the newest file is older than this, treat its age as this cap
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
