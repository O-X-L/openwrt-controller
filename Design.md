# OpenWRT Controller

We want to create a controller server-system that can manage OpenWRT devices.

The OpenWRT-Devices should PULL their instructions/tasks from the server-system.

They should PUSH their stats to the server-system.

We want to use encrypted MQTT as exchange-protocol between server and client. (with PKI and client-cert-auth)

## Client-Side

The client-side logic should be kept very simple. As few hardcoded commands as possible. The agent should not have to be upgraded when the controller is - only new features should be blocked.

The client-service is written in Lua and runs on lua-eco's own Lua 5.4 interpreter (`eco /usr/sbin/controller-agent.lua`), not on the system's Lua 5.1: lua-eco provides MQTT with TLS through mbedTLS (instead of libmosquitto + OpenSSL, ~6.3 MiB less on the device), ubus/uci/DNS bindings and an event loop on which every task is a coroutine. The version differences of lua-eco across OpenWrt releases (25.12.x ships 3.x, newer feeds 4.x) are hidden in a single file, `controller-agent-mqtt.lua`; see `docs_dev/client/` for the design notes of the agent, that module and the onboarding script. All functions have to be unit-tested! We also want to have a container that can be used for integration-tests - the integration tests run against each supported OpenWrt release (see `docs_dev/Testing.md`).

The client-side setup consists of a apk-package that:

* Installs a service (/etc/init.d/controller-agent)
* Installs a service-script (/usr/sbin/controller-agent.lua) and its modules (/usr/lib/lua/5.4/controller-agent-mqtt.lua, controller-agent-json.lua)
* Installs an hourly cleanup-script (/usr/sbin/controller-agent-cleanup.sh)
* Adds a generic default-config file (/etc/config/controller-agent)

The actual entity-specific agent-configuration is setup by a single "onboarding" command from the user:

* The user creates a new entity inside the server-UI
* The user can copy&paste the command with its included base64-encoded config
* The command handles this setup-tasks:

  * Adds our your internal apk-repository URL to the system
  * Installs the controller-agent package
  * Decrypts the config (it is encrypted with the onboarding passphrase, to protect it in transit) - without OpenSSL on the device
  * Creates the entity-specific config-file & client-certificates & ca-certificate
  * Starts the agent-service

### Device Identity

Devices are identified end-to-end by the `connect_id` assigned by the server at onboarding time - not by hardware (MAC address):

* Certificate CN, MQTT username/password, MQTT Client ID and the MQTT topic namespace (`openwrt/<connect_id>/...`) all use the same `connect_id`.
* This keeps identity stable across NIC/interface renames and hardware swaps, and keeps the broker ACL (`openwrt/%u/...`) consistent with the topics the agent actually uses.
* MQTT brokers disconnect any existing session when a second client connects with the same Client ID - this gives us duplicate-onboarding protection "for free": a mistakenly-duplicated onboarding command causes a visible reconnect-thrashing loop instead of silent topic collisions.

Hardware identifiers (MAC addresses, etc.) are collected via a dedicated task instead of the heartbeat.

### Tasks

The client service receives tasks & commands from the controller.

There are different categories of messages that are handled differently by the client. Example:

* handle_config_update
* handle_generic_task
* handle_system_upgrade: downloads a firmware image from the controller (a
  dedicated device-facing HTTPS listener), verifies its sha256, runs
  `sysupgrade -T` to check compatibility/config-keepability, then flashes it
  (logging one line to the device system log first). Because `sysupgrade` kills
  the agent, the task is *not* finished by the agent but by the controller
  observing the device reconnect with a *changed* `fw` version (the agent reads
  `fw` once at startup, so a change proves the reboot happened): `finished` on
  the target version, `failed` otherwise. The image is cached on the controller
  (firmware-selector fetch or operator upload) and pushed to the device via a
  single-use download token.
* handle_reboot: implemented as a generic task running `reboot` (`POST /api/devices/{id}/reboot`); whether it worked is judged from the heartbeat uptime

