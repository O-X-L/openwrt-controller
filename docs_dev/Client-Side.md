# Client-Side: how the `controller-agent` works

A summary of the logic running on every managed OpenWrt device. It describes the **current** state;Full details: [`client/agent.md`](client/agent.md) (agent),
[`client/mqtt-module.md`](client/mqtt-module.md) (MQTT layer), [`client/setup.md`](client/setup.md)
(onboarding), [`Design.md`](../Design.md) ("Client-Side").

**Design rule:** the agent is kept as simple as possible. It runs what the server sends, reports what happened, and
protects the device (timeouts, output caps, rollback). Decisions, lists, history and fleet context belong to the
server.

## At a glance

* **Runtime:** Lua 5.4 on lua-eco (`eco /usr/sbin/controller-agent.lua`), one event loop with coroutines, started and
  respawned by procd. Requires OpenWrt 25.12+ (apk); lua-eco 3.x (25.12.x) and 4.x (snapshot) are both supported.
* **Identity:** the server-assigned `connect_id` - MQTT username, client id and topic namespace. Never the MAC.
* **Connection:** MQTT over mutual TLS to the controller (port 8883), client certificate per device.
* **Pull model:** the device connects out; the server never connects in. The agent only reacts to messages on its two
  inbound topics and sends heartbeats.
* **Three task kinds:** generic tasks (one shell command), config updates (files + apply + verify +
  rollback) and firmware upgrades (download an image, verify, `sysupgrade -T`, flash).
* **State that must survive a restart** lives on the persistent overlay (`/etc/controller-agent/`), scratch files in
  `/tmp`.

| Topic (`openwrt/<connect_id>/...`) | Direction | Content |
|---|---|---|
| `rx/task` | server -> device | generic task `{id, task, triggers, persist}` |
| `rx/config` | server -> device | config update `{id, files, apply, verify}` |
| `rx/upgrade` | server -> device | firmware upgrade `{id, url, sha256, size_bytes, target_version, keep_config}` |
| `tx/task_response` | device -> server | generic task events (`start`, `end`) |
| `tx/config_response` | device -> server | config update events (`rcv`, `start`, `apply`, `end`) |
| `tx/upgrade_response` | device -> server | firmware-upgrade events (`rcv`, `start`, `preflight`, `download`, `verify`, `compat`, `apply`) |
| `tx/heartbeat` | device -> server | every 10 s: `uptime`, `mem`, `v` (agent version), `fw` (firmware version), the agent's own memory |

## Files on the device

