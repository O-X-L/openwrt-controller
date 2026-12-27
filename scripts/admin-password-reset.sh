#!/usr/bin/env bash
# Resets the built-in "admin" password by writing a fresh Argon2 hash straight
# into the controller's DB - no restart needed (password_hash is read on every
# login). CLI counterpart to the OWC_INITIAL_ADMIN_PWD_HASH seeding flow (which
# only applies when the stored hash is empty).
#
# SQLite (default): DB_PATH, or DB_VOLUME for the compose named volume; the
# controller container is briefly stopped around the write so it can't race it.
# Postgres (OWC_DB_DRIVER=postgres): connects over OWC_PSQL_* (the backend's own
# DSN); no container stop needed.
#
# Usage:
#   scripts/admin-password-reset.sh               # prompts (hidden)
#   DB_PATH=/path/to/controller_sqlite.db scripts/admin-password-reset.sh
#   DB_VOLUME=owrt-controller-data scripts/admin-password-reset.sh  # compose install
#   OWC_DB_DRIVER=postgres OWC_PSQL_HOST=db ... scripts/admin-password-reset.sh
#
# The work is a tiny Go helper (cmd/admin-password-reset) using the backend's own
# driver/pragmas and util.Argon2HashSecret - no host `sqlite3` needed. This wrapper
# only handles the hidden prompt and the `go run` / throwaway-`golang`-container
# fallback (mirrors scripts/hash-password.sh). DB_PATH defaults to docs_dev/Install.md's
# host bind-mount; DB_VOLUME targets a named docker volume whose DB is /data/controller_sqlite.db.
set -euo pipefail

cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"

DB_PATH="${DB_PATH:-/var/local/openwrt-controller/controller_sqlite.db}"
DB_DRIVER="${OWC_DB_DRIVER:-sqlite}"
OWC_CONTAINER="${OWC_CONTAINER:-owrt-controller}"

# stdin only (never an argv), so the password never lands in history or `ps`.
read -r -s -p "New admin password: " password
[ -t 0 ] && printf '\n'
if [ -z "$password" ]; then
	echo "ERROR: empty password" >&2
	exit 1
fi

# Pass only the postgres env vars that are actually set, so docker doesn't
# warn about unset variables.
DB_ENV_ARGS=()
for v in OWC_DB_DRIVER OWC_PSQL_HOST OWC_PSQL_PORT OWC_PSQL_USER OWC_PSQL_PASSWORD OWC_PSQL_DB OWC_PSQL_SSLMODE; do
	[ -n "${!v:-}" ] && DB_ENV_ARGS+=(-e "$v")
done

# go prints "go: downloading ..." to stderr on first fetch; capture it, surface only on failure.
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

# SQLite only: stop the controller so the file write can't race it (WAL already
# makes concurrent access safe; this is belt-and-suspenders for a local file).
# `|| true`: no docker / no such container (local `go run` host) must not abort.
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
