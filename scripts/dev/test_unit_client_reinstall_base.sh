# Test cases for controller-agent-bootstrap.sh. Sourced by
# scripts/dev/test_unit_client_reinstall.sh, which defines REINSTALL, the
# fake-bin stubs (apk/ip/logger on PATH) and the shared FAKE_* knobs/log paths.

# Reset the stubs + logs before each case.
reset_state() {
	: > "$APK_LOG"
	: > "$IP_LOG"
	: > "$LOGGER_OUT"
	: > "$WIFI_LOG"
	: > "$UHTTPD_LOG"
	: > "$CA_INIT_LOG"
	FAKE_APK_INSTALLED=0
	FAKE_APK_UPDATE_RC=0
	FAKE_APK_ADD_RC=0
	FAKE_APK_AVAILABLE_VERSION=1.3.2-r1
	FAKE_APK_UPGRADE_RC=0
	FAKE_IP_NO_ROUTE=0
	FAKE_MEM_AVAILABLE_KB=0
	FAKE_CPU_LOAD=0.0
	FAKE_CPU_CORES=1
	REPO_CA_CERT="$TEST_DIR/repo.ca.crt"
	CA_BUNDLE="$TEST_DIR/ca-certificates.crt"
	rm -f "$REPO_CA_CERT" "$CA_BUNDLE" "$APK_STATE_FILE"
	printf 'MemAvailable:    %s kB\n' "$FAKE_MEM_AVAILABLE_KB" > "$MEMINFO_FILE"
	printf '%s 0.00 0.00 1/1 1\n' "$FAKE_CPU_LOAD" > "$LOADAVG_FILE"
	awk -v n="$FAKE_CPU_CORES" 'BEGIN { for (i = 0; i < n; i++) printf "processor\t: %d\n", i }' > "$CPUINFO_FILE"
}

# Run the script under test, capturing its exit code without tripping `set -e`.
run_reinstall() {
	rc=0
	"$REINSTALL" >/dev/null 2>&1 || rc=$?
}

# Run the script with an explicit mode argument (upgrade / free-ram / restore-ram).
run_mode() {
	rc=0
	"$REINSTALL" "$1" >/dev/null 2>&1 || rc=$?
}

test_case_1_noop_when_already_installed() {
	# Test 1: already installed -> no-op, no apk update/add
	echo "=> [TEST] 1"
	reset_state
	FAKE_APK_INSTALLED=1

	run_reinstall
	assert "1 | already installed: exits 0" test "$rc" -eq 0
	assert "1 | already installed: no apk update/add" test "$(grep -cE 'update|add' "$APK_LOG")" -eq 0
}

test_case_2_reinstalls_latest() {
	# Test 2: not installed -> reinstalls controller-agent (unpinned, latest)
	echo "=> [TEST] 2"
	reset_state

	run_reinstall
	assert "2 | reinstalls with exit 0" test "$rc" -eq 0
	assert "2 | installs plain controller-agent" grep -qx 'add controller-agent' "$APK_LOG"
	assert "2 | never tries a compat pin" test "$(grep -c 'controller-agent~' "$APK_LOG")" -eq 0
}

test_case_3_retries_then_fails_and_logs() {
	# Test 3: every attempt fails -> exit 1 + failure marker logged
	echo "=> [TEST] 3"
	reset_state
	FAKE_APK_ADD_RC=1

	run_reinstall
	assert "3 | gives up with exit 1" test "$rc" -eq 1
	assert "3 | logs the failure" grep -q 'failed to reinstall' "$LOGGER_OUT"
	assert "3 | retried before giving up" test "$(grep -c '^update$' "$APK_LOG")" -ge "$REINSTALL_TRIES"
}

