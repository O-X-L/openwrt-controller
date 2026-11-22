#!/bin/sh
# Bind-mounted by scripts/dev/run_dev_device.sh at /opt/dev/bin/wifi. The real
# `wifi` helper (netifd's) isn't in this minimal container and there is no
# radio to reload anyway - without it every config update's `wifi reload`
# apply command exits 127, fails the update and triggers a rollback.
echo "[dev] wifi $*: no radio in this container, nothing to do" >&2
exit 0
