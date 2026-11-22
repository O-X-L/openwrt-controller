#!/bin/sh
# Bind-mounted by scripts/dev/run_dev_device.sh at /etc/init.d/usteer. The usteer
# package's real init script needs procd (it talks to the "service" ubus
# object), which this container does not have, and there is no radio to steer
# anyway - with the real one every config update that uses usteer fails in
# `enable`/`restart` and is rolled back. Present, so the apply command also
# skips installing the package here.
echo "[dev] usteer $*: no procd and no radio in this container, nothing to do" >&2
exit 0
