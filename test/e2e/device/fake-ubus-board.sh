#!/bin/sh
# Wraps the real `ubus` CLI binary (moved aside to REAL_UBUS_PATH by the
# Dockerfile at build time) so `ubus call system board` - the shell command
# internal/monitor.TypeHardwareModel dispatches to every device - has
# something real to report: this container has no actual hardware to ask.
# Everything else passes straight through to the real binary unchanged.
#
# This only affects shell-invoked `ubus` (i.e. exactly the generic-task
# executor's command path, run_command's `sh -c`) -
# controller-agent.lua's own ubus_conn:call("system", "info", ...) for
# heartbeats goes over the ubus socket directly via the libubus Lua
# binding, never through this CLI wrapper, so it's unaffected either way.
#
# Reports internal/config/openwrt_models.DUMMY's dedicated test model
# (1_dummy.go), not a real manufacturer's - a real one can be
# renamed/discontinued once the product ships, which would silently break
# every e2e config-update test case for a reason having nothing to do
# with what they actually test.
if [ "$1" = "call" ] && [ "$2" = "system" ] && [ "$3" = "board" ]; then
  echo '{"kernel":"5.15.150","hostname":"OpenWrt","system":"e2e-test","model":"OWRT-Controller Test AP (DSA, 1 NIC)","board_name":"e2e,test-device"}'
  exit 0
fi
exec REAL_UBUS_PATH "$@"
