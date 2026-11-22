.. _usage_device_onboarding:

.. include:: ../_include/head.rst

=====================
5 - Device Onboarding
=====================

Dependencies
************

* OpenWRT 25.12 or later (the ``apk`` package manager)
* Can reach the controller on ports (MQTT & APK-Repository as configured)
* A `supported device model <https://github.com/O-X-L/openwrt-controller/tree/latest/server/backend/internal/config/openwrt_models>`_
  to manage config — otherwise the device will be in monitoring-only mode

* The device has to have `enough free system-resources for the controller-agent <https://github.com/O-X-L/openwrt-controller/tree/latest/device_requirements.txt>`_:

  * Min. 1MB free diskspace (Recommended: 3MB)

  * Min. 8MB free RAM after OS-usage (Recommended: 16MB)

  * For low-resource wireless-access-point devices we recommend using/flashing an OpenWRT-firmware 
    :ref:`that does have fewer packages pre-installed <usage_troubleshooting_low_mem>`


The agent repository
********************

The onboarding command fetches the agent package from an apk repository. Two
ways to provide one:

* **Controller-hosted** (simplest) — build the package and signed repo index on
  the server with ``sudo scripts/build_agent_repo.sh``; it publishes to
  ``/var/www/openwrt_controller_repo/``, which the controller serves over
  HTTPS on port ``8444``. Set ``OWC_REPO_URL`` to
  ``https://<endpoint>:8444`` (e.g. in the env file) and restart the
  controller so onboarding commands point at it.

* **Self-hosted** — serve the same files from your own web server (nginx) and
  set ``OWC_REPO_URL`` to that URL.

The repository can be moved to a new domain later; already-onboarded devices
are updated with ``update_repo.sh`` (see ``docs_dev/Install.md``).

Onboarding
**********

Option 1 — automated (recommended)
    In the WebUI (**Devices → Add device**), copy the one-line onboarding
    command and paste it into the device shell. It installs the agent, writes
    the certificates/config and starts the service.

Option 2 — manual
    Build the ``.apk`` package, copy it and ``setup_local.sh`` to the device,
    then pipe the onboarding config blob into it, entering the passphrase when
    prompted.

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

Full details: `docs_dev/Install.md <https://github.com/O-X-L/openwrt-controller/blob/latest/docs_dev/Install.md>`_.
