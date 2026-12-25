.. _usage_troubleshooting:

.. include:: ../_include/head.rst

===============
Troubleshooting
===============

Device Onboarding
*****************

If you run into any issues it is recommended to run the setup-command(s) one after another so you can exactly see where it occurs.

"Killed" in Output
==================

If the setup-script fails randomly and you see the string "`Killed`" in the output the device probably ram out of RAM and the OOM-killer killed a process (*most likely the apk process*).

In that case you need to free more RAM on that device. Note: You might also run into issues with management-tasks later on if the device has so little free RAM!

----

Controller - Admin Password reset
*********************************

You can reset a forgotten admin password by running this script: ``scripts/admin-password-reset.sh``

Note: It requires either ``golang`` or a containerization engine (podman/docker) locally installed where you run it.

.. code-block:: bash

    # on the server running the controller - requires either go or docker/podman locally installed
    git clone https://github.com/O-X-L/openwrt-controller /var/lib/openwrt-controller
    cd /var/lib/openwrt-controller
    bash scripts/admin-password-reset.sh


----

Config apply / verification failed
**********************************

A failed config update is visible in the device's task history: it shows
whether the apply or the verify step failed, and the output of each step.

To dig deeper:

Check System-Logs
=================

* Capture the device's system log while the update runs.

  .. code-block:: sh

      logread -f > /tmp/sys.log &

* Perform the config update, wait for the task status, then stop the log 

  .. code-block:: sh

      ps | grep logread
      kill <PID>

* Read the logs: ``less /tmp/sys.log``

Log changes of Config-File
==========================

With this command you can see exactly what content is provisioned by the controller into a specific configuration-file:

.. code-block:: sh

    CONFIG_FILE=/etc/config/network
    LOG_FILE=/tmp/network_config.log
    DURATION_SEC=10
    rm $LOG_FILE
    i=0; while [ "$i" -lt $DURATION_SEC ]; do { echo "TIME: $(date "+%H:%M:%S")"; cat $CONFIG_FILE; } >> $LOG_FILE; i=$((i+1)); sleep 1; done

    # or alternatively as one-liner:
    # i=0; while [ "$i" -lt 10 ]; do { echo "TIME: $(date "+%H:%M:%S")"; cat /etc/config/network; } >> /tmp/config.log; i=$((i+1)); sleep 1; done

    # perform config-push
    # wait for the ssh-connection to re-establish after the config-rollback

    # check the log-file
    less $LOG_FILE

It basically appends the content of the ``CONFIG_FILE`` to the ``LOG_FILE`` every second for 10 seconds.

This can be very useful to troubleshoot/debug issues with invalid config.

Agent-Service Debug-Logging
===========================

.. warning::

    With the debug-mode enabled the agent logs the whole received task-payload which includes the full config-file contents including sensible data like Wifi-Secrets.

    So make sure to turn it off again afterwards!

* Enable the agent's debug logging:

  .. code-block:: sh

      uci set controller-agent.main.debug=1
      uci commit controller-agent
      /etc/init.d/controller-agent restart

* Reproduce the problem, then disable it again:

  .. code-block:: sh

      uci set controller-agent.main.debug=0
      uci commit controller-agent
      /etc/init.d/controller-agent restart

Common Issues
=============

* Failure to update the "``usteer``" config: ``Command failed: ubus call usteer set_config ... (Request timed out)"``

  This most likely happens because the target-device has too much CPU/RAM load.

  Retrying to manually push the config-update might work for devices with actually "weak" hardware.

----

.. _usage_troubleshooting_low_mem:

Low-memory devices
******************

Use (or flash) an OpenWRT firmware with minimal pre-installed packages - the
`Firmware Selector <https://firmware-selector.openwrt.org/>`_ can build one, or
build one locally as described under
:ref:`Building custom firmware images <usage_device_firmware_upgrade>`.
For a simple access point you can typically remove:

* ``dnsmasq`` (DHCP & DNS server), ``odhcp6c`` (IPv6 DHCP client), ``odhcpd-ipv6only`` (IPv6 DHCP server)
* ``ppp`` & ``ppp-mod-pppoe``
* ``luci`` & ``luci-app-attendedsysupgrade`` (per-device WebUI)
* ``firewall4``, ``kmod-nft-offload``, ``nftables`` (if you don't manage the firewall)

If a device handles many wireless clients and shows RAM/CPU spikes, add more
access points in that area rather than overloading a single one.

But still you might run into random issues with the processing of management-tasks if the device has <100MB total built-in RAM. (*because of usage spikes etc*)