| Path | Role |
|---|---|
| `/usr/sbin/controller-agent.lua` | the agent's logic |
| `/usr/lib/lua/5.4/controller-agent-mqtt.lua` | the only file that talks to lua-eco: MQTT/TLS, reconnect, offline queue, watchdogs |
| `/usr/lib/lua/5.4/controller-agent-json.lua` | thin lua-cjson adapter |
| `/usr/sbin/controller-agent-cleanup.sh` | hourly cron safety net for orphaned task files and backups |
| `/etc/config/controller-agent` | UCI: `server`, `server_port`, `connect_id`, `connect_key`, `max_output_bytes`, `debug`, `lowmem_enter_kb`, `lowmem_exit_kb` |
| `/etc/controller-agent/certs/` | `ca.crt`, `client.crt`, `client.key` |
| `/etc/controller-agent/tasks/` | task files and persisted end-events (survive a reboot) |
| `/etc/controller-agent/config_backup/` | backups of files a config update replaces |
| `/etc/controller-agent/staging/` | new config files between write and atomic rename |
| `/lib/upgrade/keep.d/controller-agent-bootstrap` | shipped by the `controller-agent-bootstrap` package (a dependency): makes `sysupgrade` keep the UCI config, `/etc/controller-agent/certs/`, the apk repo key + list, the bootstrap init script, its `/etc/rc.d/` enabled-state symlink and the reinstall script (the package itself is not kept; `/etc/apk/world` and `/etc/ssl/certs/ca-certificates.crt` are deliberately *not* kept - the former's stale kernel/base-files pins would break `apk add`, the latter would freeze the system CA bundle and break the official feeds once upstream CAs rotate) |
| `/etc/init.d/controller-agent-bootstrap` | the bootstrap init script (kept across `sysupgrade`, `START=98`) that - once the network is up - re-injects a self-hosted repo's CA (`/etc/controller-agent/certs/repo.ca.crt`) into the fresh system CA bundle, then runs `apk add controller-agent` (latest) to bring the agent back. `start` is the stable entry point the controller uses for agent upgrades; `boot` delegates to it |
| `/etc/rc.d/S98controller-agent-bootstrap` | the bootstrap init script's enabled-state symlink, kept across `sysupgrade` so the script still runs on the first boot after the flash |
| `/usr/sbin/controller-agent-bootstrap.sh` | the reinstall script itself, owned by `controller-agent-bootstrap` so removing/reinstalling/upgrading the agent never touches it |

## Lifecycle

1. **Onboarding** (once): one command from the WebUI downloads `setup.sh`, installs the agent via apk, decrypts the
   device's config blob (passphrase, no OpenSSL) and writes certs + UCI, then starts the agent.
2. **Startup:** tune the Lua GC, create the task/backup directories, read UCI, connect to ubus, start the MQTT module. Any startup
   error exits with status 1 and procd restarts the agent after 5 s.
3. **Connected:** subscribe to `rx/task` and `rx/config`, send a heartbeat, recover leftover tasks, re-send persisted
   end-events.
4. **Running:** each incoming message is handed to its own coroutine; heartbeats continue every 10 s.
5. **Disconnected:** QoS1 events are queued in RAM and sent after the reconnect; heartbeats are dropped.

<details>
<summary><b>Execution model</b> - one event loop, nothing may block</summary>

* lua-eco runs coroutines on a single event loop. Anything that waits (shell command, ubus call, sleep) yields to the
  loop, so heartbeat, keepalive and other tasks keep running.
* Forbidden: `io.popen`, `os.execute` - they would block the whole process.
* Shell commands go through `shell()` (short housekeeping commands, 60 s timeout) or `run_command()` (task
  commands, 1800 s timeout), both built on `eco.sys.exec`. Lock, directory listings and file ages use `eco.file`
  (no `mkdir`/`ls`/`find` processes).
* Command output always goes to a **file, not a pipe**: lua-eco 3.x can lose a child's exit notification when a pipe
  is read before `wait()`.
* MQTT callbacks return immediately and spawn a coroutine for the actual work; every task runs under `pcall`, so one
  failing task cannot take the agent down.

</details>

<details>
<summary><b>Generic tasks</b> (<code>rx/task</code>) - run one command, report the result</summary>

* Payload `{id, task, triggers, persist}`; `triggers` defaults to `["end"]`.
* **Concurrency:** at most 3 generic tasks at a time (1 in the low-memory profile); further ones wait in a FIFO and
  start as slots free up.
* **Run:** one `sh -c` process per command, output to a file in `/tmp`; the agent watches it once per second and
  kills it after 1800 s (exit code 124 + `[AGENT TIMEOUT ...]` marker).
* **Output cap:** only the first `max_output_bytes` (default 64 KiB) of the output are kept, cut UTF-8-safe; the
  response then carries `truncated = true` and `result_size`. While the command runs, its output file in `/tmp` is
  emptied every second once it exceeds the cap (the command keeps running), so a huge output never fills the RAM.
* **Events:** optional `start` event, then `end` with `result`, `rc` (and `truncated`/`result_size`).
* **Persist** (e.g. reboot): a task file `generic_<id>` exists while the command runs, and the end-event is persisted
  until the broker acknowledged it.
* Monitoring tasks (CPU load, RAM, disk, network, IPs, Wi-Fi clients, hardware model, ...) are ordinary generic tasks
  the server schedules; the agent does not know them as anything special.

</details>

<details>
<summary><b>Config updates</b> (<code>rx/config</code>) - deploy files, apply, verify, roll back</summary>

Payload `{id, files, apply, verify}`; `files` maps target path to full file content. Steps, each reported to the
server:

1. **rcv** event (received).
2. **Pre-check:** run the verify commands against the current config; a failure only adds a warning.
3. **start** event.
4. **Lock:** `mkdir /tmp/agent_config_lock` (atomic) - only one config update at a time; a lock older than 60 min is
   treated as orphaned. A locked-out update gets `end` with `error: "Update locked: ..."`.
5. **Register** a task file `config_<id>` (for recovery after a reboot mid-update).
6. **Changed files:** each target is compared in memory with its new content; unchanged files are skipped.
   Nothing changed -> `end`, done.
7. **Backup + deploy:** changed targets are copied to `config_backup/` (path flattened with `%`, e.g.
   `%etc%config%network`), then each new file is written to `staging/` and moved into place with an atomic rename
   (mode 644). A new target gets an empty backup, so a rollback "erases" it.
8. **apply** event, then the apply commands (stop at the first failure).
9. **5 s pause** for the network to settle, then the **verify** commands.
10. **Rollback** if apply or verify failed: restore the backups, re-run the apply commands, pause 5 s.
    `rollback_success` = `nil` (not needed) / `true` / `false`.
11. **end** event (always persisted), then cleanup: backups, task file, lock.

Command results in the `end` event alternate command and output (output lines prefixed with ` > `).

</details>

<details>
<summary><b>Firmware upgrade</b> (<code>rx/upgrade</code>) - download, verify, flash</summary>

Payload `{id, url, sha256, size_bytes, target_version, keep_config}`. Steps, each reported to the server as a
`tx/upgrade_response` event:

1. **rcv** / **start** events.
2. **Lock** (same `/tmp/agent_config_lock` as config updates) - only one config update or upgrade at a time.
3. **Pre-flight** (`apk update` + `apk list controller-agent`): prove the apk repo is reachable and the package is
   installable, because the first-boot reinstall after the flash depends on it. Fails -> abort.
4. **Free RAM first:** `uhttpd stop` + `wifi down` *before* the download, then check `min(MemAvailable, /tmp free) >=
   image size + 8 MiB`. Too low -> abort and restart the stopped services.
5. **Download** the image with `curl --cacert .../ca.crt` (the controller's dedicated HTTPS listener), **verify** its
   `sha256`.
6. **Compatibility** `sysupgrade -T` (no flash) - an incompatible / config-not-keepable image aborts with the `-T`
   output as the reason.
7. **Going down:** persist the `apply` event, then `sysupgrade` (keep-config; `-n` only if `keep_config=false`).

The agent does **not** finish the task itself - `sysupgrade` kills it. The server flips the task to `finished` once
the device reconnects and reports the target version in its heartbeat (`fw`), to `failed` if it comes back on a
different version, or to `timed_out` after the upgrade timeout (20 minutes by default, `OWC_UPGRADE_TASK_TIMEOUT_SEC`).
The `apply` end-event file is not kept across the flash (the
`keep.d` list excludes `/etc/controller-agent/tasks/`), so delivery of "going down" relies on its QoS1 publish before
the reboot.

After the flash, the bootstrap init script `/etc/init.d/controller-agent-bootstrap` (kept via `keep.d`, `START=98`,
after the network) runs `apk update && apk add controller-agent` (latest - no compat pin; the controller re-pins the
compatibility line afterwards via its apk-pin task) - the kept UCI config + certs make it reconnect as the same
device. The bootstrap init script is kept **with** its `/etc/rc.d/` enabled-state symlink (so it still runs on the first
boot after the flash); a `uci-defaults` hook would not work — it runs in `preinit`, before the network is up, and
`default_postinst` deletes `/etc/uci-defaults/` scripts at package-install time anyway.

</details>

<details>
<summary><b>Recovery after a reboot or agent restart</b></summary>

Runs after the first connect and after every reconnect. "Just rebooted" means `uptime < 60 s`.

* **Leftover generic task file:** after a reboot -> `end` with `System rebooted during task execution`; otherwise just
  cleaned up.
* **Leftover config task file** (skipped while a config lock exists):
  * files not up to date -> `end` with `error: Config-update failed. Update-task finished but config-files are not
    up-to-date`
  * up to date, no reboot -> `error: Config-update failed. Apply commands might have failed`
  * up to date after a reboot -> run verify, roll back if needed, report (apply commands are **not** re-run)
* **Persisted end-events** (`tasks/end_<kind>_<id>`) are re-sent once after the first connect and deleted when the
  broker acknowledges them (at-least-once; the server treats a repeated `end` as idempotent).

</details>

<details>
<summary><b>MQTT layer</b> - reconnect, offline queue, dead-link detection</summary>

* Hides the differences between lua-eco 3.x and 4.x behind one small interface (`new`, `subscribe`, `publish`,
  `start`).
* **Host:** IP or DNS name, resolved on every attempt (A, then AAAA).
* **Reconnect:** forever, backoff 1/2/4/8/16/30 s; subscriptions are re-applied on every connect. `clean_session` is
  on, so messages sent while the device is offline are lost (the server marks those tasks `timed_out`).
* **Offline queue:** QoS1 events are queued in RAM (max 200 messages / 256 KiB, oldest dropped first) and flushed after
  the reconnect. Heartbeats are never queued.
* **Delivery tracking:** unacked QoS1 messages are watched; on a disconnect they go back to the front of the queue
  (at-least-once). `on_acked` lets the agent delete persisted end-events.
* **Dead link:** the heartbeat is QoS1; if the oldest unacked message is older than 15 s, the connection is closed and
  re-established (eco's own keepalive is unreliable on 4.x).
* **Stuck connect:** a connect attempt hanging longer than 30 s (eco 4.x cannot abort a blocked TLS handshake) exits the
  process; procd restarts it and the persisted end-events survive.
* No Last Will is ever sent (the controller rejects it).
* TLS trust: lua-eco 3.x does not verify the server hostname, so the device CA must only ever issue the controller's
  server certificate(s).

</details>

<details>
<summary><b>Heartbeat</b></summary>

* Every 10 s and right after every (re)connect: `{type: "heartbeat", uptime, mem, v, fw, mem_rss_anon_kb, mem_lua_kb,
  profile}`.
  `uptime`/`mem` come from `ubus call system info`; the agent's own memory is read without a fork (`RssAnon` from
  `/proc/self/status`, the Lua heap from `collectgarbage("count")`); `v` is the controller-agent package version, read
  once at startup from `/usr/lib/controller-agent/version`; `fw` is the OpenWrt release (`ubus call system board`'s
  `release.version`), read once at startup - the server uses it to confirm a firmware upgrade within seconds of
  reconnect instead of waiting for the hourly hardware-model task.
* QoS1 but ephemeral (never queued): its acknowledgement is the MQTT layer's dead-link signal.
* The server uses it for the online state, the uptime history, the device's memory and the `agent-memory` statistics
  (one row per device per 60 s, for charts), and stores `v` as the device's agent version (shown in the device list,
  detail page and CSV export).

</details>

<details>
<summary><b>Limits</b> (named constants)</summary>

| Constant | Value |
|---|---|
| `COMMAND_TIMEOUT_SEC` | 1800 |
| `CONFIG_LOCK_TIMEOUT_MIN` | 60 |
| `HEARTBEAT_INTERVAL_SEC` | 10 |
| `MAX_CONCURRENT_GENERIC_TASKS` | 3 |
| `MAX_TASK_OUTPUT_BYTES` | 64 KiB (UCI `max_output_bytes` overrides) |
| `SHELL_TIMEOUT_SEC` / `SHELL_MAX_OUTPUT_BYTES` | 60 / 64 KiB (housekeeping only) |
| MQTT outbox | 200 messages / 256 KiB |
| MQTT ack timeout / connect limit | 15 s / 30 s |
| `GC_PAUSE` / `GC_STEPMUL` | 100 / 400 (Lua GC) |
| `GC_COLLECT_AFTER_BYTES` | 16 KiB |

</details>

<details>
<summary><b>Memory</b> - small Lua heap</summary>

* At startup the incremental GC is tuned to pause 100% / step multiplier 400: a cycle starts when the heap has doubled
  (default: tripled) and finishes sooner.
* A full collect runs after every config update and after every task result larger than 16 KiB, freeing their large
  temporary strings right away.
* **Low-memory profile**, checked every 10 s (also offline) from `MemAvailable`: below 16 MB -> `low`, above 24 MB ->
  `normal`, in between unchanged. `low` means 1 task at a time (instead of 3), a 16 KiB output limit (instead of 64),
  a 50 message / 64 KiB offline queue (instead of 200 / 256 KiB) and a full collect after every task. Running tasks
  keep their limits; UCI `max_output_bytes` wins in both profiles; `lowmem_enter_kb` / `lowmem_exit_kb` override the
  thresholds. The heartbeat reports `profile`.

</details>

<details>
<summary><b>Housekeeping</b> - hourly cleanup cron</summary>

`controller-agent-cleanup.sh` is a safety net for files an interrupted run left behind (crash, `kill -9`, power loss):

* task files older than 1 day are removed, staged files older than 60 min too;
* config backups are purged only once more than 30 pile up, and then only those clearly older (30 min) than the
  newest backup.

</details>

<details>
<summary><b>Logging</b> - short by default, full payloads only with <code>debug</code></summary>

* Default: one line per inbound message - `Received task on <topic>: id=<id> (<n> bytes)`, no payload.
* UCI `option debug 1` (needs an agent restart): the full inbound payloads and every outgoing response (not the
  heartbeats). **The log then contains config files incl. Wi-Fi keys** - only for troubleshooting.

</details>

<details>
<summary><b>JSON quirks</b></summary>

* `decode` returns `nil, error` on invalid input and drops JSON `null`s (cjson would raise / return a truthy sentinel).
* `encode` turns an empty Lua table into `{}`, so the agent leaves empty lists **out** of its messages instead.

</details>

<details>
<summary><b>Tests</b></summary>

| Suite | Script |
|---|---|
| agent + JSON under real lua-eco 3.x and 4.x, startup smoke test | `scripts/dev/test_unit_client_service.sh` |
| MQTT module (fake eco, virtual time) | `scripts/dev/test_unit_client_mqtt.sh` |
| cleanup script | `scripts/dev/test_unit_client_cleanup.sh` |
| reinstall script | `scripts/dev/test_unit_client_reinstall.sh` |
| firmware upgrade (device) | `scripts/dev/test_integration_device_upgrade.sh` |
| network failures, TLS | `scripts/dev/test_integration_device_network.sh`, `scripts/dev/test_integration_device_tls.sh` |
| onboarding | `scripts/dev/test_integration_device_decrypt.sh`, `scripts/dev/test_integration_device_setup.sh` |
| end to end | `scripts/dev/test_integration_e2e_device.sh` |

See [`Testing.md`](Testing.md).

</details>