test_case_4_waits_for_default_route_before_installing() {
	# Test 4: no default route -> wait (bounded) before touching apk
	echo "=> [TEST] 4"
	reset_state
	FAKE_IP_NO_ROUTE=1

	run_reinstall
	assert "4 | still reinstalls after the wait" test "$rc" -eq 0
	assert "4 | probed the route until the loop was exhausted" test "$(grep -c 'route show' "$IP_LOG")" -ge "$NETWORK_WAIT_TRIES"
}

test_case_5_reinjects_repo_ca_before_apk_update() {
	# Test 5: a self-hosted repo's CA (persisted at onboarding, kept across
	# sysupgrade) is re-injected into the fresh CA bundle before apk update
	# (the bundle itself is NOT kept across sysupgrade).
	echo "=> [TEST] 5"
	reset_state
	FAKE_APK_INSTALLED=0
	printf 'existing\n' > "$CA_BUNDLE"
	cat > "$REPO_CA_CERT" <<'EOF'
-----BEGIN CERTIFICATE-----
REPOCALINE1234567890
-----END CERTIFICATE-----
EOF

	run_reinstall
	assert "5 | reinstall exits 0" test "$rc" -eq 0
	assert "5 | repo CA injected into the bundle" grep -qF 'REPOCALINE1234567890' "$CA_BUNDLE"
}

test_case_6_repo_ca_injection_is_idempotent() {
	# Test 6: the injection is idempotent - a bundle already containing the repo
	# CA is not appended to again (retries across boots).
	echo "=> [TEST] 6"
	reset_state
	FAKE_APK_INSTALLED=0
	cat > "$CA_BUNDLE" <<'EOF'
-----BEGIN CERTIFICATE-----
REPOCALINE1234567890
-----END CERTIFICATE-----
EOF
	cat > "$REPO_CA_CERT" <<'EOF'
-----BEGIN CERTIFICATE-----
REPOCALINE1234567890
-----END CERTIFICATE-----
EOF

	run_reinstall
	assert "6 | reinstall exits 0" test "$rc" -eq 0
	assert "6 | repo CA present exactly once" test "$(grep -cF 'REPOCALINE1234567890' "$CA_BUNDLE")" -eq 1
}

test_case_7_no_repo_ca_is_a_noop() {
	# Test 7: no persisted repo CA (default/public repo) -> the bundle is left untouched
	echo "=> [TEST] 7"
	reset_state
	FAKE_APK_INSTALLED=0
	printf 'existing\n' > "$CA_BUNDLE"

	run_reinstall
	assert "7 | reinstall exits 0" test "$rc" -eq 0
	assert "7 | bundle unchanged" test "$(cat "$CA_BUNDLE")" = "existing"
}

test_case_8_upgrade_noop_when_current() {
	# -------------------------------------------------------------
	# Test 8: upgrade mode with the installed version already current ->
	# no apk upgrade, no RAM stop, no agent restart
	# -------------------------------------------------------------
	echo "=> [TEST] 8"
	reset_state
	FAKE_APK_AVAILABLE_VERSION=1.3.2-r1
	printf 'controller-agent-1.3.2-r1\n' > "$APK_STATE_FILE"

	run_mode upgrade
	assert "8 | no-op upgrade exits 0" test "$rc" -eq 0
	assert "8 | never runs apk upgrade" test "$(grep -c '^upgrade controller-agent$' "$APK_LOG")" -eq 0
	assert "8 | never stops RAM services" test "$(wc -l < "$WIFI_LOG")" -eq 0
	assert "8 | never restarts the agent" test "$(wc -l < "$CA_INIT_LOG")" -eq 0
}

