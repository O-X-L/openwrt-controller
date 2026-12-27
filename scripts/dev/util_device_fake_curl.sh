#!/bin/sh
# Bind-mounted by scripts/dev/run_dev_device.sh at /opt/dev/bin/curl (ahead of
# the real curl on $PATH) so the onboarding command's own
# `curl -sSL '<SetupScriptURL>' -o /tmp/setup.sh` step (see
# internal/onboarding.BuildOnboardingCommand) is served from a freshly-built,
# local copy of apk/setup.sh instead of reaching the real hosted one. Nothing
# else changes - `apk add curl` still installs the real binary; this is the only
# call ever intercepted.
#
# Every other curl invocation passes through to the real binary, found by
# stripping this wrapper's own dir out of $PATH first - otherwise `command -v`
# would find this same wrapper again.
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
