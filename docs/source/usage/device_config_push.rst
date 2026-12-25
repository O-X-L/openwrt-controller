.. _usage_device_config_push:

.. include:: ../_include/head.rst

==================================
Device Configuration Push / Update
==================================

Config updates are one of the most critical tasks: the controller sends a set
of files (e.g. network, wireless) and the agent applies them without losing
the device.

Every step is reported back, so progress is visible near-realtime.

----

Overview
********

* **Idempotency**:

  A device's config-files and services are only touched if its config has actually changed.

  Apply commands are only executed if the corresponding config has changed.

* **Apply commands**:

  Are the commands that make a changed file take effect.

  Examples:

  * Network config: ``/etc/init.d/network restart``
  * Wireless config: ``wifi reload``
  * System config: ``/etc/init.d/system reload``
  * SSH config: ``/etc/init.d/dropbear restart``

* **Verification**:

  The agent verifies the practical function of new config after it was applied.

  If the verification fails, the config-files are rolled-back to its previous state.

  Examples:

  * Network config: Tests to ping the controller-host
  * Wireless config: Checks that all configured Wireless-SSID's are actively broadcasted

* **Rollback**:

  If the apply or verification fails, the config-files are rolled-back to its previous state.

* **Lock**:

  Only one config update runs at a time.

* **Pre-check**:

  The agent verifies the currently-running config once *before* applying anything.
  A failure there only adds a warning to the start-event (it does not block the update); the post-apply
  verification is what can trigger a rollback.

* **Atomic updates**:

  Changed files are written to a staging directory first and then moved into place,
  so a target file is never left half-written - even on a sudden power loss.

* **Recovery**:

  If the device reboots mid-update, the agent detects the leftover task on the next start
  and verifies/rolls back to the previous known-good config.

.. example:: Visualization
   :collapsible:

    .. md-mermaid::

        graph TD
          subgraph EVENTS ["Events (MQTT)"]
            EVENT-RCV["event: report received"]
            EVENT-START["event: report start"]
            EVENT-APPLY["event: report apply"]
            EVENT-END["event: report end"]
          end

          subgraph STEP1 ["Pre-Start"]
            RCV["received task"]
            PRE["pre-check: verify current config"]

            RCV -.-> EVENT-RCV
            RCV --> PRE
          end

          subgraph STEP2 ["Start"]
            START["start"]

            PRE --> START
            START -.-> EVENT-START
            START --> LOCK{"lock free?"}
            LOCK -.->|no: error=locked| EVENT-END
            LOCK -->|yes| DIFF{"any config changed?"}

            DIFF -.->|no: nothing changed| EVENT-END
            DIFF -->|yes| BACKUP["backup current config-files"]
          end

          subgraph STEP3 ["Update"]
            BACKUP["backup current config-files"]
            DEPLOY["update changed files"]
            APPLY["apply: reload only affected services"]
            ROLLBACK["rollback: restore + re-apply"]
            VERIFY["verify active device-status"]

            BACKUP --> DEPLOY
            DEPLOY --> APPLY
            DEPLOY -.-> EVENT-APPLY

            APPLY -->|fail| ROLLBACK
            APPLY -->|ok| VERIFY

            VERIFY -->|fail| ROLLBACK
            VERIFY -.->|ok: success| EVENT-END
            ROLLBACK -.->|fail: rolled-back| EVENT-END
          end

.. todo: add image of webui-screenshot of device-detail page showing config-update stati

----

Troubleshooting Issues
**********************

See: :ref:`Troubleshooting Guide <usage_troubleshooting>`

.. todo: add image of webui-screenshot of device-detail page showing validation-error
