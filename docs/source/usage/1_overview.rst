.. _usage_overview:

.. |tech_stack| image:: ../_static/img/techstack.svg
   :class: wiki-img-xs

.. |webui_dashboard_1_dark| image:: ../_static/img/webui_dashboard_1_dark.webp
   :class: wiki-img-dark

.. |webui_dashboard_1_light| image:: ../_static/img/webui_dashboard_1_light.webp
   :class: wiki-img-light

.. |webui_dashboard_2_dark| image:: ../_static/img/webui_dashboard_2_dark.webp
   :class: wiki-img-dark

.. |webui_dashboard_2_light| image:: ../_static/img/webui_dashboard_2_light.webp
   :class: wiki-img-light

.. |webui_dashboard_3_dark| image:: ../_static/img/webui_dashboard_3_dark.webp
   :class: wiki-img-dark

.. |webui_dashboard_3_light| image:: ../_static/img/webui_dashboard_3_light.webp
   :class: wiki-img-light

.. |webui_device_list_dark| image:: ../_static/img/webui_device_list_dark.webp
   :class: wiki-img-dark

.. |webui_device_list_light| image:: ../_static/img/webui_device_list_light.webp
   :class: wiki-img-light

.. |webui_wireless_3_dark| image:: ../_static/img/webui_group_details_wireless_3_dark.webp
   :class: wiki-img-dark

.. |webui_wireless_3_light| image:: ../_static/img/webui_group_details_wireless_3_light.webp
   :class: wiki-img-light

.. |webui_users_dark| image:: ../_static/img/webui_users_dark.webp
   :class: wiki-img-dark

.. |webui_users_light| image:: ../_static/img/webui_users_light.webp
   :class: wiki-img-light

.. include:: ../_include/head.rst

============
1 - Overview
============

The controller manages OpenWRT devices from one server.

.. note::

  Currently this project is focused on controlling Wireless-AccessPoint devices.


* **Controller (server)**:

  A single `golang <https://go.dev/>`_ binary running the Restful API, the WebUI and an `embedded MQTT broker <https://github.com/mochi-mqtt/server>`_. Backed by SQLite or Postgres.

  The modern WebUI is built using `SvelteJS <https://svelte.dev/>`_, `TailwindCSS <http://tailwindcss.com/>`_ and `shadcn components <https://ui.shadcn.com/>`_.

* **Agent (device)**:

  A small & simple Lua service (``controller-agent``) on each managed device, that utilizes the `lua-eco <https://github.com/zhaojh329/lua-eco>`_ library.

|tech_stack|

----

WebUI Design
************

Here are some examples of how the Web-Userinterface looks like:

* Device List

    |webui_device_list_dark|

    |webui_device_list_light|

* Dashboard Device-Stati

    |webui_dashboard_3_dark|

    |webui_dashboard_3_light|

* Wireless Settings

    |webui_wireless_3_dark|

    |webui_wireless_3_light|

----

Overview
********

.. md-mermaid::

    graph LR
        subgraph Ctrl-Svc ["Controller Service"]
            Ctrl-Web["HTTPS API + WebUI"]
            Ctrl-MQTT["MQTT broker"]
            Ctrl-FW["Firmware Server"]
        end
        subgraph Devices ["Devices"]
            Device-Svc["controller-agent Service"]
            Device-Pkgmgr["Package Manager"]
        end
        Repo["APK-Repository (public by default, optional internal mirror)"]

        Admins["Admins"] -->|"HTTPS :8443"| Ctrl-Web
        Device-Svc -->|"MQTT mTLS :8883"| Ctrl-MQTT
        Device-Svc -->|"HTTPS :8445"| Ctrl-FW
        Device-Pkgmgr -->|"HTTPS"| Repo

* The **device-control communication** is done over the MQTT (publish/subscribe) protocol. 

* The MQTT-connection utilizes **mutual TLS authentication**.

  Both the client-device and server-service authenticate/validate each others TLS-certificate before allowing access.

  Each device has a unique client-certificate.

* Devices install the agent package from an **APK-repository**.

  * By default this is the project's **public repository** (served from GitHub, Codeberg or ``openwrt-controller.oxl.app``) - nothing to set up.

  * The client-side package-version has to be compatible with the server-side controller version.

  * For an offline/self-sustained setup you can self-host a **local mirror** instead - see
    :ref:`Local APK-Repository <usage_internal_apk_repo>`.

