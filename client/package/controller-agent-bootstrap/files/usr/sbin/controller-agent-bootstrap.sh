#!/bin/sh
# Documentation: docs_dev/client/setup.md

NETWORK_WAIT_TRIES="${NETWORK_WAIT_TRIES:-60}"
NETWORK_WAIT_SEC="${NETWORK_WAIT_SEC:-5}"
REINSTALL_TRIES="${REINSTALL_TRIES:-5}"
REINSTALL_RETRY_SEC="${REINSTALL_RETRY_SEC:-10}"
REPO_CA_CERT="${REPO_CA_CERT:-/etc/controller-agent/certs/repo.ca.crt}"
CA_BUNDLE="${CA_BUNDLE:-/etc/ssl/certs/ca-certificates.crt}"
UHTTPD_INIT="${UHTTPD_INIT:-/etc/init.d/uhttpd}"
CONTROLLER_AGENT_INIT="${CONTROLLER_AGENT_INIT:-/etc/init.d/controller-agent}"
FREE_RAM_THRESHOLD_KB="${FREE_RAM_THRESHOLD_KB:-20480}"
CPU_LOAD_THRESHOLD="${CPU_LOAD_THRESHOLD:-0.7}"
MEMINFO_FILE="${MEMINFO_FILE:-/proc/meminfo}"
LOADAVG_FILE="${LOADAVG_FILE:-/proc/loadavg}"
CPUINFO_FILE="${CPUINFO_FILE:-/proc/cpuinfo}"

pkg="controller-agent"

mem_available_kb() {
	awk '$1 == "MemAvailable:" { print $2; exit }' "$MEMINFO_FILE" 2>/dev/null
}

cpu_load_1min() {
	awk '{ print $1; exit }' "$LOADAVG_FILE" 2>/dev/null
}

cpu_cores() {
	grep -c '^processor' "$CPUINFO_FILE" 2>/dev/null
}

free_ram_if_required() {
	avail="$(mem_available_kb)"
	load="$(cpu_load_1min)"
	cores="$(cpu_cores)"
	if [ -n "$avail" ] && [ -n "$load" ] && [ -n "$cores" ] && awk -v a="$avail" -v l="$load" -v r="$FREE_RAM_THRESHOLD_KB" -v c="$CPU_LOAD_THRESHOLD" -v n="$cores" 'BEGIN { exit !(a >= r && l < c * n) }'; then
		return 0
	fi
	free_ram
}

free_ram() {
	"$UHTTPD_INIT" stop 2>/dev/null
	wifi down 2>/dev/null
}

restore_ram() {
	wifi up 2>/dev/null
	"$UHTTPD_INIT" start 2>/dev/null
}

stop_agent() {
	"$CONTROLLER_AGENT_INIT" stop 2>/dev/null
}

start_agent() {
	"$CONTROLLER_AGENT_INIT" start 2>/dev/null
}

reinject_repo_ca() {
	if [ -s "$REPO_CA_CERT" ] && [ -f "$CA_BUNDLE" ]; then
		sig=$(sed -n '2p' "$REPO_CA_CERT")
		if [ -z "$sig" ] || ! grep -qF -- "$sig" "$CA_BUNDLE"; then
			printf '\n' >> "$CA_BUNDLE"
			cat "$REPO_CA_CERT" >> "$CA_BUNDLE"
		fi
	fi
}

wait_for_network() {
	i=0
	while [ "$i" -lt "$NETWORK_WAIT_TRIES" ]; do
		ip route show 2>/dev/null | grep -q '^default' && return 0
		sleep "$NETWORK_WAIT_SEC"
		i=$((i + 1))
	done
	return 1
}

reinstall() {
	apk info -e "$pkg" 2>/dev/null | grep -q . && return 0
	wait_for_network
	reinject_repo_ca
	attempt=1
	while [ "$attempt" -le "$REINSTALL_TRIES" ]; do
		if apk update >/dev/null 2>&1 && apk add "$pkg" >/dev/null 2>&1; then
			logger -t controller-agent-bootstrap "reinstalled $pkg after firmware upgrade"
			return 0
		fi
		sleep "$REINSTALL_RETRY_SEC"
		attempt=$((attempt + 1))
	done
	logger -t controller-agent-bootstrap "failed to reinstall controller-agent - run 'apk update && apk add controller-agent' manually"
	return 1
}

upgrade() {
	wait_for_network
	reinject_repo_ca
	apk update >/dev/null 2>&1 || return 1
	installed="$(apk list --installed controller-agent 2>/dev/null)"
	available="$(apk list controller-agent 2>/dev/null)"
	if [ "$installed" = "$available" ]; then
		return 0
	fi
	free_ram_if_required
	stop_agent
	apk upgrade controller-agent >/dev/null 2>&1
	rc=$?
	restore_ram
	after="$(apk list --installed controller-agent 2>/dev/null)"
	if [ "$rc" -eq 0 ] && [ "$installed" != "$after" ]; then
		logger -t controller-agent-bootstrap "upgraded controller-agent to $after"
		start_agent
		return 0
	fi
	logger -t controller-agent-bootstrap "failed to upgrade controller-agent"
	start_agent
	return 1
}

case "${1:-reinstall}" in
	free-ram)
		free_ram
		;;
	restore-ram)
		restore_ram
		;;
	upgrade)
		upgrade
		;;
	*)
		reinstall
		;;
esac
