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

  * Min. 1MB free diskspace (Recommended: 3MB)

  * Min. 8MB free RAM after OS-usage (Recommended: 16MB)

  * For low-resource wireless-access-point devices we recommend using/flashing an OpenWRT-firmware 
    :ref:`that does have fewer packages pre-installed <usage_troubleshooting_low_mem>`


The agent repository
********************

The onboarding command fetches the agent package from an apk repository. By
default this is the project's **public repository** (served from GitHub or
Codeberg - see :ref:`Configuration <usage_config>`), so nothing has to be
configured here.

For an offline/self-sustained setup, or to sign the packages with your own
key, run a **local apk-repository** instead - see
:ref:`Local APK-Repository <usage_internal_apk_repo>`. The repository can be
moved to a new domain later; already-onboarded devices are updated with
``update_repo.sh`` (see ``docs_dev/Install.md``).

Onboarding
**********

Option 1 — automated (recommended)
    In the WebUI (**Devices → Add device**), copy the one-line onboarding
    command and paste it into the device shell. It installs the agent, writes
    the certificates/config and starts the service.

Option 2 — manual
    Build the ``.apk`` package, copy it and ``setup.sh`` to the device, then
    pipe the onboarding config blob into ``sh setup.sh local``, entering the
    passphrase when prompted.

After onboarding
****************

The device shows up in **Devices** (online within seconds). Its model, MAC,
CPU and IPs are reported within a minute or two; **Apply** sends the group's
settings, **Reboot** restarts it.

Firmware upgrades
*****************

``sysupgrade`` keeps the agent's configuration and certificates (agent 1.1.1
and later) but not the package itself. Reinstall it and the device reconnects
as the same device - no new onboarding::

    apk update && apk add controller-agent

Upgrading a device's firmware from the WebUI (with image caching, checksum
verification and the flash/reconnect safety net) is described on the
:ref:`Device Firmware Upgrade <usage_device_firmware_upgrade>` page.
