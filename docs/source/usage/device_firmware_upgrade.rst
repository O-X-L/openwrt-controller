.. _usage_device_firmware_upgrade:

.. |webui_firmware_1_dark| image:: ../_static/img/webui_firmware_1_dark.webp
   :class: wiki-img-dark

.. |webui_firmware_2_dark| image:: ../_static/img/webui_firmware_2_dark.webp
   :class: wiki-img-dark

.. |webui_firmware_1_light| image:: ../_static/img/webui_firmware_1_light.webp
   :class: wiki-img-light

.. |webui_firmware_2_light| image:: ../_static/img/webui_firmware_2_light.webp
   :class: wiki-img-light


.. include:: ../_include/head.rst

=======================
Device Firmware Upgrade
=======================

The controller caches OpenWrt firmware images and pushes/serves them to devices from
itself. Every image is checksum-verified before it is dispatched, and the upgrade is only reported
``finished`` once the device comes back online on the target version.

----

Prerequisites
*************

* The device is **online**, **managed** and has a
  :ref:`supported hardware model <usage_device_onboarding>` linked (an
  unsupported model means the device is monitoring-only and cannot be upgraded
  from the controller).

* The **controller has internet access** to fetch the default image from ``downloads.openwrt.org``,
  or you upload a custom image yourself.

* The device has **enough free RAM** to hold the image in ``/tmp`` (tmpfs).

* The device requires access to its configured APK repositories:

  * To install the ``controller-agent`` dependencies from the official OpenWrt APK feeds.

    Note: You could theoretically pre-install these dependencies in custom firmware-images.

  * To install the ``controller-agent`` package itself from the project's **public apk repository** (GitHub, Codeberg or openwrt-controller.oxl.app).

    Note: You are able to setup an internal APK-repository mirror that contains the ``controller-agent`` package(s).
    See: :ref:`Local APK-Repository <usage_internal_apk_repo>`.

  Why: After the flash the agent package itself is reinstalled over the network.

----

Selecting an image
******************

Open the **Firmware** tab in the WebUI. It lists every cached image, its
checksum and its source. There are two ways to add one:

**Fetch from downloads.openwrt.org (default)**

The controller resolves the official sysupgrade image for a model + version
(using the model's ``FirmwarePlatform`` / ``FirmwareID`` from
``supported_device_models``), downloads it, verifies its sha256 against the
release's ``profiles.json`` and caches it.

**Upload a custom image**

Upload a sysupgrade image for a model (e.g. one you built yourself - see
`Building custom firmware images`_). The controller computes the sha256 on
upload and trusts it from then on.

Images are stored on the controller's data volume (``<data-root>/firmware/``)
and keyed per model. A dispatch always re-verifies the cached file against the
stored checksum; on mismatch the upgrade is refused and you are told to
re-fetch the image.

|webui_firmware_1_dark|

|webui_firmware_2_dark|

|webui_firmware_1_light|

|webui_firmware_2_light|

----

Triggering an upgrade
*********************

On the device page, the **Upgrade** button lists the images cached for that
model. Picking one dispatches a ``system_upgrade`` task to the device. The
button is only offered for devices that are managed, online and have a linked
model.

What happens
************

The agent runs a guarded sequence, reporting each step back over MQTT so
progress (and any refusal reason) is visible near-realtime:

0. **Keep.d config**

   To ensure the ``controller-agent`` does not have to be onboarded again after every firmware-upgrade
   it has all of its local config-files and required data (like certificates) listed in a ``/lib/upgrade/keep.d/controller-agent``
   which tells OpenWRT to transfer those files over.

1. **Pre-flight**

   The agent verifies that the configure APK repositories are reachable and it can find the ``controller-agent`` as installable package.
   It aborts the upgrade if that is not the case.

2. **Free RAM**

   Stop RAM-heavy services (``uhttpd``, ``wifi``) *before* the
   download, then confirm there is enough memory/``/tmp`` space for the new firmware-image.
   On refusal the services are started again.

3. **Download**

   Fetch the image from the controller over the dedicated
   firmware endpoint using a single-use token, trusting the controller's CA.

4. **Verify**

   After downloading the new firmware-image its sha256-hash is re-verified.

5. **Compatibility test**

   Before starting the actual upgrade/flash-process the image is validated via ``sysupgrade -T``.
   An incompatible image (or one whose config cannot be preserved) aborts the upgrade with the exact verdict.

6. **Flash & reboot**

   ``sysupgrade`` flashes the image (keeping config).

7. **Startup - reinstall**

   An init script (``controller-agent-reinstall``) reinstalls ``controller-agent`` from
   the apk repository; the device reconnects as the same device (no new onboarding).

8. **Verify**

   The controller compares the device's reported firmware version
   to the target and resolves the task ``finished`` or ``failed``.


