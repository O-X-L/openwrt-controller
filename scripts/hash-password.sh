#!/usr/bin/env bash
# Prints the Argon2 hash of a password, in the format the controller's
# OWC_INITIAL_ADMIN_PWD_HASH expects (the same string its
# internal/util.Argon2HashSecret produces). The password is read from stdin
# only - never a command-line argument, so it never lands in shell history or
# `ps` output. Usage:
#
#   scripts/hash-password.sh            # prompts for the password (hidden)
#   OWC_INITIAL_ADMIN_PWD_HASH="$(scripts/hash-password.sh)" ./run.sh
#   printf 'password\n' | scripts/hash-password.sh   # piped (no echo, no history)
#
# The password is fed to a tiny Go helper (cmd/hash-password) over stdin rather
# than re-implementing Argon2 in shell - this guarantees the hash is
# byte-compatible with what the backend verifies against. It runs via `go run`
# when a Go toolchain is available, else via a throwaway `golang` container
# (matching the image the backend itself is built from) so it works on a host
# that only has Docker.
set -euo pipefail

cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"

# -s hides the echo, so the password never appears on screen/history.
read -r -s -p "Password: " password
# newline after the hidden prompt (interactive only - never when stdin is
# piped, so a piped run still captures a bare hash).
[ -t 0 ] && printf '\n'
if [ -z "$password" ]; then
	echo "ERROR: empty password" >&2
	exit 1
fi

# The `go` tool prints "go: downloading ..." progress to stderr the first
# time it fetches a module. Capture stderr so stdout stays a bare hash, and
# only surface it when the run actually fails (so a missing toolchain/module
# still reports its real error instead of a silent empty hash).
errfile="$(mktemp)"
trap 'rm -f "$errfile"' EXIT

if command -v go >/dev/null 2>&1; then
	hash="$( printf '%s\n' "$password" | (cd server/backend && go run ./cmd/hash-password) 2>"$errfile" )" || {
		cat "$errfile" >&2
		exit 1
	}
else
	hash="$( printf '%s\n' "$password" | docker run -i --rm --network=host -v "${REPO_ROOT}/server/backend:/src" -w /src \
		golang:1.27-alpine go run ./cmd/hash-password 2>"$errfile" )" || {
		cat "$errfile" >&2
		exit 1
	}
fi

printf '%s\n' "$hash"
