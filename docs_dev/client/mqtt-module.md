# MQTT layer: `controller-agent-mqtt.lua`

The **only** file in the agent that talks to lua-eco (CHANGELOG.md v0.0.43). `controller-agent.lua` uses the small interface below
and never sees which lua-eco version it runs on. This document holds what used to be inline comments in
`client/package/controller-agent/files/usr/sbin/controller-agent-mqtt.lua` - moved here so the package shipped to every
device carries no commentary. See also [`agent.md`](agent.md).

## Why this module exists

OpenWrt 25.12.x ships lua-eco 3.x, newer feeds 4.x. They differ in API and in behavior, and libmosquitto's conveniences
(which the agent used before) exist in neither, so this module supplies them identically on every version. Each item
below was **observed**, not assumed - `scripts/dev/test_integration_device_network.sh` and
`scripts/dev/test_integration_device_tls.sh` re-check them against both versions.

| Problem | What the module does |
|---|---|
| **eco compat** - `eco` is a global in 3.x, a module in 4.x; `publish()` returns `false` (3.x) or `nil` (4.x) when it fails | `_load_eco()` tries the global first, then `require("eco")`; both falsy values are treated as failure |
| **addressing** - eco only takes IP addresses (a hostname makes it *throw*) | `host` may be an IP or a DNS name; resolved on **every** attempt (records change): A record first, then AAAA |
| **reconnect** - eco's `run()` just returns on any error | reconnect loop with backoff, then resubscribe |
| **offline queue** - `publish()` while offline queues nothing | QoS>0 messages are queued (bounded by count **and** bytes) and flushed after reconnect; *ephemeral* messages (heartbeats) are never queued |
| **delivery** - eco has no PUBACK event | both versions keep unacked QoS1 packets in `client.wait_for_puback`; the module watches it to know what was acked (`on_acked`) and re-queues what was still unacked when the link died (at-least-once) |
| **dead links** - eco 4.x re-arms its keepalive timer on every packet *sent*, so a client that publishes more often than its keepalive never pings and never notices a silently dead link | the module publishes its own QoS1 heartbeat and treats "oldest unacked QoS1 older than `ACK_TIMEOUT_SEC`" as a dead link |
| **stuck connects** - eco 4.x `ssl.connect()` can block forever against a peer that accepts TCP but never answers TLS, and cannot be aborted | a connect attempt older than `CONNECT_LIMIT_SEC` calls `on_stuck` (default: exit - procd respawns the agent) |
| **errors** - lua-eco may *raise* instead of returning an error | every long-running loop is guarded (see below) |

The controller **rejects any CONNECT carrying an LWT (Will)**, so none is ever sent.

### Trust model

lua-eco 3.x does **not** verify the server hostname (4.x does, given `server_name`) and exposes no peer-certificate API to
check it ourselves. This is acceptable only while the CA handed to devices issues nothing but the controller's server
certificate(s) - a PKI invariant. `scripts/dev/test_integration_device_tls.sh` pins the behavior of both
versions.

## Interface

```lua
local Mqtt = require("controller-agent-mqtt")
local m = Mqtt.new({
    host = "ctrl.example" | "192.0.2.1", port = 8883,
    ca = path, cert = path, key = path,
    client_id = id, username = id, password = key,
    server_name = nil,          -- default: host (SNI, and hostname verification on 4.x)
    keepalive = 30,             -- eco's own keepalive; the heartbeat below is what we rely on
    clean_session = true,
    heartbeat = { topic = t, interval = 10, payload = function() return str_or_nil end },
    on_message = function(topic, payload) end,
    on_connect = function() end,
    on_stuck = function() os.exit(1) end,
    log = function(msg) end,
    -- limit overrides (defaults are the named constants below):
    max_outbox_messages, max_outbox_bytes, ack_timeout_sec, connect_limit_sec,
}, deps)                        -- deps: tests inject fakes for eco/mqtt/dns/socket/now
m:subscribe(topic, qos)         -- remembered, re-applied after every reconnect
m:publish(topic, payload, qos, { ephemeral = bool, on_acked = fn })
    -- -> true, "sent" | "queued"   accepted: written, or queued for after reconnect
    -- -> false, reason             dropped: QoS0/ephemeral while offline, or too large
    -- on_acked() fires once the broker acknowledged it (QoS1), or right after the write (QoS0)
m:set_limits(max_msgs, max_bytes) -- new outbox limits (the agent's low-memory profile), trims the queue at once
m:start()                       -- spawns the connection / heartbeat / watchdog tasks
m:is_connected(), m:stats()
```

`deps` (`eco`, `mqtt`, `dns`, `socket`, `now`) is injectable: the unit tests run the module against a fake eco in virtual
time (`scripts/dev/test_unit_client_mqtt.sh`).

## Limits

Named variables on the module table (`M.<NAME>`), never magic numbers; the per-instance options override them.

