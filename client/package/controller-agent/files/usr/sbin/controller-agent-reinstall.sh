#!/bin/sh
# Reinstalls the controller-agent package on the first boot after a firmware
# upgrade: sysupgrade keeps the device's identity/config (see
# /lib/upgrade/keep.d/controller-agent) but drops installed packages.
# Invoked by /etc/init.d/controller-agent-reinstall (START=98, i.e. after the
# network is up) - kept as a standalone script so the logic is unit-testable on
# a host without apk/ip (see scripts/dev/test_unit_client_reinstall.sh).
#
# No-op on a normal boot: it only acts when the package is missing.

# Env-overridable for tests (and to keep the loops short in a container).
VERSION_FILE="${VERSION_FILE:-/usr/lib/controller-agent/version}"
NETWORK_WAIT_TRIES="${NETWORK_WAIT_TRIES:-60}"
NETWORK_WAIT_SEC="${NETWORK_WAIT_SEC:-5}"
REINSTALL_TRIES="${REINSTALL_TRIES:-5}"
REINSTALL_RETRY_SEC="${REINSTALL_RETRY_SEC:-10}"

compat=""
if [ -r "$VERSION_FILE" ]; then
    version=$(head -n1 "$VERSION_FILE" 2>/dev/null)
    compat="${version%.*}"
fi
pkg="controller-agent"
[ -n "$compat" ] && pkg="controller-agent~$compat"

# Normal boot: the agent is installed, nothing to do.
apk info -e controller-agent 2>/dev/null | grep -q . && exit 0

i=0
while [ "$i" -lt "$NETWORK_WAIT_TRIES" ]; do
    ip route show 2>/dev/null | grep -q '^default' && break
    sleep "$NETWORK_WAIT_SEC"
    i=$((i + 1))
done

attempt=1
while [ "$attempt" -le "$REINSTALL_TRIES" ]; do
    if apk update >/dev/null 2>&1 && apk add "$pkg" >/dev/null 2>&1; then
        logger -t controller-agent-reinstall "reinstalled $pkg after firmware upgrade"
        exit 0
    fi
    # The pinned compat line should always resolve, but if it ever does not,
    # never strand the device without an agent: fall back to the unpinned
    # latest package (the same command the troubleshooting docs recommend).
    if [ "$pkg" != "controller-agent" ] && apk update >/dev/null 2>&1 && apk add controller-agent >/dev/null 2>&1; then
        logger -t controller-agent-reinstall "reinstalled controller-agent (unpinned fallback) after firmware upgrade"
        exit 0
    fi
    sleep "$REINSTALL_RETRY_SEC"
    attempt=$((attempt + 1))
done

logger -t controller-agent-reinstall "failed to reinstall controller-agent - run 'apk update && apk add controller-agent' manually"
exit 1
