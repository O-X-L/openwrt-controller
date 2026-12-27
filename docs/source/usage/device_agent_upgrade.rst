.. _usage_device_agent_upgrade:

.. include:: ../_include/head.rst

====================
Device Agent Upgrade
====================

The device-side package ``controller-agent`` that makes a device manageable by the controller-system
is versioned independently of both the server-side controller and OpenWRT itself. This page
describes how its versions are tracked and pinned, and how a device is upgraded (or reinstalled) by hand.

----

Version tracking
****************

Every device reports its installed ``controller-agent`` package version in its
heartbeat. The controller stores it and classifies it against the line it expects, shown per device in the WebUI:

* **up-to-date** - on (or ahead of) the expected line.
* **update-available** - a patch release behind on the same line (e.g. ``1.3.4`` vs ``1.3.6``).
* **outdated** - a minor release behind (e.g. ``1.2.x`` vs ``1.3.x``).
* **very-old** - a major release (or more) behind.

The ``controller-agent-bootstrap`` package is reported the same way and its version + status are shown next to the
agent version in the WebUI. It has no compatibility line, so it is only ever **up-to-date** or **update-available**.

The compatibility line
**********************

A ``controller-agent`` release is ``major.minor.patch`` (e.g. ``1.3.6``). The
server-side controller-system only ever *expects* a ``major.minor`` **line**.
Like: ``1.3``, meaning "any ``1.3.x``" - so a patch hotfix is never flagged as outdated. The device records
this as an apk version constraint in ``/etc/apk/world``:

.. code-block:: text

    controller-agent~1.3

The ``~`` pin makes apk install the latest patch *within* the line and refuse a
jump to a different line, which could otherwise break the controller/agent
pairing.

The controller keeps that pin in sync automatically: a periodic job re-dispatches
an ``apk_pin`` task to any connected device whose recorded pin no longer matches
the expected line - so a device that was offline when the line changed is caught
as soon as it reconnects. The task only re-writes the ``/etc/apk/world`` entry;
it never runs an upgrade itself.

The bootstrap package
*********************

The upgrade hook lives in a small, separate package - ``controller-agent-bootstrap`` -
installed automatically as a dependency of ``controller-agent``.
Keeping it out of the agent package means removing, reinstalling or upgrading
``controller-agent`` never touches the thing that performs the upgrade:

* ``/etc/init.d/controller-agent-bootstrap``:

  The init script.

  Its normal ``start`` (at boot) re-installs the agent after a firmware upgrade.

  The on-demand ``upgrade`` action is the controller's entrypoint for upgrading an already-installed agent.

* ``/usr/sbin/controller-agent-bootstrap.sh``:

  The reinstall/upgrade script.

* ``/lib/upgrade/keep.d/controller-agent-bootstrap``:

  What ``sysupgrade`` keeps across a firmware upgrade (config, certs, repo key + feed, and the hook itself).

The bootstrap package is deliberately **not** version-pinned: its latest version is always safe to install.

----

Controller initiated
********************

On the device page the agent version and the core version are shown together
with their status.

The **Agent Upgrade** button dispatches an agent-upgrade task to the device.

And the collapsible **Packages** list offers an upgrade for any other installed package.

If the device's bootstrap package is behind or unknown, an agent upgrade chains the bootstrap-package
upgrade in first and only launches the agent upgrade once that succeeded - so
the entry point that stops and restarts the agent is itself the newest version.

The agent runs a guarded sequence, reporting each step back
over MQTT so progress is visible near-realtime:

.. todo: add image of webui-screenshot firmware-upgrade button & device-detail pre-stati

.. note::

   Make sure SSH access to the device is configured before you start
   (**Groups → Settings → SSH**). If the upgrade goes wrong, you need SSH to
   reach the device and fix it remotely.

1. **Received**:

   The agent acknowledges the task.

2. **Pre-upgrade verification**:

   The agent checks that the configured apk repository is reachable and that ``controller-agent`` is listed/installable
   (``apk update`` + ``apk list controller-agent``) - the same guarantee the
   first-boot reinstall depends on. A failure aborts before anything changes.

3. **Start**:

   The agent reports it is starting the upgrade.

4. **Upgrade**:

   The agent runs the bootstrap's on-demand upgrade action (``/etc/init.d/controller-agent-bootstrap upgrade``),
   which frees RAM, stops the agent, runs ``apk update && apk upgrade controller-agent`` and starts the
   agent again.

5. **End**:

   The agent reports the outcome once the upgrade finished.


.. example:: Visualization
   :collapsible:

    .. md-mermaid::

        sequenceDiagram
            participant A as Admin
            participant C as Controller
            participant D as Device

            A->>C: Agent Upgrade (WebUI)
            C->>C: check device online + no upgrade in flight
            C->>C: bootstrap upgrade if newer available
            C-->>D: agent-upgrade task (MQTT)
            D-->>C: event: received
            D->>D: pre-upgrade verification (apk reachable + package listed)
            D-->>C: event: start
            D->>D: /etc/init.d/controller-agent-bootstrap upgrade
            D->>D: apk update && apk upgrade controller-agent
            D-->>C: event: end (success)
            C->>C: resolve task finished / timed_out

Stati
*****

An agent-upgrade task moves through ``queued → dispatched → received → started →
finished`` on success. A failed upgrade - where the device never reports ``end`` -
resolves as ``timed_out`` once the task's timeout is reached.

.. todo: add image of webui-screenshot showing device-details of upgrade-task

----

Manually executed
*****************

If a device is behind, or the package is missing (e.g. a firmware upgrade wiped
it and the first-boot reinstall failed), run from the device shell:

.. code-block:: bash

    # upgrade an installed agent to the latest patch of its compatibility line
    apk update && apk upgrade controller-agent

    # ... or, if the package is missing, install it:
    apk update && apk add controller-agent

    # the bootstrap package has no pin - always safe to upgrade:
    apk update && apk upgrade controller-agent-bootstrap

The world-file pin still applies, so both land on the latest patch of the
compatibility line. To check what is installed and what the device is pinned to:

.. code-block:: bash

    apk list -I | grep controller-agent    # installed version(s)
    grep controller-agent /etc/apk/world   # the ~<compat> pin

The bootstrap logs to ``logread`` under the tag ``controller-agent-bootstrap``.

----

After a firmware upgrade
************************

A firmware upgrade drops the ``controller-agent`` package
(``sysupgrade`` only keeps the config and the keep.d list).
The bootstrap re-installs it on the first boot after the flash -
see :ref:`Device Firmware Upgrade <usage_device_firmware_upgrade>`.
