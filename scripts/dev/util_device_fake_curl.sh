#!/bin/sh
# Bind-mounted by scripts/dev/run_dev_device.sh at /opt/dev/bin/curl (ahead of
# the real curl on $PATH - run_dev_device.sh puts /opt/dev/bin first) so
# the one fetch the real, copy-pasted onboarding command makes - its own
# `curl -sSL '<SetupScriptURL>' -o /tmp/setup.sh` step, see
# internal/onboarding.BuildOnboardingCommand - is transparently served from
# a freshly-built, local copy of client/setup.sh (also bind-mounted, at
# DEV_SETUP_SCRIPT below) instead of actually reaching out to the real
# hosted one. Nothing else about the onboarding command changes - `apk add
# curl` still installs the real binary normally, this is the only call
# that's ever intercepted.
#
# Every other curl invocation (anything else typed by hand in the shell)
# passes straight through to that real binary, found by stripping this
# wrapper's own directory back out of $PATH first - otherwise `command -v`
# would just find this same wrapper again.
set -eu

DEV_SETUP_SCRIPT="/opt/dev/setup.sh"
WRAPPER_DIR="$(cd "$(dirname "$0")" && pwd)"

prev=""
for arg in "$@"; do
  if [ "$prev" = "-o" ] && [ "$arg" = "/tmp/setup.sh" ] && [ -r "$DEV_SETUP_SCRIPT" ]; then
    echo "[dev] serving $DEV_SETUP_SCRIPT locally instead of fetching it" >&2
    cp "$DEV_SETUP_SCRIPT" /tmp/setup.sh
    exit 0
  fi
  prev="$arg"
done

REAL_CURL=$(PATH="$(echo "$PATH" | sed "s#${WRAPPER_DIR}:##")" command -v curl || true)
if [ -z "$REAL_CURL" ]; then
  echo "util_device_fake_curl.sh: no real curl found on \$PATH (run 'apk add curl' first)" >&2
  exit 127
fi
exec "$REAL_CURL" "$@"
