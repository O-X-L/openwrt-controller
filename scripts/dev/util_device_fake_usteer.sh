#!/bin/sh
# Bind-mounted by scripts/dev/run_dev_device.sh at /etc/init.d/usteer. The real
# init script needs procd (talks to the "service" ubus object), which this
# container lacks, and there's no radio to steer anyway - with the real one every
# config update that uses usteer fails in `enable`/`restart` and rolls back.
# Present, so the apply command also skips installing the package here.
echo "[dev] usteer $*: no procd and no radio in this container, nothing to do" >&2
exit 0
