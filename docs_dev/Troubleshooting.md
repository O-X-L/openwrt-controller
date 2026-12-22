# Troubleshooting Guide

## Agents / Devices

### Config Apply / Verification failed

* Write the system-logs to /tmp/ while the config-update is performed:

  ```sh
  # send logs to /tmp/
  logread -f > /tmp/sys.log &

  # perform config-update via WebUI-button
  # wait for task-status in WebUI to be failed

  # stop the logging
  ps | grep logread
  kill <PID>

  # read the logs
  less /tmp/sys.log
  ```

* For the agent's full view (inbound task payloads and every response it sends) enable its debug logging - **the log
  then contains the config files incl. Wi-Fi keys**, so turn it off again afterwards:

  ```sh
  uci set controller-agent.main.debug=1 && uci commit controller-agent && /etc/init.d/controller-agent restart
  # ... reproduce ...
  uci set controller-agent.main.debug=0 && uci commit controller-agent && /etc/init.d/controller-agent restart
  ```

* Intercept the full raw new config to /tmp/ while the config-update is performed:

  See "`scripts/manual-testing/log-network-config-changes.sh`"

* If you think you found the issue - try to change the config manually and apply it.

  For network-config you can use this script that performs a rollback if the gateway isn't reachable afterwards (anti-lockout): "`scripts/manual-testing/log-network-config-changes.sh`"

### Low-Memory Devices

* We recommend using/flashing an OpenWRT-firmware with minimal pre-installed packages!

  Via the [Firmware Selector](https://firmware-selector.openwrt.org/) you can create a custom firmware-build by modifying the pre-installed packages. For a simple wireless-access-point device you could remove these packages:

  * ``dnsmasq`` (*DHCP- & DNS-server*)
  * ``odhcp6c`` & ``odhcpd-ipv6only`` (*IPv6 DHCP-client & -server*)
  * ``ppp`` & ``ppp-mod-pppoe``
  * ``luci`` & ``luci-app-attendedsysupgrade`` (*per-Device WebUI*)
  * IF you will not manage the firewall anyway:
    * ``firewall4``
    * ``kmod-nft-offload``
    * ``nftables``

* If you see that the device has to handle lots of wireless-clients and it shows RAM/CPU spikes => add more wireless-access-points in that area as it might get unstable
