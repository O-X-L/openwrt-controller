#!/usr/bin/env bash
# Runs the backend's Go unit tests (server/backend, no integration tags)
# inside a throwaway golang container - no local Go toolchain needed, only
# a container engine. Same image tag as server/backend/Dockerfile's own
# build stage, for consistency.
#
# GOCACHE/GOMODCACHE are redirected into a bind-mounted, gitignored
# directory under server/backend/ (not the container's default under
# HOME) so the build/module cache actually persists across runs instead of
# starting cold every time - a `--user`-run container's default HOME has
# no writable cache location of its own otherwise.
#
# Output is a pytest-like per-file summary (count of tests run/passed/
# failed/skipped for each _test.go file), not go test's own bare
# per-package pass/fail line - see print_go_test_summary's own doc comment
# below for how/why.

set -euo pipefail

if [ -t 1 ]; then
  _C_RED=$'\033[31m'; _C_GREEN=$'\033[32m'; _C_RESET=$'\033[0m'
else
  _C_RED=""; _C_GREEN=""; _C_RESET=""
fi

# print_go_test_summary <go-test--json-output-file>
#
# Pretty-prints a pytest-like per-file summary (count of tests passed/
# failed/skipped for each _test.go file) from a `go test -json` event
# stream. Go has no native notion of "tests grouped by file" (only by
# package/test-function), so this separately maps every `func Test.../
# Benchmark...` name to the file it's actually defined in (a plain source
# grep - go test's own JSON events carry a Test name and Package, never a
# file path) and aggregates the JSON stream's pass/fail/skip events against
# that map. A subtest (`TestFoo/case_name`) counts under the file its root
# TestFoo is defined in, individually - like a parametrized case in pytest.
#
# Returns 1 if any test failed, 0 otherwise - independent of the caller's
# own `go test` process exit code (which already reflects this, but the
# caller captured that separately before this function ever runs, so its
# own exit status here is just for a caller that only has the JSON file
# and not that original exit code).
print_go_test_summary() {
  local results_json="$1"

  # funcname -> file, one grep across every _test.go, e.g.
  # "internal/db/store_auth_test.go:15:func TestSeedInitialAdminToken" ->
  # TEST_FILE[TestSeedInitialAdminToken]=internal/db/store_auth_test.go
  local -A TEST_FILE
  while IFS=: read -r file _ decl; do
    local func="${decl#func }"
    TEST_FILE["$func"]="${file#./}"
  done < <(grep -rnoE '^func (Test|Benchmark)[A-Za-z0-9_]+' --include='*_test.go' .)

  local -A FILE_PASS FILE_FAIL FILE_SKIP TEST_OUTPUT
  local -a FAILED_TESTS=()
  local TOTAL_PASS=0 TOTAL_FAIL=0 TOTAL_SKIP=0

  # One test name per pass/fail/skip event (root or subtest) - the file
  # this counts against is always the ROOT test's file (a subtest has no
  # func of its own to look up).
  local action test root file
  while IFS=$'\t' read -r action test; do
    [ -z "$test" ] && continue
    root="${test%%/*}"
    file="${TEST_FILE[$root]:-<unknown>}"
    case "$action" in
      pass) FILE_PASS["$file"]=$(( ${FILE_PASS["$file"]:-0} + 1 )); TOTAL_PASS=$((TOTAL_PASS + 1)) ;;
      fail) FILE_FAIL["$file"]=$(( ${FILE_FAIL["$file"]:-0} + 1 )); TOTAL_FAIL=$((TOTAL_FAIL + 1)); FAILED_TESTS+=("$test") ;;
      skip) FILE_SKIP["$file"]=$(( ${FILE_SKIP["$file"]:-0} + 1 )); TOTAL_SKIP=$((TOTAL_SKIP + 1)) ;;
    esac
  done < <(jq -r 'select(.Test != null and (.Action == "pass" or .Action == "fail" or .Action == "skip")) | [.Action, .Test] | @tsv' "${results_json}")

  # Raw `t.Log`/failure-message output, keyed by the exact test name it was
  # reported under (root or subtest) - printed later only for tests that
  # actually failed, same as pytest's own "FAILURES" section.
  local output
  while IFS=$'\t' read -r test output; do
    [ -z "$test" ] && continue
    # @tsv escapes embedded tabs/newlines/backslashes as literal \t/\n/\\
    # so each record stays one physical line (what the `read` loop needs) -
    # reverse that here so the printed failure output shows real newlines,
    # not literal backslash-n text.
    output="${output//\\t/$'\t'}"
    output="${output//\\n/$'\n'}"
    output="${output//\\\\/\\}"
    TEST_OUTPUT["$test"]+="${output}"
  done < <(jq -r 'select(.Test != null and .Action == "output") | [.Test, .Output] | @tsv' "${results_json}")

  echo
  printf '%-60s %6s %6s %6s\n' "FILE" "PASS" "FAIL" "SKIP"
  printf '%-60s %6s %6s %6s\n' "$(printf '%.0s-' {1..60})" "------" "------" "------"
  # Colored per line, not per field: an ANSI escape wrapped around each
  # individual %-60s value would count toward that field's padding width
  # (printf has no notion of "invisible" characters), throwing the columns
  # out of alignment - format the plain-text row fully first, then wrap the
  # whole finished string in color/reset.
  for file in $(printf '%s\n' "${!FILE_PASS[@]}" "${!FILE_FAIL[@]}" "${!FILE_SKIP[@]}" | sort -u); do
    fail="${FILE_FAIL[$file]:-0}"
    row=$(printf '%-60s %6s %6s %6s' "$file" "${FILE_PASS[$file]:-0}" "$fail" "${FILE_SKIP[$file]:-0}")
    if [ "$fail" -gt 0 ]; then
      printf '%s%s%s\n' "$_C_RED" "$row" "$_C_RESET"
    else
      printf '%s%s%s\n' "$_C_GREEN" "$row" "$_C_RESET"
    fi
  done

  if [ "${#FAILED_TESTS[@]}" -gt 0 ]; then
    echo
    printf '%s%s%s\n' "$_C_RED" "=== FAILURES ===" "$_C_RESET"
    for test in "${FAILED_TESTS[@]}"; do
      printf '%s--- FAIL: %s (%s) ---%s\n' "$_C_RED" "$test" "${TEST_FILE[${test%%/*}]:-<unknown>}" "$_C_RESET"
      printf '%s' "${TEST_OUTPUT[$test]:-}"
    done
  fi

  echo
  if [ "$TOTAL_FAIL" -gt 0 ]; then
    printf '%s======================== %s passed, %s failed, %s skipped ========================%s\n' \
      "$_C_RED" "$TOTAL_PASS" "$TOTAL_FAIL" "$TOTAL_SKIP" "$_C_RESET"
    return 1
  fi
  printf '%s======================== %s passed, %s skipped ========================%s\n' \
    "$_C_GREEN" "$TOTAL_PASS" "$TOTAL_SKIP" "$_C_RESET"
  return 0
}

cd "$(dirname "$0")/../.."
source ./scripts/dev/util_container_engine.sh

cd "./server/backend"
BACKEND_DIR="$(pwd)"

GO_IMAGE="docker.io/library/golang:1.27-alpine"
CACHE_DIR="${BACKEND_DIR}/.gocache"
mkdir -p "${CACHE_DIR}/build" "${CACHE_DIR}/mod"

if ! which jq >/dev/null; then
  echo "ERROR: jq is required to summarize test output"
  exit 1
fi

RESULTS_JSON=$(mktemp)
trap 'rm -f "${RESULTS_JSON}"' EXIT

echo "### Running Go unit tests in a throwaway container ###"
set +e
"$CONTAINER_ENGINE" run --rm $CONTAINER_ENGINE_ARGS \
  -v "${BACKEND_DIR}":/app \
  -w /app \
  -e HOME=/app/.gocache \
  -e GOCACHE=/app/.gocache/build \
  -e GOMODCACHE=/app/.gocache/mod \
  --user "$(id -u):$(id -g)" \
  "$GO_IMAGE" \
  go test -json ./... > "${RESULTS_JSON}"
TEST_EXIT=$?
set -e

print_go_test_summary "${RESULTS_JSON}" || true

exit "${TEST_EXIT}"