* For firmware-upgrades devices fetch their new images over HTTPS from a **Firmware server**.

----

Control Flow
============

* Devices **pull** their tasks and config-changes from the server.

* Devices **push** their heartbeat, stats and task-events to it.

* Management-Tasks, like config-update, firmware-upgrades and device-reboot, have multiple task-events defined.

  On each event the device reports-back its current task-status and results.

  Through this logic the status of the device is transparent to the controller-system and you as administrator/operator.

.. example:: Visualization
   :collapsible:

    .. md-mermaid::

        sequenceDiagram
            participant A as Admin
            participant C as Controller
            participant D as Device

            loop
                D->>C: heartbeat
            end
            A->>C: POST /api/devices/{id}/tasks
            C->>C: queue/publish to rx/task
            C-->>D: device pulls rx/task
            D->>D: execute task
            D->>C: device pushes tx/task_response
            A->>C: GET /api/tasks/{id}

----

Config Updates
**************

Config updates are one of the most critical tasks: the controller sends a set
of files (e.g. network, wireless) and the agent applies them without losing
the device. Every step is reported back, so progress is visible near-realtime.

* **Idempotency**: A device's config-files and services are only touched if its config has actually changed.

  Apply commands are only executed if the corresponding config has changed.

* **Apply commands**: Are the commands that make a changed file take effect. 

  Examples:

  * Network config: ``/etc/init.d/network restart``
  * Wireless config: ``wifi reload``
  * System config: ``/etc/init.d/system reload``
  * SSH config: ``/etc/init.d/dropbear restart``

* **Verification**: The agent verifies the practical function of new config after it was applied.

  If the verification fails, the config-files are rolled-back to its previous state.

  Examples:

  * Network config: Tests to ping the controller-host
  * Wireless config: Checks that all configured Wireless-SSID's are actively broadcasted

* **Rollback**: If the apply or verification fails, the config-files are rolled-back to its previous state.

* **Lock**: Only one config update runs at a time.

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

----

Firmware Upgrades
*****************

See: :ref:`Device Firmware Upgrades <usage_device_firmware_upgrade>`

----

Security
********

* **PKI & device auth**

  A self-signed root CA signs a sub-CA (both ECDSA/P-521), which signs
  one ECDSA/P-384 client certificate per device at onboarding; the broker
  only accepts devices presenting a valid certificate. Devices are
  authenticated at the TLS handshake, before any application logic runs.

* **Certificate revocation**

  Deleting a device permanently revokes its
  certificate; the check happens during the TLS handshake, so a revoked
  device cannot connect again.

* **Password hashing**

  User passwords, API tokens and device keys are
  stored only as Argon2 hashes, never in plain text.

* **WebUI sessions**

  Login sets a ``HttpOnly`` session cookie plus a CSRF
  cookie; every mutating request must present the matching ``X-CSRF-Token``
  header.

* **Content Security Policy**

  The WebUI is served with a strict same-origin CSP.

* **Access roles**

  An auth middleware enforces ``admin`` / ``read-write`` / ``read-only`` roles on every API/WebUI request.


Monitoring & statistics
***********************

The controller system pushes monitoring-tasks to all devices on a schedule (default: ``60s``).
The devices report-back their stats and they are recorded for the WebUI to query & visualize.

Some of the stats the system gathers:

* CPU load
* RAM load
* Disk usage
* Network throughput
* Connected wireless clients
* Wireless quality of connected clients

|webui_dashboard_1_dark|

|webui_dashboard_1_light|

|webui_dashboard_2_dark|

|webui_dashboard_2_light|

----

Users & API access
******************

* **Users**

  There is one ``admin`` user to start with.

  Further users can be created in the WebUI with a role of ``admin``, ``read-write`` or ``read-only``.

* **API tokens**

  Each user can create API-tokens for themselves.
  The API-tokens have the access-role of that user.
  They are usable as ``Authorization: Bearer <token>`` on the API for scripts and integrations.

|webui_users_dark|

|webui_users_light|

----

Further reading: `Design.md <https://github.com/O-X-L/openwrt-controller/blob/latest/Design.md>`_,
`Overview.md <https://github.com/O-X-L/openwrt-controller/blob/latest/Overview.md>`_
and `docs_dev/Client-Side.md <https://github.com/O-X-L/openwrt-controller/blob/latest/docs_dev/Client-Side.md>`_.
