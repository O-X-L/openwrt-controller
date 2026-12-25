#!/usr/bin/env bash
# Builds the client apk-package fresh (scripts/build_device_package.sh) and
# installs it inside a throwaway, real OpenWrt userland container (built via
# client/test/build_openwrt_rootfs_image.sh - shared with
# test_integration_device_setup.sh / test_integration_device_config_templates.sh),
# then validates controller-agent-cleanup.sh end-to-end against the *real*
# installed artifact under the real busybox environment - not just the
# host's bash + GNU coreutils the unit tests
# (scripts/dev/test_unit_client_cleanup.sh) run under.
#
# This matters specifically for the config-backup retention logic: it
# relies on `stat -c '%Y'` to compare file mtimes, and busybox's stat/find
# implementations don't uniformly support every GNU flag depending on build
# config - exactly the class of gap this project's other integration tests
# have caught before (see CHANGELOG.md v0.0.27's UID/VLAN bug, only found
# once real `uci` validated rendered output). A host-only unit test can't
# catch a busybox portability gap like that; this test is what would.
#
# Two things are checked:
#
#   1. Packaging: `apk add` actually installs controller-agent-cleanup.sh
#      executable and registers the hourly cron line in /etc/crontabs/root
#      via the package's postinst; `apk del` removes that line again via
#      prerm - without touching any other pre-existing line already in that
#      shared file.
#   2. Cleanup logic, run for real via the installed script against its real
#      default thresholds (1 day / 30 backups / 30min - no env overrides):
#        - task-files older than 1 day are removed; recent ones are kept.
#        - config-backups at/below the count threshold are left alone
#          entirely, regardless of age.
#        - once over the count threshold, only backups older than 30
#          minutes before the newest backup's own mtime are purged - a
#          fresh batch survives even while over the count threshold.
#      Ages are fabricated with `touch -t` (computed on the host via `date`,
#      applied in the container) rather than waited for in real time - the
#      "recent"/"fresh" side of every case still uses a real, un-fabricated
#      `touch` (i.e. actual current time), so this only ever needs to fake
#      a file being *older*, never fake the clock forward.
#
# Usage: scripts/dev/test_integration_device_cleanup.sh [openwrt-rootfs-url]
#   openwrt-rootfs-url is forwarded as-is to
#   client/test/build_openwrt_rootfs_image.sh, whose own default applies
#   when omitted - see that script for the actual URL/version-pinning
#   rationale (kept in one place, not duplicated per caller).

set -euo pipefail

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh
REPO_ROOT="$(pwd)"

ROOTFS_URL="${1:-}" # see client/test/build_openwrt_rootfs_image.sh for the default
PKG_DIR="${REPO_ROOT}/build/pkg"
SIGNING_PUB="${REPO_ROOT}/dev/certs/apk-repo-signing.pub"

if [ ! -f "${SIGNING_PUB}" ]; then
  echo "ERROR: apk repo-signing keypair not found - run scripts/dev/init_dev.sh (or scripts/dev/generate_apk_signing_key.sh) first"
  exit 1
fi

echo "### Building the package fresh ###"
"${REPO_ROOT}/scripts/build_device_package.sh"

AGENT_APK=$(basename "$(find "${PKG_DIR}" -maxdepth 1 -name 'controller-agent-[0-9]*.apk' | head -1)")
BOOTSTRAP_APK=$(basename "$(find "${PKG_DIR}" -maxdepth 1 -name 'controller-agent-bootstrap*.apk' | head -1)")
if [ -z "${AGENT_APK}" ]; then
  echo "ERROR: no controller-agent*.apk found in ${PKG_DIR} after build"
  exit 1
fi
if [ -z "${BOOTSTRAP_APK}" ]; then
  echo "ERROR: no controller-agent-bootstrap*.apk found in ${PKG_DIR} after build"
  exit 1
fi

echo
echo "### Building a real, current OpenWrt userland image ###"
ROOTFS_IMAGE=$("${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh" "${ROOTFS_URL}")

