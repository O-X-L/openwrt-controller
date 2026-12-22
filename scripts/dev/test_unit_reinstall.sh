# Test cases for controller-agent-reinstall.sh. Sourced by
# scripts/dev/test_unit_client_reinstall.sh, which defines REINSTALL, the
# fake-bin stubs (apk/ip/logger on PATH) and the shared FAKE_* knobs/log paths.

# Reset the stubs + logs + version file before each case.
reset_state() {
	: > "$APK_LOG"
	: > "$IP_LOG"
	: > "$LOGGER_OUT"
	FAKE_APK_INSTALLED=0
	FAKE_APK_UPDATE_RC=0
	FAKE_APK_PIN_RC=0
	FAKE_APK_UNPIN_RC=0
	FAKE_IP_NO_ROUTE=0
	VERSION_FILE="$TEST_DIR/version"
	rm -f "$VERSION_FILE"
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

test_case_2_reinstall_with_pinned_compat() {
	# -------------------------------------------------------------
	# Test 2: not installed + version file -> reinstalls the pinned compat line
	# -------------------------------------------------------------
	echo "=> [TEST] 2"
	reset_state
	printf '1.3.2\n' > "$VERSION_FILE"

	run_reinstall
	assert "2 | reinstalls with exit 0" test "$rc" -eq 0
	assert "2 | installs controller-agent~1.3" grep -q 'add controller-agent~1.3' "$APK_LOG"
}

test_case_3_unpinned_fallback_when_pin_fails() {
	# -------------------------------------------------------------
	# Test 3: pinned line does not resolve -> unpinned fallback
	# -------------------------------------------------------------
	echo "=> [TEST] 3"
	reset_state
	printf '1.3.2\n' > "$VERSION_FILE"
	FAKE_APK_PIN_RC=1

	run_reinstall
	assert "3 | fallback exits 0" test "$rc" -eq 0
	assert "3 | tried the pinned line first" grep -q 'add controller-agent~1.3' "$APK_LOG"
	assert "3 | then the unpinned package" grep -q 'add controller-agent' "$APK_LOG"
}

test_case_4_missing_version_file_uses_unpinned_only() {
	# -------------------------------------------------------------
	# Test 4: no version file -> plain controller-agent (never a ~pin)
	# -------------------------------------------------------------
	echo "=> [TEST] 4"
	reset_state
	# VERSION_FILE already points at a non-existent file.

	run_reinstall
	assert "4 | unpinned install exits 0" test "$rc" -eq 0
	assert "4 | installs plain controller-agent" grep -qx 'add controller-agent' "$APK_LOG"
	assert "4 | never tries a compat pin" test "$(grep -c 'controller-agent~' "$APK_LOG")" -eq 0
}

test_case_5_retries_then_fails_and_logs() {
	# -------------------------------------------------------------
	# Test 5: every attempt fails -> exit 1 + failure marker logged
	# -------------------------------------------------------------
	echo "=> [TEST] 5"
	reset_state
	printf '1.3.2\n' > "$VERSION_FILE"
	FAKE_APK_PIN_RC=1
	FAKE_APK_UNPIN_RC=1

	run_reinstall
	assert "5 | gives up with exit 1" test "$rc" -eq 1
	assert "5 | logs the failure" grep -q 'failed to reinstall' "$LOGGER_OUT"
	assert "5 | retried before giving up" test "$(grep -c '^update$' "$APK_LOG")" -ge "$REINSTALL_TRIES"
}

test_case_6_waits_for_default_route_before_installing() {
	# -------------------------------------------------------------
	# Test 6: no default route -> wait (bounded) before touching apk
	# -------------------------------------------------------------
	echo "=> [TEST] 6"
	reset_state
	printf '1.3.2\n' > "$VERSION_FILE"
	FAKE_IP_NO_ROUTE=1

	run_reinstall
	assert "6 | still reinstalls after the wait" test "$rc" -eq 0
	assert "6 | probed the route until the loop was exhausted" test "$(grep -c 'route show' "$IP_LOG")" -ge "$NETWORK_WAIT_TRIES"
}

test_case_7_reinjects_repo_ca_before_apk_update() {
	# -------------------------------------------------------------
	# Test 7: a self-hosted repo's CA (persisted at onboarding, kept across
	# sysupgrade) is re-injected into the fresh system CA bundle before
	# apk update - the bundle itself is NOT kept across sysupgrade
	# -------------------------------------------------------------
	echo "=> [TEST] 7"
	reset_state
	FAKE_APK_INSTALLED=0
	printf 'existing\n' > "$CA_BUNDLE"
	cat > "$REPO_CA_CERT" <<'EOF'
-----BEGIN CERTIFICATE-----
REPOCALINE1234567890
-----END CERTIFICATE-----
EOF

	run_reinstall
	assert "7 | reinstall exits 0" test "$rc" -eq 0
	assert "7 | repo CA injected into the bundle" grep -qF 'REPOCALINE1234567890' "$CA_BUNDLE"
}

test_case_8_repo_ca_injection_is_idempotent() {
	# -------------------------------------------------------------
	# Test 8: the injection is idempotent - a bundle that already contains
	# the repo CA is not appended to again (retries across boots)
	# -------------------------------------------------------------
	echo "=> [TEST] 8"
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
	assert "8 | reinstall exits 0" test "$rc" -eq 0
	assert "8 | repo CA present exactly once" test "$(grep -cF 'REPOCALINE1234567890' "$CA_BUNDLE")" -eq 1
}

test_case_9_no_repo_ca_is_a_noop() {
	# -------------------------------------------------------------
	# Test 9: no persisted repo CA (default/public repo) -> the bundle is
	# left untouched
	# -------------------------------------------------------------
	echo "=> [TEST] 9"
	reset_state
	FAKE_APK_INSTALLED=0
	printf 'existing\n' > "$CA_BUNDLE"

	run_reinstall
	assert "9 | reinstall exits 0" test "$rc" -eq 0
	assert "9 | bundle unchanged" test "$(cat "$CA_BUNDLE")" = "existing"
}
