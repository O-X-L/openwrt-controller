.. _usage_troubleshooting:

.. include:: ../_include/head.rst

===============
Troubleshooting
===============

Admin Password reset
********************

You can reset a forgotten admin password by running this script: ``scripts/admin-password-reset.sh``

Note: It requires either ``golang`` or a containerization engine (podman/docker) locally installed where you run it.

.. code-block:: bash

    # on the server running the controller - requires either go or docker/podman locally installed
    git clone https://github.com/O-X-L/openwrt-controller /var/lib/openwrt-controller
    cd /var/lib/openwrt-controller
    bash scripts/hash-password.sh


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

Agent-Service Debug-Logging
===========================
.. warning::

    The debug-mode logs the config files including Wi-Fi keys, so turn it off again afterwards!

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
