.. _usage_device_onboarding:

.. include:: ../_include/head.rst

=====================
5 - Device Onboarding
=====================

Dependencies
************

* OpenWRT 25.12 or later (the ``apk`` package manager)
* Can reach the controller on the MQTT port (``8883`` by default)
* Internet access during onboarding (the agent package comes from the public apk
  repository, its ``lua-eco`` dependencies from the OpenWrt feeds) - for an
  offline setup, self-host a :ref:`local apk-repository <usage_internal_apk_repo>` instead
* A `supported device model <https://github.com/O-X-L/openwrt-controller/tree/latest/server/backend/internal/config/openwrt_models>`_
  to manage config — otherwise the device will be in monitoring-only mode

* The device has to have `enough free system-resources for the controller-agent <https://github.com/O-X-L/openwrt-controller/tree/latest/device_requirements.txt>`_:

  * Min. 2MB free diskspace (Recommended: 3MB)

  * Min. 8MB free RAM after OS-usage (Recommended: 16MB or more)

    We have seen issues with the processing of management-tasks when the device has <100MB total RAM built-in.  (*because of usage spikes etc*)

  * For low-resource wireless-access-point devices we recommend using/flashing an OpenWRT-firmware 
    :ref:`that does have fewer packages pre-installed <usage_troubleshooting_low_mem>`

* The controller currently does not yet set a "``root``"-user password for you.

  So you have to manually ensure one is set!

The agent repository
********************

The onboarding command fetches the agent package from an apk repository. By
default this is the project's **public repository** (served from GitHub, Codeberg or openwrt-controller.oxl.app -
see :ref:`Configuration <usage_config>`), so nothing has to be configured here.

For an offline/self-sustained setup, or to sign the packages with your own key, run a **local apk-repository** instead -
see :ref:`Local APK-Repository <usage_internal_apk_repo>`. The repository can be
moved to a new domain later; already-onboarded devices are updated with ``update_repo.sh`` (see ``docs_dev/Install.md``).

Onboarding
**********

Automated
=========

This is the recommended way.

In the WebUI (**Devices → Add device**), copy the onboarding information/command(s)
and paste it into the device shell.

It installs the agent, writes the certificates/config and starts the service.

.. todo: add image of webui-screenshot

.. todo: add image of shell onboarding-process

Manual
======

Build the ``.apk`` package, copy it and ``setup.sh`` to the device, then
pipe the onboarding config blob into ``sh setup.sh local``, entering the
passphrase when prompted.

After onboarding
****************

The device shows up in **Devices** and should switch to the **Online** state within a few seconds.

Its model, MAC, CPU and IPs are reported within a minute or two.

After that the **Push Config** can be used to send/provision the configured settings/configuration to that device.

The detailed status of that config-update task can be seen in the device-details page (*click on device-name to open it*).
It should be finished in <30s.

.. todo: add image of webui-screenshot showing newly adopted device

Firmware upgrades
*****************

See: :ref:`Device Firmware Upgrade <usage_device_firmware_upgrade>`