The client also sends a heartbeat-status to the server every few seconds. See: mqtt_heartbeat_loop

#### Task Concurrency

* Task execution must never block the agent's main loop (heartbeat + MQTT keepalive).
* Generic tasks may run concurrently, up to a small limit (devices are low-CPU/low-RAM).
* Low-memory profile: below a MemAvailable threshold the agent itself lowers its limits (1 task at a time, smaller output and offline queue) - decided on the device because the connection may be fragile exactly then. See `docs_dev/client/agent.md` ("Low-memory profile").
* Config-updates are never run in parallel.

#### Config-Update

Updating the agent-system settings will be one of the most critical tasks.

Thus the agent is handling it in multiple steps. After every step the agent reports its status to the controller so the user is able to follow it in near-realtime.

The system-status (network connectivity) is also checked before and after the config-change (after it was applied) so we ensure the device is not "lost". If the check fails afterwards the config is rolled-back to the previous state.


----

## Server-Side

The server-stack should be go-lang in the backend and svelteJS for the WebUI.

See this repo for an example: /workspace/server/example/ (https://github.com/O-X-L/example-go-http-authentication-system)

The authentication can be kept simple for now as we are in the design-/conception-phase.

All functions have to be unit-tested!

----

## Example Flow: Broadcasting a Task

The controller is a single process/binary (`cmd/controller`): the HTTP API
and the MQTT broker it embeds (`internal/mqttservice.EmbeddedBroker`) run
together, and the API hands a task straight to the broker with a direct Go
call - not a network hop of any kind.

This used to be two separate processes (a stateless HTTP API and a
separate MQTT-service holding the broker connection), talking over an
internal HTTP call: MQTT needs a single, long-lived, always-connected
session per identity, which sat awkwardly on a stateless HTTP API you'd
otherwise want to scale to many instances. Once the broker itself became
something this project embeds directly (rather than a separate mosquitto
process to hold a connection to), that argument for a second process
disappeared - so did the process boundary. The trade-off worth being
explicit about: since the broker is a stateful singleton now living inside
the same binary as the API, that binary itself isn't horizontally scaled
to multiple instances behind a load balancer the way a pure stateless HTTP
API would be - "single binary, single execution" is the explicit goal this
serves.

Below: the admin broadcasts a "cpu-load status" task to every connected
device. Each device is independent from here on - it pulls its own task via
its own topic subscription, runs it, and reports back on its own schedule.

```mermaid
sequenceDiagram
    actor Admin
    participant Ctrl as Controller (API + embedded broker)
    participant D1 as Device 1
    participant D2 as Device 2

    Note over Admin,D2: 1. Server broadcasts a "cpu-load status" task to all devices

    loop for each onboarded device
        Admin->>Ctrl: POST /api/devices/{id}/tasks (cpu-load)
        Ctrl->>Ctrl: store task (status=queued), publish to openwrt/{connect_id}/rx/task
        Ctrl-->>Admin: 201/202 task_id
    end

    Note over Ctrl,D2: 2. Devices pull their new task (subscribed to their own rx/task topic)

    par Device 1
        Ctrl-->>D1: openwrt/{connect_id_1}/rx/task
        Note over D1: 3. Device executes the task
        D1->>D1: run cpu-load check
        Note over D1,Ctrl: 4. Device returns the task output
        D1->>Ctrl: publish openwrt/{connect_id_1}/tx/task_response
    and Device 2
        Ctrl-->>D2: openwrt/{connect_id_2}/rx/task
        D2->>D2: run cpu-load check
        D2->>Ctrl: publish openwrt/{connect_id_2}/tx/task_response
    end

    Ctrl->>Ctrl: update task status=finished, store output

    Admin->>Ctrl: GET /api/tasks/{task_id}
    Ctrl-->>Admin: status=finished, output=...
```

Note the asymmetry this makes visible: the server never pushes to a device
directly - it publishes to a topic and waits. "Broadcast" here just means the
server loops over every onboarded device's task creation; delivery itself is
still each device pulling from its own topic on its own connection, exactly
like a single-device task would work.