test_case_9_upgrade_stops_and_starts_agent_when_available() {
	# -------------------------------------------------------------
	# Test 9: a newer version is available -> apk upgrade runs, RAM is
	# freed then restored, and the agent is stopped before the upgrade and
	# started again after (version changed)
	# -------------------------------------------------------------
	echo "=> [TEST] 9"
	reset_state
	FAKE_APK_AVAILABLE_VERSION=1.3.6-r1
	printf 'controller-agent-1.3.5-r1\n' > "$APK_STATE_FILE"

	run_mode upgrade
	assert "9 | upgrade exits 0" test "$rc" -eq 0
	assert "9 | runs apk upgrade" test "$(grep -c '^upgrade controller-agent$' "$APK_LOG")" -eq 1
	assert "9 | stops wifi + uhttpd first" test "$(grep -c '^down$' "$WIFI_LOG")" -eq 1 -a "$(grep -c '^stop$' "$UHTTPD_LOG")" -eq 1
	assert "9 | restores wifi + uhttpd" test "$(grep -c '^up$' "$WIFI_LOG")" -eq 1 -a "$(grep -c '^start$' "$UHTTPD_LOG")" -eq 1
	assert "9 | stops the agent before the upgrade" test "$(grep -c '^stop$' "$CA_INIT_LOG")" -eq 1
	assert "9 | starts the agent after the upgrade" test "$(grep -c '^start$' "$CA_INIT_LOG")" -eq 1
	assert "9 | records the new installed version" test "$(cat "$APK_STATE_FILE")" = "controller-agent-1.3.6-r1"
}

test_case_10_upgrade_failure_restores_ram_and_recovers_agent() {
	# -------------------------------------------------------------
	# Test 10: apk upgrade fails -> RAM is still restored, the agent is
	# stopped then started again (recovery), and a failure marker is logged
	# -------------------------------------------------------------
	echo "=> [TEST] 10"
	reset_state
	FAKE_APK_AVAILABLE_VERSION=1.3.6-r1
	FAKE_APK_UPGRADE_RC=1
	printf 'controller-agent-1.3.5-r1\n' > "$APK_STATE_FILE"

	run_mode upgrade
	assert "10 | failed upgrade exits 1" test "$rc" -eq 1
	assert "10 | still restores wifi + uhttpd" test "$(grep -c '^up$' "$WIFI_LOG")" -eq 1 -a "$(grep -c '^start$' "$UHTTPD_LOG")" -eq 1
	assert "10 | stopped the agent before the upgrade" test "$(grep -c '^stop$' "$CA_INIT_LOG")" -eq 1
	assert "10 | recovers the agent after the failure" test "$(grep -c '^start$' "$CA_INIT_LOG")" -eq 1
	assert "10 | logs the failure" grep -q 'failed to upgrade' "$LOGGER_OUT"
}

test_case_11_free_ram_mode() {
	# -------------------------------------------------------------
	# Test 11: free-ram mode stops the RAM-heavy services
	# -------------------------------------------------------------
	echo "=> [TEST] 11"
	reset_state

	run_mode free-ram
	assert "11 | free-ram exits 0" test "$rc" -eq 0
	assert "11 | stops wifi" test "$(grep -c '^down$' "$WIFI_LOG")" -eq 1
	assert "11 | stops uhttpd" test "$(grep -c '^stop$' "$UHTTPD_LOG")" -eq 1
}

test_case_12_restore_ram_mode() {
	# -------------------------------------------------------------
	# Test 12: restore-ram mode brings the RAM-heavy services back
	# -------------------------------------------------------------
	echo "=> [TEST] 12"
	reset_state

	run_mode restore-ram
	assert "12 | restore-ram exits 0" test "$rc" -eq 0
	assert "12 | brings wifi up" test "$(grep -c '^up$' "$WIFI_LOG")" -eq 1
	assert "12 | starts uhttpd" test "$(grep -c '^start$' "$UHTTPD_LOG")" -eq 1
}

