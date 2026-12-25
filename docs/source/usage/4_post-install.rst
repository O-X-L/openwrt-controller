.. _usage_post_install:

.. |webui_group_list_dark| image:: ../_static/img/webui_group_list_dark.webp
   :class: wiki-img-dark

.. |webui_group_list_light| image:: ../_static/img/webui_group_list_light.webp
   :class: wiki-img-light

.. |webui_group_details_network_dark| image:: ../_static/img/webui_group_details_network_dark.webp
   :class: wiki-img-dark

.. |webui_group_details_network_light| image:: ../_static/img/webui_group_details_network_light.webp
   :class: wiki-img-light

.. |webui_group_details_wireless_1_dark| image:: ../_static/img/webui_group_details_wireless_1_dark.webp
   :class: wiki-img-dark

.. |webui_group_details_wireless_1_light| image:: ../_static/img/webui_group_details_wireless_1_light.webp
   :class: wiki-img-light

.. |webui_group_details_wireless_2_dark| image:: ../_static/img/webui_group_details_wireless_2_dark.webp
   :class: wiki-img-dark

.. |webui_group_details_wireless_2_light| image:: ../_static/img/webui_group_details_wireless_2_light.webp
   :class: wiki-img-light

.. |webui_group_details_wireless_3_dark| image:: ../_static/img/webui_group_details_wireless_3_dark.webp
   :class: wiki-img-dark

.. |webui_group_details_wireless_3_light| image:: ../_static/img/webui_group_details_wireless_3_light.webp
   :class: wiki-img-light

.. |webui_group_details_ssh_dark| image:: ../_static/img/webui_group_details_ssh_dark.webp
   :class: wiki-img-dark

.. |webui_group_details_ssh_light| image:: ../_static/img/webui_group_details_ssh_light.webp
   :class: wiki-img-light

.. |webui_group_details_system_dark| image:: ../_static/img/webui_group_details_system_dark.webp
   :class: wiki-img-dark

.. |webui_group_details_system_light| image:: ../_static/img/webui_group_details_system_light.webp
   :class: wiki-img-light


.. include:: ../_include/head.rst

================
4 - Post Install
================

First steps in the WebUI
########################

Groups / Configuration Management
*********************************

* Open the Groups-Tab and create additional groups if you need some.
  The configuration-settings are inherited by nested child-groups and they can override single ones.

    |webui_group_list_dark|

    |webui_group_list_light|

* You have to at least configure the **Country** you are located at under ``Global - Wireless`` as this is a required setting!

* Then configure the **Networks** like VLANs.

    |webui_group_details_network_dark|

    |webui_group_details_network_light|

* After that you can add **Wireless** networks (SSID's).

    |webui_group_details_wireless_3_dark|

    |webui_group_details_wireless_3_light|

    .. example:: Additional Wireless Settings
       :collapsible:

          |webui_group_details_wireless_1_dark|

          |webui_group_details_wireless_1_light|

          |webui_group_details_wireless_2_dark|

          |webui_group_details_wireless_2_light|

* We strongly recommend to configure **SSH access** to give you fallback management-access.

    |webui_group_details_ssh_dark|

    |webui_group_details_ssh_light|

* And optionally also some **System** settings.

    |webui_group_details_system_dark|

    |webui_group_details_system_light|


Adding first device
*******************

1. **Devices → Add device**:

   Name it and pick its group. The onboarding information is only shown once: copy it now.

2. Make sure the device has network access and can connect to the controller-system.

   Then paste the command(s) copied before into the SSH-shell of that new device.

   For detailed info see: `3 - Device Onboarding <3_device-onboarding.rst>`_

3. After the device changed to **Online** in the controller WebUI you can
   click on **Push Config** to send and provision the configured settings on that device.

----

Backup
######

You should setup a scheduled backup-job.

See: :ref:`Backup <usage_backup>`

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

          This method is not yet stable! Only for testing purposes!

      Create a backup of the data-volume and database.

      Pull the latest version of the container image:

      .. code-block:: bash

          docker pull oxlorg/openwrt-controller:latest

      After that, re-create the container mounting the same ``/data`` volume.

.. example:: Method 4: Simple Home-Setup (on-demand)
   :collapsible:

      Create a backup of the data-directory and database.

      To upgrade, download the new binary :ref:`as seen in the install steps <usage_install_build_simple_local>` and replace your existing one.
