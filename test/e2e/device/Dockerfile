# The "device" every E2E test case starts: the real client agent (client/package/controller-agent/files/...)
# running on lua-eco inside a real OpenWrt userland - not a copy of its logic, not an Alpine/Debian box with
# an OpenWRT-sounding name: ubus/uci are OpenWRT-specific and only exist in OpenWrt's own feeds.
#
# The base is the apk-based rootfs image of the OpenWrt release under test (ROOTFS_IMAGE, built by
# client/test/build_openwrt_rootfs_image.sh - scripts/dev/test_integration_e2e_device.sh does that and passes it
# in), so the agent runs on that release's own lua-eco (25.12.x: 3.x, snapshot: 4.x - CHANGELOG.md v0.0.43).

ARG ROOTFS_IMAGE=localhost/owrt-controller-test-rootfs:local
FROM ${ROOTFS_IMAGE}

# What the package's DEPENDS pull in on a real device (client/package/controller-agent/Makefile), plus
# ubusd (the agent needs a live ubus daemon; the package doesn't depend on it, every real OpenWrt runs it).
RUN apk update && apk add \
      lua-eco lua-eco-mqtt lua-eco-ssl lua-eco-dns lua-eco-ubus lua-eco-uci lua-cjson-lua5.4 \
      ubus ubusd

# Installed exactly where the package puts them: the agent script in /usr/sbin, the agent's
# modules where lua-eco's Lua 5.4 finds them by default.
COPY client/package/controller-agent/files/usr/sbin/controller-agent.lua /usr/sbin/controller-agent.lua
COPY client/package/controller-agent/files/usr/sbin/controller-agent-mqtt.lua /usr/lib/lua/5.4/controller-agent-mqtt.lua
COPY client/package/controller-agent/files/usr/sbin/controller-agent-json.lua /usr/lib/lua/5.4/controller-agent-json.lua
RUN chmod +x /usr/sbin/controller-agent.lua

# This container has no real hardware to report on, but
# internal/monitor.TypeHardwareModel's "ubus call system board" still needs
# a real device to link a hardware model before config-update dispatch is
# even possible (internal/apiserver/task.HandleCreateConfig) - move the
# real `ubus` binary aside and put a thin wrapper in its place that fakes
# just that one subcommand, passing everything else through unchanged. The
# real path is resolved here (build time, inside the real rootfs) rather
# than hardcoded, since it isn't the same across every OpenWrt
# release/target.
COPY test/e2e/device/fake-ubus-board.sh /tmp/fake-ubus-board.sh
RUN real_ubus="$(command -v ubus)" && \
    mv "$real_ubus" "${real_ubus}.real" && \
    sed "s#REAL_UBUS_PATH#${real_ubus}.real#" /tmp/fake-ubus-board.sh > "$real_ubus" && \
    chmod +x "$real_ubus" && \
    rm /tmp/fake-ubus-board.sh

COPY test/e2e/device/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh

ENTRYPOINT ["/entrypoint.sh"]
