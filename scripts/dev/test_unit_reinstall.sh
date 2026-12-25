# Test cases for controller-agent-bootstrap.sh. Sourced by
# scripts/dev/test_unit_client_reinstall.sh, which defines REINSTALL, the
# fake-bin stubs (apk/ip/logger on PATH) and the shared FAKE_* knobs/log paths.

# Reset the stubs + logs before each case.
reset_state() {
	: > "$APK_LOG"
	: > "$IP_LOG"
	: > "$LOGGER_OUT"
	FAKE_APK_INSTALLED=0
	FAKE_APK_UPDATE_RC=0
	FAKE_APK_ADD_RC=0
	FAKE_IP_NO_ROUTE=0
	REPO_CA_CERT="$TEST_DIR/repo.ca.crt"
	CA_BUNDLE="$TEST_DIR/ca-certificates.crt"
	rm -f "$REPO_CA_CERT" "$CA_BUNDLE"
}

# Run the script under test, capturing its exit code without tripping `set -e`.
run_reinstall() {
	rc=0
	"$REINSTALL" >/dev/null 2>&1 || rc=$?
}

test_case_1_noop_when_already_installed() {
	# -------------------------------------------------------------
	# Test 1: already installed -> no-op, no apk update/add
	# -------------------------------------------------------------
	echo "=> [TEST] 1"
	reset_state
	FAKE_APK_INSTALLED=1

	run_reinstall
	assert "1 | already installed: exits 0" test "$rc" -eq 0
	assert "1 | already installed: no apk update/add" test "$(grep -cE 'update|add' "$APK_LOG")" -eq 0
}

test_case_2_reinstalls_latest() {
	# -------------------------------------------------------------
	# Test 2: not installed -> reinstalls controller-agent (unpinned, latest)
	# -------------------------------------------------------------
	echo "=> [TEST] 2"
	reset_state

	run_reinstall
	assert "2 | reinstalls with exit 0" test "$rc" -eq 0
	assert "2 | installs plain controller-agent" grep -qx 'add controller-agent' "$APK_LOG"
	assert "2 | never tries a compat pin" test "$(grep -c 'controller-agent~' "$APK_LOG")" -eq 0
}

test_case_3_retries_then_fails_and_logs() {
	# -------------------------------------------------------------
	# Test 3: every attempt fails -> exit 1 + failure marker logged
	# -------------------------------------------------------------
	echo "=> [TEST] 3"
	reset_state
	FAKE_APK_ADD_RC=1

	run_reinstall
	assert "3 | gives up with exit 1" test "$rc" -eq 1
	assert "3 | logs the failure" grep -q 'failed to reinstall' "$LOGGER_OUT"
	assert "3 | retried before giving up" test "$(grep -c '^update$' "$APK_LOG")" -ge "$REINSTALL_TRIES"
}

test_case_4_waits_for_default_route_before_installing() {
	# -------------------------------------------------------------
	# Test 4: no default route -> wait (bounded) before touching apk
	# -------------------------------------------------------------
	echo "=> [TEST] 4"
	reset_state
	FAKE_IP_NO_ROUTE=1

	run_reinstall
	assert "4 | still reinstalls after the wait" test "$rc" -eq 0
	assert "4 | probed the route until the loop was exhausted" test "$(grep -c 'route show' "$IP_LOG")" -ge "$NETWORK_WAIT_TRIES"
}

test_case_5_reinjects_repo_ca_before_apk_update() {
	# -------------------------------------------------------------
	# Test 5: a self-hosted repo's CA (persisted at onboarding, kept across
	# sysupgrade) is re-injected into the fresh system CA bundle before
	# apk update - the bundle itself is NOT kept across sysupgrade
	# -------------------------------------------------------------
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
	# -------------------------------------------------------------
	# Test 6: the injection is idempotent - a bundle that already contains
	# the repo CA is not appended to again (retries across boots)
	# -------------------------------------------------------------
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
	# -------------------------------------------------------------
	# Test 7: no persisted repo CA (default/public repo) -> the bundle is
	# left untouched
	# -------------------------------------------------------------
	echo "=> [TEST] 7"
	reset_state
	FAKE_APK_INSTALLED=0
	printf 'existing\n' > "$CA_BUNDLE"

	run_reinstall
	assert "7 | reinstall exits 0" test "$rc" -eq 0
	assert "7 | bundle unchanged" test "$(cat "$CA_BUNDLE")" = "existing"
}
