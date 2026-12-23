.. _usage_post_install:

.. include:: ../_include/head.rst

================
4 - Post Install
================

First steps in the WebUI
########################

1. **Groups** — set up the Wi-Fi networks (SSIDs) under *Wireless*, the VLANs
   under *Network*, the time zone / time servers / logging under *System* and
   the SSH settings. Best on the *global* group so everything inherits it;
   sub-groups only override what differs.
2. **Devices → Add device** — name it and pick its group. The onboarding
   command is shown once: copy it now.
3. Onboard the device (see `3 - Device Onboarding <3_device-onboarding.rst>`_).
4. **Apply** on the device page sends the group's settings to it.

----

.. _usage_post_install_backup:

Backup
######

See: `Example for a backup-script <https://github.com/O-X-L/openwrt-controller/blob/latest/examples/backup-script.sh>`_

External Database
*****************

If you use Postgres as database, you should also create a database-dump!

Example:

.. code-block::

   pg_dump -U your_username -h your_host -d your_database_name > backup_file.sql


Data & SQLite Database
**********************

The controller stores its data inside the ``OWC_PATH_DATA`` directory. By default: ``/var/local/openwrt-controller/``.

For a containerized setup this is the ``data`` volume.

Configuration
*************

You might also want to back-up the configuration-directory: ``/etc/openwrt-controller/``.

----

Upgrade
#######

.. note::

    This section upgrades the *controller* itself. To upgrade a *device's*
    OpenWrt firmware instead, see
    :ref:`Device Firmware Upgrade <usage_device_firmware_upgrade>`.

.. example:: Setup Method 1: Containerized - built locally
   :collapsible:

      Create a backup of the data-volume and database.

      To upgrade the controller, re-build the image from the current codebase as seen in :ref:`the install-docs <usage_install_ct_local>`.

      After that, re-create the container mounting the same ``/data`` volume.

.. example:: Setup Method 2: Locally as Service
   :collapsible:

      Create a backup or the data-directory and database.

      If ran as VM: Create a temporary snapshot.

      To upgrade the controller, re-build the binary from the current codebase as seen in :ref:`the install-docs <usage_install_build_svc_local>`.

      Update the binary:

      .. code-block:: bash

         systemctl stop openwrt-controller.service
         rm /usr/local/bin/openwrt-controller
         mv ./build/openwrt-controller /usr/local/bin/openwrt-controller
         chmod 755 /usr/local/bin/openwrt-controller
         systemctl start openwrt-controller.service
         systemctl status openwrt-controller.service

.. example:: Method 3: Containerized - prebuilt image
   :collapsible:

      .. warning::

          This method is not yet available!
