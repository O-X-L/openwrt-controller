#!/bin/sh
# Bind-mounted by scripts/dev/run_dev_device.sh at /opt/dev/bin/iwinfo (ahead of
# the real iwinfo on $PATH, like util_device_fake_curl.sh). The minimal dev
# rootfs has no radio and no iwinfo, so the wifi-clients monitoring task's
# command (`iwinfo | grep ESSID: ...` then `iwinfo <iface> assoclist`) would
# otherwise fail. This stands in: `iwinfo` (no args) lists a couple of
# interfaces with an ESSID each, and `iwinfo <iface> assoclist` prints a few
# sample clients - enough for the controller to count clients and their
# signal. The count and signal drift a little with time so the WebUI charts
# move instead of drawing a flat line.
set -eu

list_interfaces() {
	echo 'phy0-ap0     ESSID: "TestWiFi"'
	echo 'phy1-ap0     ESSID: "TestWiFi"'
}

case "$#" in
	0)
		list_interfaces
		;;
	*)
		if [ "${2:-}" = "assoclist" ]; then
			# 2..4 clients, signal drifting between about -63 and -73 dBm.
			n=$((2 + ($(date +%s) % 3)))
			i=1
			while [ "$i" -le "$n" ]; do
				sig=$((62 + ($(date +%s) / 5) % 9 + i))
				case "$i" in
					1) mac='c2:c8:b5:2b:4b:88' ;;
					2) mac='1c:af:4a:73:f7:b8' ;;
					3) mac='36:0c:9c:77:9b:10' ;;
					*) mac='b6:24:47:c5:93:29' ;;
				esac
				printf '%s  -%d dBm / -95 dBm (SNR %d)  1000 ms ago\n' "$mac" "$sig" "$((95 - sig))"
				i=$((i + 1))
			done
		fi
		;;
esac
