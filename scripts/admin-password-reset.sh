#!/usr/bin/env bash
# Resets the built-in "admin" user's password by writing a fresh Argon2 hash
# straight into the controller's database - no restart needed (the backend
# reads password_hash on every login). This is the direct CLI counterpart to
# the OWC_INITIAL_ADMIN_PWD_HASH seeding flow (which only applies when the
# stored hash is empty).
#
# Works against whichever backend the controller is configured for:
#   - SQLite (default): the DB file (DB_PATH, or DB_VOLUME for the compose
#     named volume). The controller container is briefly stopped around the
#     write so it can't race it.
#   - Postgres (OWC_DB_DRIVER=postgres): connects over OWC_PSQL_* (the same
#     DSN the backend builds); no container stop needed.
#
# Usage:
#   scripts/admin-password-reset.sh               # prompts (hidden)
#   DB_PATH=/path/to/controller_sqlite.db scripts/admin-password-reset.sh
#   DB_VOLUME=owrt-controller-data scripts/admin-password-reset.sh  # compose install
#   OWC_DB_DRIVER=postgres OWC_PSQL_HOST=db ... scripts/admin-password-reset.sh
#
# The actual work is a tiny Go helper (cmd/admin-password-reset) that opens the
# DB with the exact same driver/pragmas the backend uses and hashes with the
# same util.Argon2HashSecret - no host `sqlite3` needed. This wrapper just
# handles the hidden password prompt and the `go run` / throwaway-`golang`-container
# fallback, mirroring scripts/hash-password.sh. DB_PATH defaults to docs_dev/Install.md's
# host bind-mount path; set DB_VOLUME to target a named docker volume (compose),
# whose DB lives at /data/controller_sqlite.db.
set -euo pipefail

cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"

DB_PATH="${DB_PATH:-/var/local/openwrt-controller/controller_sqlite.db}"
DB_DRIVER="${OWC_DB_DRIVER:-sqlite}"
OWC_CONTAINER="${OWC_CONTAINER:-owrt-controller}"

# The password is read from stdin only (never a command-line argument, so it
# never lands in shell history or `ps` output).
read -r -s -p "New admin password: " password
[ -t 0 ] && printf '\n'
if [ -z "$password" ]; then
	echo "ERROR: empty password" >&2
	exit 1
fi

# Env vars the docker fallback passes through to reach the same DB (postgres
# connection). Only pass ones that are actually set, so docker doesn't warn
# about unset variables.
DB_ENV_ARGS=()
for v in OWC_DB_DRIVER OWC_PSQL_HOST OWC_PSQL_PORT OWC_PSQL_USER OWC_PSQL_PASSWORD OWC_PSQL_DB OWC_PSQL_SSLMODE; do
	[ -n "${!v:-}" ] && DB_ENV_ARGS+=(-e "$v")
done

# The `go` tool prints "go: downloading ..." progress to stderr the first time
# it fetches a module. Capture stderr so stdout stays clean, and only surface
# it when the run actually fails.
errfile="$(mktemp)"
trap 'rm -f "$errfile"' EXIT

run_reset() {
	if command -v go >/dev/null 2>&1; then
		(cd server/backend && go run ./cmd/admin-password-reset)
	elif [ "$DB_DRIVER" = "postgres" ]; then
		docker run -i --rm --network=host "${DB_ENV_ARGS[@]}" \
			-v "${REPO_ROOT}/server/backend:/src" -w /src golang:1.27-alpine \
			go run ./cmd/admin-password-reset
	elif [ -n "${DB_VOLUME:-}" ]; then
		docker run -i --rm --network=host -e DB_PATH=/data/controller_sqlite.db -v "${DB_VOLUME}:/data" \
			-v "${REPO_ROOT}/server/backend:/src" -w /src golang:1.27-alpine \
			go run ./cmd/admin-password-reset
	else
		docker run -i --rm --network=host -e "DB_PATH=/data/$(basename "$DB_PATH")" -v "$(dirname "$DB_PATH"):/data" \
			-v "${REPO_ROOT}/server/backend:/src" -w /src golang:1.27-alpine \
			go run ./cmd/admin-password-reset
	fi
}

# SQLite only: briefly stop the controller so the file write can't race it
# (WAL + busy_timeout already make concurrent access safe, but stopping is
# belt-and-suspenders for a local file). `|| true`: no docker / no such
# container (e.g. a local `go run` host) must not abort the reset.
if [ "$DB_DRIVER" != "postgres" ]; then
	docker stop "$OWC_CONTAINER" >/dev/null 2>&1 || true
fi

if printf '%s\n' "$password" | run_reset 2>"$errfile"; then
	status=0
else
	cat "$errfile" >&2
	status=1
fi

if [ "$DB_DRIVER" != "postgres" ]; then
	docker start "$OWC_CONTAINER" >/dev/null 2>&1 || true
fi

exit "$status"
