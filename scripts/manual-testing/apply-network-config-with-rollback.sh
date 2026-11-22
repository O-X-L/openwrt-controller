#!/bin/sh
set -u

PING_ATTEMPTS=15      # 15 * 2s = 30s of checks
PING_INTERVAL=2
PING_COUNT=2
PING_TIMEOUT=2
SETTLE=5              # seconds to let interfaces settle before pinging

log() { echo "$*"; command -v logger >/dev/null 2>&1 && logger -t apply-network "$*"; }

if [ $# -ne 1 ]; then
    echo "Usage: $0 <gateway-ip> <path-to-new-network-config>" >&2
    exit 1
fi

GATEWAY="$1"
case "$GATEWAY" in
    ''|*[!0-9.]*) invalidGW=1 ;;
    *)            invalidGW=0 ;;
esac

if [ -z "$GATEWAY" ] || [ "$invalid" -eq 1 ]
then
  echo "Error: A valid Gateway-IP (IPv4) has to be supplied as sys-arg #1"
  exit 1
fi

NEW_CONFIG="$2"
[ -f "$NEW_CONFIG" ] || { echo "Error: '$NEW_CONFIG' not found." >&2; exit 1; }
grep -q '^config ' "$NEW_CONFIG" || { echo "Error: '$NEW_CONFIG' not UCI config." >&2; exit 1; }

BACKUP="/root/network.backup.$(date +%Y%m%d-%H%M%S)"
cp -a /etc/config/network "$BACKUP" || { echo "Error: backup failed." >&2; exit 1; }
log "Backup created: $BACKUP"

# Install $1 and restart networking. Returns 1 if netifd complained.
apply_config() {
    src="$1"
    cp "$src" /etc/config/network
    sync
    # Full stop/start avoids stale ubus state if netifd crashed on a prior load.
    /etc/init.d/network stop >/dev/null 2>&1
    sleep 1
    out=$(/etc/init.d/network start 2>&1)
    rc=$?
    if [ $rc -ne 0 ]; then
        log "network start exited $rc: $out"
        return 1
    fi
    case "$out" in
        *"Command failed"*|*"Not found"*)
            log "network start reported: $out"
            return 1
            ;;
    esac
    command -v wifi >/dev/null 2>&1 && wifi reload >/dev/null 2>&1
    return 0
}

check_gateway() {
    i=0
    while [ "$i" -lt "$PING_ATTEMPTS" ]; do
        if ping -c "$PING_COUNT" -W "$PING_TIMEOUT" "$GATEWAY" >/dev/null 2>&1; then
            return 0
        fi
        i=$((i + 1))
        [ "$i" -lt "$PING_ATTEMPTS" ] && sleep "$PING_INTERVAL"
    done
    return 1
}

log "Applying new config: $NEW_CONFIG"
if apply_config "$NEW_CONFIG"; then
    log "Waiting ${SETTLE}s before verification..."
    sleep "$SETTLE"
    log "Verifying gateway $GATEWAY (up to $((PING_ATTEMPTS * PING_INTERVAL))s)..."
    if check_gateway; then
        log "Success: gateway $GATEWAY reachable. New config kept."
        exit 0
    fi
    log "WARNING: gateway $GATEWAY unreachable."
else
    log "New config rejected by netifd; skipping ping check."
fi

log "Rolling back to $BACKUP"
apply_config "$BACKUP" || log "WARNING: rollback restart also reported errors."
log "Waiting ${SETTLE}s before rollback verification..."
sleep "$SETTLE"
log "Verifying connectivity after rollback..."
if check_gateway; then
    log "Rollback successful: gateway reachable again."
    exit 2
else
    log "ERROR: gateway STILL unreachable after rollback. Manual fix required (backup: $BACKUP)."
    exit 3
fi