# Fabricated past mtimes (touch -t's [[CC]YY]MMDDhhmm[.ss] form), computed
# once here on the host via GNU date - well clear of each real default
# threshold's boundary, so no rounding/edge-case ambiguity. The container
# shares the host's kernel clock (no clock namespacing for containers), so
# the underlying instant in time is never in question - only its
# *formatting* needs care, see ts_ago's own -u below.
NOW_EPOCH=$(date +%s)
# -u forces UTC output, deliberately: touch -t takes a plain wall-clock
# string with no timezone of its own, so the container (no TZ set -> UTC)
# interprets it as UTC - formatting in the host's *local* zone here would
# silently shift every fabricated timestamp by the host/container zone
# offset (confirmed for real: a UTC+2 host produced timestamps 2 hours in
# the *future* relative to the container's actual UTC clock, so files
# meant to look "40 minutes old" looked not-yet-created instead and were
# never matched by find -mmin +N).
ts_ago() { date -u -d "@$(( NOW_EPOCH - $1 ))" +%Y%m%d%H%M.%S; }
TS_2DAYS_AGO=$(ts_ago $((2 * 86400))) # > the 1-day task-file threshold
TS_40MIN_AGO=$(ts_ago $((40 * 60)))   # > the 30min backup-vs-newest threshold

# The at/below-threshold check needs each file's age *spread out* (1h, 2h,
# ..., 30h ago), not a single shared timestamp: if every file shared one
# identical mtime, none would be "older than the newest" regardless of
# whether the count-gate exists at all, so a broken/missing count-gate
# wouldn't be caught. Spread ages mean the age-check alone (30min window)
# would wrongly purge most of these were the count-gate ever removed - that
# gap is exactly what this check needs to catch.
AT_THRESHOLD_TS_LIST=""
for i in $(seq 1 30); do
  AT_THRESHOLD_TS_LIST="${AT_THRESHOLD_TS_LIST} $(ts_ago $((i * 3600)))"
done