.. example:: Visualization
   :collapsible:

    .. md-mermaid::

        sequenceDiagram
            participant A as Admin
            participant C as Controller
            participant D as Device

            A->>C: POST /api/devices/{id}/upgrade
            C->>C: verify cached image (sha256)
            C-->>D: rx/upgrade (single-use download token)
            D->>D: preflight: apk repo reachable
            D->>D: free RAM + /tmp space check
            D->>C: fetch image (GET /fwdl/{token})
            D->>D: sha256 verify
            D->>D: sysupgrade -T compatibility test
            D-->>C: event: apply (going down)
            D->>D: sysupgrade + reboot
            D->>D: firstboot: reinstall controller-agent
            D-->>C: reconnect + heartbeat (firmware version)
            C->>C: resolve task finished / failed / timed_out

Statuses
********

A firmware-upgrade task moves through:

``queued → dispatched → started → upgrading → finished | failed | timed_out``

* **upgrading** - the device reported it is flashing and going down. The task
  stays here across the disconnect until the device reconnects.

* **finished** - the device came back and reports the target firmware version.

* **failed** - the device came back but the version did not change (or the
  agent refused the upgrade earlier, with the reason shown in the task
  detail).

* **timed_out** - the device never reconnected within the upgrade task
  timeout (``OWC_UPGRADE_TASK_TIMEOUT_SEC``, default ``1200`` s - a
  firmware flash + reboot + firstboot reinstall legitimately takes longer
  than the generic ``OWC_TASK_TIMEOUT_SEC``).

The task-detail panel surfaces the granular step events (pre-flight, verify,
the ``sysupgrade -T`` verdict) and the refusal reason for a failed upgrade.

----

Config not keepable
*******************

A major image change that cannot keep the device's config is *detected and
refused* by ``sysupgrade -T`` before anything is flashed - there is no silent
brick. The exact verdict is shown in the task detail. Flashing such an image
with ``-n`` (wiping config) is deliberately out of scope; see
:ref:`Troubleshooting <usage_troubleshooting>` if you need to recover a device.

----

Building custom firmware images
*******************************

.. warning::

    Building and flashing a custom firmware image makes **you** responsible for
    the result - a misconfigured image can leave a device unreachable or
    bricked. Only do this if you know what you are doing.

    For most needs the `OpenWrt Firmware Selector <https://firmware-selector.openwrt.org/>`_
    is the safer choice: it builds the same kind of image in your browser
    without a local toolchain. Read the official
    `Image Builder <https://openwrt.org/docs/guide-user/additional-software/imagebuilder>`_
    documentation to understand what it does under the hood.

To build a custom image locally (e.g. to change the list of pre-installed
packages), you can use the ``scripts/build_firmware_image.sh`` script.

It basically works like the firmware-selector.

**Requirements:**

* Currently it only works for the models that are already configured in `supported_device_models <https://github.com/O-X-L/openwrt-controller/tree/latest/server/backend/internal/config/openwrt_models>`_! If the model is not in there it cannot be managed by the controller-system either way.

* You also need to have a containerization engine (like podman or docker) installed locally where you execute that script!


**Usage:**

* List the device-model options:

    .. code-block:: bash

        bash scripts/build_firmware_image.sh --list

* If you want to change the list of pre-installed packages we recommend you to search the device-model in the
  `OpenWrt Firmware Selector <https://firmware-selector.openwrt.org/>`_ and copy+paste the default-package-list for that device-model.
  You can then modify that list before supplying it to the build-script.

* Run it:

    .. code-block:: bash

        bash scripts/build_firmware_image.sh <model-id> --version <openwrt-target-version> --packages "pkg1 pkg2"

        # example:
        bash scripts/build_firmware_image.sh mikrotik_wap-ac --version 25.12.7 --packages "apk-mbedtls ath10k-firmware-qca4019-ct base-files ca-bundle ..."


You can also overlay files into the rootfs with ``--files <dir>``. Built images land in
``build/firmware/<model-id>/`` and can then be uploaded to the controller via
the WebUI and pushed to a device like any other image.

----

Troubleshooting
***************

**Device did not come back**

The reinstall hook logs to ``logread`` (tag ``controller-agent-reinstall``).
The most common cause is an unreachable apk repository at first boot - check
the repository URL and that the device can reach it. If the hook's retries are
exhausted, run ``apk update && apk add controller-agent`` manually.

**Refused: not enough RAM**

Free RAM (``wifi down`` / ``/etc/init.d/uhttpd stop``) or install a firmware
with fewer pre-installed packages - see
:ref:`Low-memory devices <usage_troubleshooting_low_mem>`.

**Refused: config cannot be preserved**

The image is a major change; flashing it would drop the config. Do not force
it from the controller - see the note under `Config not keepable`_.
