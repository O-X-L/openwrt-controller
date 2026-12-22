#!/bin/sh
# Documentation: docs_dev/client/setup.md ("Firmware upgrades")

VERSION_FILE="${VERSION_FILE:-/usr/lib/controller-agent/version}"
NETWORK_WAIT_TRIES="${NETWORK_WAIT_TRIES:-60}"
NETWORK_WAIT_SEC="${NETWORK_WAIT_SEC:-5}"
REINSTALL_TRIES="${REINSTALL_TRIES:-5}"
REINSTALL_RETRY_SEC="${REINSTALL_RETRY_SEC:-10}"
REPO_CA_CERT="${REPO_CA_CERT:-/etc/controller-agent/certs/repo.ca.crt}"
CA_BUNDLE="${CA_BUNDLE:-/etc/ssl/certs/ca-certificates.crt}"

compat=""
if [ -r "$VERSION_FILE" ]; then
    version=$(head -n1 "$VERSION_FILE" 2>/dev/null)
    compat="${version%.*}"
fi
pkg="controller-agent"
[ -n "$compat" ] && pkg="controller-agent~$compat"

apk info -e controller-agent 2>/dev/null | grep -q . && exit 0

i=0
while [ "$i" -lt "$NETWORK_WAIT_TRIES" ]; do
    ip route show 2>/dev/null | grep -q '^default' && break
    sleep "$NETWORK_WAIT_SEC"
    i=$((i + 1))
done

if [ -s "$REPO_CA_CERT" ] && [ -f "$CA_BUNDLE" ]; then
    sig=$(sed -n '2p' "$REPO_CA_CERT")
    if [ -z "$sig" ] || ! grep -qF -- "$sig" "$CA_BUNDLE"; then
        printf '\n' >> "$CA_BUNDLE"
        cat "$REPO_CA_CERT" >> "$CA_BUNDLE"
    fi
fi

attempt=1
while [ "$attempt" -le "$REINSTALL_TRIES" ]; do
    if apk update >/dev/null 2>&1 && apk add "$pkg" >/dev/null 2>&1; then
        logger -t controller-agent-reinstall "reinstalled $pkg after firmware upgrade"
        exit 0
    fi
    if [ "$pkg" != "controller-agent" ] && apk update >/dev/null 2>&1 && apk add controller-agent >/dev/null 2>&1; then
        logger -t controller-agent-reinstall "reinstalled controller-agent (unpinned fallback) after firmware upgrade"
        exit 0
    fi
    sleep "$REINSTALL_RETRY_SEC"
    attempt=$((attempt + 1))
done

logger -t controller-agent-reinstall "failed to reinstall controller-agent - run 'apk update && apk add controller-agent' manually"
exit 1
