#!/usr/bin/env bash
# Thin wrapper: runs the containerized backend integration suite under
# server/backend/test/integration/ (needs Docker) - see that directory's
# run.sh for what it actually does (spins up Postgres, then runs
# `go test -tags=integration` against both the SQLite and Postgres
# backends; the MQTT broker is embedded in-process by the code under test
# either way, so no separate broker container is needed).

set -euo pipefail

cd "$(dirname "$0")/../.."

bash ./server/backend/test/integration/run.sh
