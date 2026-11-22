#!/usr/bin/env bash
# Removes every "-- BEGIN TEST-ONLY" ... "-- END TEST-ONLY" block (markers
# included) from a Lua source file, in place. Used on the build-tree copy of
# controller-agent.lua so unit-test hooks never ship in the apk package.
#
# Fails (leaving the file untouched) on unbalanced/nested/missing markers, or
# if no block was found at all (a silent no-op would ship the hooks).
#
# Usage: scripts/dev/util_strip_test_hooks.sh <file.lua>

set -euo pipefail

FILE="${1:?usage: $0 <file.lua>}"
TMP="$(mktemp)"
trap 'rm -f "$TMP"' EXIT

awk '
  /^[[:space:]]*-- BEGIN TEST-ONLY[[:space:]]*$/ {
    if (inblock) { print "nested BEGIN TEST-ONLY at line " NR > "/dev/stderr"; bad=1; exit 1 }
    inblock=1; blocks++; next
  }
  /^[[:space:]]*-- END TEST-ONLY[[:space:]]*$/ {
    if (!inblock) { print "END TEST-ONLY without BEGIN at line " NR > "/dev/stderr"; bad=1; exit 1 }
    inblock=0; next
  }
  !inblock { print }
  END {
    if (bad) exit 1
    if (inblock) { print "unterminated BEGIN TEST-ONLY" > "/dev/stderr"; exit 1 }
    if (!blocks) { print "no TEST-ONLY block found" > "/dev/stderr"; exit 1 }
  }
' "$FILE" > "$TMP"

if grep -q 'TEST-ONLY\|_for_testing' "$TMP"; then
  echo "ERROR: test-only code still present in stripped output" >&2
  exit 1
fi

cp "$TMP" "$FILE"
