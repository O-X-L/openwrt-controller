#!/bin/sh
# Translates this container's env-var interface (the same one
# scripts/dev/test_e2e.sh already provisions) into the real agent's actual
# on-device config format - a UCI file, not env vars - then starts the
# minimal ubus daemon the agent requires at startup and execs it.
#
# controller-agent.lua only hard-requires a *live* ubusd to connect to
# (ubus.connect() failing is fatal); the "system" object it queries for
# heartbeats/reboot-detection is optional - both call sites handle a nil
# result gracefully - so no need to register one for this container to be
# a faithful run of the real agent.

set -eu

: "${AGENT_SERVER:?AGENT_SERVER must be set}"
: "${AGENT_SERVER_PORT:=8883}"
: "${AGENT_CONNECT_ID:?AGENT_CONNECT_ID must be set}"
: "${AGENT_CONNECT_KEY:?AGENT_CONNECT_KEY must be set}"

mkdir -p /etc/config
cat > /etc/config/controller-agent <<EOF
config agent 'main'
	option server '${AGENT_SERVER}'
	option server_port '${AGENT_SERVER_PORT}'
	option connect_id '${AGENT_CONNECT_ID}'
	option connect_key '${AGENT_CONNECT_KEY}'
EOF

# The MAC address file the dummy test models name
# (openwrt_models.DummyMACAddressFile): this container's own eth0 address,
# or a fixed one if it has none.
if [ -r /sys/class/net/eth0/address ]; then
	cat /sys/class/net/eth0/address > /etc/owrt-controller-test-mac
else
	echo "02:00:5e:00:00:01" > /etc/owrt-controller-test-mac
fi

mkdir -p /var/run
/sbin/ubusd &
sleep 1

exec eco /usr/sbin/controller-agent.lua