| Constant | Value | Meaning |
|---|---|---|
| `MAX_OUTBOX_MESSAGES` | 200 | offline queue: the **oldest** message is dropped beyond this |
| `MAX_OUTBOX_BYTES` | 256 KiB | ... or beyond this many topic+payload bytes |
| `ACK_TIMEOUT_SEC` | 15 | oldest unacked QoS1 older than this = dead link |
| `CONNECT_LIMIT_SEC` | 30 | one connect attempt stuck longer than this = `on_stuck()` |
| `ACK_FALLBACK_SEC` | 5 | only if `client.wait_for_puback` is unavailable (see below) |
| `BACKOFF_SEC` | 1, 2, 4, 8, 16, 30 | reconnect waits; the 30 s step repeats; reset after a successful connect |

A single message larger than the whole byte budget is refused (`"too large"`).

Both outbox limits can be changed at runtime with `set_limits()`; lowering them drops the oldest queued messages right
away. The agent uses it for its low-memory profile (50 messages / 64 KiB).

Queue growth is not driven by time: only QoS>0, non-ephemeral messages are queued (heartbeats are dropped while
offline) and a disconnected device receives no new tasks, so only events of tasks already running at the disconnect
(<= 3 generic + 1 config) can queue. The byte budget exists because one such message can be large.

## Connecting

* An IP literal passes straight through; a name is resolved (A, then AAAA).
* `server_name` defaults to `host`: it is the SNI name and, on lua-eco 4.x, what the certificate is verified against.
* The reconnect loop never gives up; each failed attempt backs off per `BACKOFF_SEC`.
* `clean_session` defaults to true (Roadmap E17 may change that, hence the option).
* Subscriptions are remembered and re-applied on every connect; `subscribe()` while connected applies immediately.

## Offline queue and delivery tracking

`publish()` first tries to write on the current connection. If that fails: QoS0 and ephemeral messages are dropped (stale
heartbeats are useless later); anything else is queued and flushed, oldest first, on the next connect.

**Delivery tracking.** eco has no PUBACK event, but 3.x and 4.x both keep unacked QoS1 packets in
`client.wait_for_puback` (keyed by packet id; empty means everything acked). That is an eco *internal*, so it is
guarded: if it is missing, the module falls back to "acked after `ACK_FALLBACK_SEC`" - and logs that **once** - instead of
silently never confirming anything. Acks arrive in send order on one connection, so "N pending" means the oldest
(`#inflight - N`) were acked. (This ordering is true for one TCP stream to this broker; nothing verifies it.)

**On disconnect**, still-unacked QoS1 messages go back to the **front** of the queue (they were sent before anything
queued since); ephemeral ones are dropped. The queue limits apply to this re-queue as well.

## Liveness

Both timeouts exist because lua-eco cannot be trusted to notice a dead link on its own:

* **Ack timeout** - a per-connection watcher polls the in-flight list; when the oldest unacked message is older than
  `ACK_TIMEOUT_SEC`, the connection is closed and the reconnect loop takes over. The **heartbeat** (QoS1, ephemeral) is
  what makes this work while the agent is otherwise idle: its PUBACK is the signal, so an acked heartbeat keeps the link
  alive and an unacked one marks it dead. A client with no heartbeat configured logs
  `no heartbeat configured - dead-link detection relies on eco's keepalive (unreliable on eco 4.x)`.
* **Stuck-connect watchdog** - a separate task checks every 2 s whether one connect attempt has run longer than
  `CONNECT_LIMIT_SEC` (DNS included). eco 4.x cannot abort a blocked `ssl.connect()`, so the module gives up on the whole
  process via `on_stuck` (default `os.exit(1)`; procd respawns the agent after 5 s) and the agent's persisted
  end-events survive the restart.

The heartbeat sends one immediately after every (re)connect and then every `interval` seconds; a `nil` payload skips it.

## Error guarding

The module's loops run for the life of the process, each in its own coroutine. One uncaught error would end that
coroutine **silently** while the process keeps running - a dead reconnect loop, or a heartbeat that stopped, on a device
that then merely looks offline. `Client:guard(what, fn, ...)` runs a function under `pcall`, logs `"<what> failed: ..."`
and carries on. It wraps: the connection attempt (and, if it raised, the state is reset to "disconnected" and in-flight
messages are re-queued), the heartbeat callback, ack tracking, and the `on_stuck` callback.

## Tests

`client/test/test-controller-agent-mqtt.lua` (run by `scripts/dev/test_unit_client_mqtt.sh`) covers: both eco API shapes,
connect options, DNS vs IP, backoff and its reset, subscriptions, the offline queue and its limits, requeue order and
caps, ack tracking and its fallback, the ack-timeout and stuck-connect watchdogs, the heartbeat, and the error guards.
Against the real lua-eco 3.x and 4.x it is exercised by the network and TLS integration suites.
