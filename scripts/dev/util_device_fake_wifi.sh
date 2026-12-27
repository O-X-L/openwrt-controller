#!/bin/sh
# Bind-mounted by scripts/dev/run_dev_device.sh at /opt/dev/bin/wifi. The real
# `wifi` helper (netifd's) isn't in this minimal container and there's no radio
# to reload anyway - without it every config update's `wifi reload` exits 127,
# failing the update and triggering a rollback.
echo "[dev] wifi $*: no radio in this container, nothing to do" >&2
exit 0