test_case_13_upgrade_skips_free_ram_when_enough_resources() {
	# -------------------------------------------------------------
	# Test 13: enough RAM + idle CPU -> the agent upgrade does not stop
	# wifi/uhttpd (free_ram_if_required is a no-op), but still upgrades and
	# stops/restarts the agent
	# -------------------------------------------------------------
	echo "=> [TEST] 13"
	reset_state
	FAKE_APK_AVAILABLE_VERSION=1.3.6-r1
	FAKE_MEM_AVAILABLE_KB=100000
	printf 'controller-agent-1.3.5-r1\n' > "$APK_STATE_FILE"
	printf 'MemAvailable:    %s kB\n' "$FAKE_MEM_AVAILABLE_KB" > "$MEMINFO_FILE"

	run_mode upgrade
	assert "13 | upgrade exits 0" test "$rc" -eq 0
	assert "13 | runs apk upgrade" test "$(grep -c '^upgrade controller-agent$' "$APK_LOG")" -eq 1
	assert "13 | never stops wifi" test "$(grep -c '^down$' "$WIFI_LOG")" -eq 0
	assert "13 | never stops uhttpd" test "$(grep -c '^stop$' "$UHTTPD_LOG")" -eq 0
	assert "13 | still stops + starts the agent" test "$(grep -c '^stop$' "$CA_INIT_LOG")" -eq 1 -a "$(grep -c '^start$' "$CA_INIT_LOG")" -eq 1
}

test_case_14_upgrade_frees_ram_when_busy_cpu() {
	# -------------------------------------------------------------
	# Test 14: enough RAM but a busy CPU (1 core, load 0.8 >= 0.7) -> the agent
	# upgrade still stops wifi/uhttpd (wifi is RAM+CPU heavy on a 1-core device)
	# -------------------------------------------------------------
	echo "=> [TEST] 14"
	reset_state
	FAKE_APK_AVAILABLE_VERSION=1.3.6-r1
	FAKE_MEM_AVAILABLE_KB=100000
	FAKE_CPU_LOAD=0.8
	printf 'controller-agent-1.3.5-r1\n' > "$APK_STATE_FILE"
	printf 'MemAvailable:    %s kB\n' "$FAKE_MEM_AVAILABLE_KB" > "$MEMINFO_FILE"
	printf '%s 0.00 0.00 1/1 1\n' "$FAKE_CPU_LOAD" > "$LOADAVG_FILE"

	run_mode upgrade
	assert "14 | upgrade exits 0" test "$rc" -eq 0
	assert "14 | stops wifi" test "$(grep -c '^down$' "$WIFI_LOG")" -eq 1
	assert "14 | stops uhttpd" test "$(grep -c '^stop$' "$UHTTPD_LOG")" -eq 1
}

test_case_15_upgrade_skips_free_ram_when_load_scales_with_cores() {
	# -------------------------------------------------------------
	# Test 15: the load threshold scales with the core count - load 1.0 is
	# "100%" on one core, but only ~25% on four cores, so the agent upgrade
	# does not stop wifi/uhttpd there
	# -------------------------------------------------------------
	echo "=> [TEST] 15"
	reset_state
	FAKE_APK_AVAILABLE_VERSION=1.3.6-r1
	FAKE_MEM_AVAILABLE_KB=100000
	FAKE_CPU_LOAD=1.0
	FAKE_CPU_CORES=4
	printf 'controller-agent-1.3.5-r1\n' > "$APK_STATE_FILE"
	printf 'MemAvailable:    %s kB\n' "$FAKE_MEM_AVAILABLE_KB" > "$MEMINFO_FILE"
	printf '%s 0.00 0.00 1/1 1\n' "$FAKE_CPU_LOAD" > "$LOADAVG_FILE"
	awk -v n="$FAKE_CPU_CORES" 'BEGIN { for (i = 0; i < n; i++) printf "processor\t: %d\n", i }' > "$CPUINFO_FILE"

	run_mode upgrade
	assert "15 | upgrade exits 0" test "$rc" -eq 0
	assert "15 | never stops wifi" test "$(grep -c '^down$' "$WIFI_LOG")" -eq 0
	assert "15 | never stops uhttpd" test "$(grep -c '^stop$' "$UHTTPD_LOG")" -eq 0
}