echo
# Deliberately NOT $CONTAINER_ENGINE_ARGS (Podman's --userns=keep-id) here:
# every mount below is read-only and nothing is ever written back to a host
# path, so there's no host-ownership concern to preserve - and --userns=
# keep-id doesn't just remap *writes*, it makes the container's own process
# run as the host's UID instead of root (confirmed: `id` inside becomes
# uid=1000 rather than uid=0), which breaks the very thing this test needs -
# a real root-privileged OpenWrt device session (apk install, writing
# /etc/crontabs/root, mkdir /var/lock, ...).
echo "### Install, cron registration, cleanup logic, uninstall - all in one real device session ###"
"$CONTAINER_ENGINE" run --rm \
  -v "${PKG_DIR}:/tmp/pkg:ro" \
  -v "${SIGNING_PUB}:/etc/apk/keys/apk-repo-signing.pub:ro" \
  -e TS_2DAYS_AGO="${TS_2DAYS_AGO}" \
  -e TS_40MIN_AGO="${TS_40MIN_AGO}" \
  -e AT_THRESHOLD_TS_LIST="${AT_THRESHOLD_TS_LIST}" \
  "${ROOTFS_IMAGE}" \
  sh -c '
    set -e
    mkdir -p /var/lock

    echo "--- apk add (no --allow-untrusted) ---"
    apk add /tmp/pkg/'"${AGENT_APK}"' /tmp/pkg/'"${BOOTSTRAP_APK}"'
    apk info -e controller-agent >/dev/null || { echo "FAIL: controller-agent not installed"; exit 1; }
    [ -x /usr/sbin/controller-agent-cleanup.sh ] || { echo "FAIL: controller-agent-cleanup.sh missing/not executable"; exit 1; }

    echo "--- postinst cron registration ---"
    grep -qF "controller-agent-cleanup.sh" /etc/crontabs/root \
      || { echo "FAIL: cron line not present in /etc/crontabs/root after install"; exit 1; }
    LINE_COUNT=$(grep -cF "controller-agent-cleanup.sh" /etc/crontabs/root)
    [ "$LINE_COUNT" -eq 1 ] || { echo "FAIL: expected exactly one cron line, found $LINE_COUNT"; exit 1; }
    grep -qE "^0 \* \* \* \* /usr/sbin/controller-agent-cleanup\.sh$" /etc/crontabs/root \
      || { echo "FAIL: cron line is not the expected hourly schedule"; exit 1; }
    echo "some-other-package own line" >> /etc/crontabs/root

    echo "--- cleanup logic: task-files (real installed script, real busybox find/stat) ---"
    TASK_DIR=/tmp/test-tasks
    BACKUP_DIR=/tmp/test-backups
    mkdir -p "$TASK_DIR" "$BACKUP_DIR"

    touch -t "$TS_2DAYS_AGO" "$TASK_DIR/config_old"
    touch "$TASK_DIR/generic_recent"
    for i in 1 2 3 4 5; do touch -t "$TS_40MIN_AGO" "$BACKUP_DIR/%etc%config%stale$i"; done
    for i in $(seq 1 30); do touch "$BACKUP_DIR/%etc%config%fresh$i"; done

    echo "--- sanity check: did the fabricated timestamps actually take effect on this image? ---"
    echo "container date: $(date)"
    echo "TS_2DAYS_AGO=$TS_2DAYS_AGO TS_40MIN_AGO=$TS_40MIN_AGO"
    ls -la "$TASK_DIR" "$BACKUP_DIR"
    FIXTURE_OLD_TASK_OK=$(find "$TASK_DIR" -maxdepth 1 -type f -name config_old -mmin +1440 | wc -l)
    FIXTURE_STALE_BACKUPS_OK=$(find "$BACKUP_DIR" -maxdepth 1 -type f -name "%etc%config%stale*" -mmin +30 | wc -l)
    echo "independently re-checked via a fresh find -mmin call: old task-file matches >1day ($FIXTURE_OLD_TASK_OK, want 1), stale backups match >30min ($FIXTURE_STALE_BACKUPS_OK, want 5)"
    if [ "$FIXTURE_OLD_TASK_OK" -ne 1 ] || [ "$FIXTURE_STALE_BACKUPS_OK" -ne 5 ]; then
      echo "FAIL: the fabricated ages never took effect as far as find is concerned - this points at the TEST FIXTURE (touch -t on this image, or the TS_* values computed on the host) rather than controller-agent-cleanup.sh own logic, which never even gets a fair chance to run correctly against these inputs."
      exit 1
    fi

    TASK_DIR="$TASK_DIR" BACKUP_DIR="$BACKUP_DIR" /usr/sbin/controller-agent-cleanup.sh

    [ ! -f "$TASK_DIR/config_old" ] || { echo "FAIL: orphaned task-file not removed"; exit 1; }
    [ -f "$TASK_DIR/generic_recent" ] || { echo "FAIL: recent task-file was wrongly removed"; exit 1; }

    STALE_LEFT=$(find "$BACKUP_DIR" -maxdepth 1 -type f -name "%etc%config%stale*" | wc -l)
    FRESH_LEFT=$(find "$BACKUP_DIR" -maxdepth 1 -type f -name "%etc%config%fresh*" | wc -l)
    [ "$STALE_LEFT" -eq 0 ] || { echo "FAIL: stale config-backups not purged ($STALE_LEFT left)"; exit 1; }
    [ "$FRESH_LEFT" -eq 30 ] || { echo "FAIL: fresh config-backup batch was wrongly touched ($FRESH_LEFT left, want 30)"; exit 1; }

    echo "--- cleanup logic: at/below the count threshold, backups are left alone regardless of age ---"
    AT_THRESHOLD_DIR=/tmp/test-backups-at-threshold
    mkdir -p "$AT_THRESHOLD_DIR"
    i=0
    for TS in $AT_THRESHOLD_TS_LIST; do
      i=$((i + 1))
      touch -t "$TS" "$AT_THRESHOLD_DIR/%etc%config%file$i"
    done

    TASK_DIR=/tmp/test-tasks-empty BACKUP_DIR="$AT_THRESHOLD_DIR" /usr/sbin/controller-agent-cleanup.sh

    COUNT=$(find "$AT_THRESHOLD_DIR" -maxdepth 1 -type f | wc -l)
    [ "$COUNT" -eq 30 ] || { echo "FAIL: at-threshold (30) backups were purged despite not exceeding the count threshold (found $COUNT)"; exit 1; }

    echo "--- prerm removes the cron line on uninstall, leaves other lines untouched ---"
    apk del controller-agent
    grep -qF "controller-agent-cleanup.sh" /etc/crontabs/root \
      && { echo "FAIL: cron line still present in /etc/crontabs/root after uninstall"; exit 1; }
    grep -qF "some-other-package own line" /etc/crontabs/root \
      || { echo "FAIL: prerm removed an unrelated cron line it should not have touched"; exit 1; }

    echo "all checks: OK"
  '

echo
echo "### test_integration_device_cleanup.sh PASSED ###"
