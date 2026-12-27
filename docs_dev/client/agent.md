# Client agent: `controller-agent.lua`

The agent that runs on every managed OpenWrt device. This document holds what used to be inline comments in
`client/package/controller-agent/files/usr/sbin/controller-agent.lua`, `controller-agent-json.lua` and
`controller-agent-cleanup.sh` - they were moved here so the package that ships to every device carries no commentary.
For the MQTT layer see [`mqtt-module.md`](mqtt-module.md); for the overall design see [`../../Design.md`](../../Design.md).

The test suites guard the subtle spots named below (each section says which); when you touch the code, read the
matching section first.

## Files and where they install

| File | Installed at | Role |
|---|---|---|
| `controller-agent.lua` | `/usr/sbin/` | the agent's logic (this document) |
| `controller-agent-mqtt.lua` | `/usr/lib/lua/5.4/` | the only file that talks to lua-eco: MQTT/TLS, reconnect, offline queue, watchdogs |
| `controller-agent-json.lua` | `/usr/lib/lua/5.4/` | lua-cjson adapter (see [JSON](#json)) |
| `controller-agent-cleanup.sh` | `/usr/sbin/` | hourly cron safety net purging orphaned task files / config backups / staged files / a partial firmware image |

The agent runs as `eco /usr/sbin/controller-agent.lua` (the init script's procd command): lua-eco's own Lua 5.4
interpreter, **not** the system's Lua 5.1. The modules live where that interpreter looks for them by default, so no
`package.path` is set. The init script starts it under procd with `respawn 3600 5 0` - wait 5 s, retry forever - so a
crash or exit(1) brings it back.

## Execution model

lua-eco runs coroutines (`eco.run`) on one event loop. Anything that waits - a shell command, a ubus call, a sleep -
must happen inside such a coroutine and yields to the loop, so the heartbeat, the MQTT keepalive and other tasks keep
running meanwhile. Nothing in the agent may block the process: no `io.popen`, no `os.execute` (including
`os.execute("sleep")`). Shell commands go through `shell()` (housekeeping) or `run_command()` (user/server
commands), both built on `eco.sys.exec`. File-system housekeeping (config lock, directory listings, file age) uses
`eco.file` (`mkdir`, `dir`, `stat`) instead of forking `mkdir`/`ls`/`find`.

Consequences:

* Every function that waits must be called from a coroutine. The startup block and every task run inside `eco.run`;
  the unit tests wrap their whole body in one.
* Each task is its own coroutine, so tasks interleave while they wait.

## Startup and configuration

The startup block (`startup()`, bottom of the file) runs inside `eco.run` under `pcall`: any error prints
`Agent startup failed: ...` and exits with status 1, so procd's respawn (5 s, unlimited) restarts the agent instead of
leaving a crashed process behind. Missing credentials also exit 1.

It then tunes the Lua GC (see [Memory](#memory)), creates `TASK_DIR`, `BACKUP_DIR` and `STAGING_DIR` (mode 700, on the persistent
overlay), reads the UCI file, connects to ubus, builds the MQTT module and starts it.

UCI: `/etc/config/controller-agent`, section `main`.

| Option | Meaning |
|---|---|
| `server` | controller host: an IP **or** a DNS name (default `openwrt.internal`) |
| `server_port` | MQTT/TLS port (default 8883) |
| `connect_id` | the device identity, see below |
| `connect_key` | MQTT password |
| `max_output_bytes` | optional override of the task output limit (both [memory profiles](#low-memory-profile)) |
| `lowmem_enter_kb` / `lowmem_exit_kb` | optional overrides of the low-memory thresholds (16384 / 24576) |
| `debug` | `1`: log full task payloads and responses (default `0`), see [Logging](#logging) |

Gotchas in that block (the startup smoke test in `scripts/dev/test_unit_client_service.sh` covers both):

* `uci:get()` indexes by **package name** - the config *filename* `controller-agent` - not by the section *type*
  (`agent`) used inside the file.
* `x:get()` returns more than the value. Used as `tonumber(x:get(...))` the extra return value lands in `tonumber`'s
  `base` argument and raises. Hence the parentheses: `tonumber((x:get(...)))`. Do not "tidy" them away.

### Identity

`client_id` is the `connect_id` the server assigned at onboarding - never derived from hardware. It is the MQTT
username, the MQTT client id *and* the topic namespace (`openwrt/<connect_id>/...`), so it must be one consistent
value everywhere (see `Design.md`, "Device Identity"). Hardware identifiers such as MAC addresses are reported by a
dedicated task instead.

The module-level variables `mqtt`, `ubus_conn`, `client_id`, `max_task_output_bytes` are declared up front (and set by
`startup()` or injected by tests) so every function closes over them as upvalues instead of silently reading unset
globals.

## Limits (named constants)

| Constant | Value | Meaning |
|---|---|---|
| `COMMAND_TIMEOUT_SEC` | 1800 | max run time of one command (enforced by `run_command`) |
| `CONFIG_LOCK_TIMEOUT_MIN` | 60 | a config lock older than this is considered orphaned |
| `HEARTBEAT_INTERVAL_SEC` | 10 | heartbeat period |
| `MAX_CONCURRENT_GENERIC_TASKS` | 3 | devices are low-CPU/low-RAM; keep it small |
| `MAX_TASK_OUTPUT_BYTES` | 64 KiB | see [Output cap](#output-cap) |
| `SHELL_TIMEOUT_SEC` | 60 | housekeeping commands only, never user commands |
| `SHELL_MAX_OUTPUT_BYTES` | 64 KiB | their output is only ever small status text |
| `GC_PAUSE` / `GC_STEPMUL` | 100 / 400 | Lua GC tuning, see [Memory](#memory) |
| `GC_COLLECT_AFTER_BYTES` | 16 KiB | a task result above this triggers a full collect |
| `LOWMEM_ENTER_KB` / `LOWMEM_EXIT_KB` | 16384 / 24576 | low-memory profile thresholds, see [Memory](#memory) |
| `UPGRADE_IMAGE_PATH` | `/tmp/firmware-upgrade.bin` | where the firmware image is downloaded to before flashing |
| `RAM_SAFETY_MARGIN_KB` | 8192 | free-RAM headroom required above the image size before download (see [System upgrade](#system-upgrade-rxupgrade)) |
| `UPGRADE_PREFLIGHT_TIMEOUT_SEC` | 120 | the upgrade's apk-repo pre-flight may take this long |
| `LIMITS` | per profile | see [Low-memory profile](#low-memory-profile) |

The MQTT layer's limits are in [`mqtt-module.md`](mqtt-module.md#limits).

## Memory

Devices may have only ~10 MB of RAM free, so the agent keeps its Lua heap small:

* At startup `configure_gc()` sets the incremental collector to pause 100% (a cycle starts when the heap has doubled,
  instead of tripled with the default 200%) and step multiplier 400 (each cycle finishes sooner).
* `full_gc()` (`collectgarbage("collect")`) runs after every config update and after every generic task whose result is
  larger than `GC_COLLECT_AFTER_BYTES` - both leave large temporary strings (payload, output copies, JSON) behind that
  would otherwise wait for the next cycle.
* The heartbeat reports the process's `RssAnon` and the Lua heap, so the effect is visible per device (see
  [MQTT callbacks and heartbeat](#mqtt-callbacks-and-heartbeat)).

### Low-memory profile

Decided on the device on purpose: it has to react even when the connection to the server is fragile, which is exactly
when memory runs short. The whole decision is one function, `update_memory_state(avail_kb)`, called every
`MEMORY_CHECK_INTERVAL_SEC` (10 s) - also while offline - with `MemAvailable` from `/proc/meminfo` (no fork):

* `MemAvailable < lowmem_enter_kb` (default 16384) -> `low`
* `MemAvailable > lowmem_exit_kb` (default 24576) -> `normal`
* in between: unchanged - the gap is the hysteresis, no counters needed.

| Setting (`LIMITS[profile]`) | normal | low |
|---|---|---|
| concurrent generic tasks | 3 | 1 (the others wait in the pending queue) |
| task output limit | 64 KiB | 16 KiB |
| MQTT offline queue | 200 messages / 256 KiB | 50 messages / 64 KiB |
| full GC | after config updates + large results | after every task |

* The limits are read from `LIMITS[profile]` where they are used - nothing is "applied" or undone on a switch. The one
  exception is the MQTT outbox, which lives in the MQTT module: a switch calls `mqtt:set_limits()`, which trims the
  queue at once. Back to `normal`, waiting tasks start right away.
* A running task keeps the limits (output limit, GC) of the profile it started in.
* A `max_output_bytes` set in UCI wins in both profiles; `lowmem_enter_kb` / `lowmem_exit_kb` override the thresholds
  (e.g. to force the low profile for a test).
* Every switch is logged (`memory profile: low (MemAvailable=15000 kB)`) and the heartbeat carries `profile`, which the
  server stores as `low_profile` (0/1) in the `agent-memory` statistics.

## Helpers

* `shq(s)` - single-quotes a string for safe use in a shell command line.
* `exit_code(status)` - maps an `eco.sys` status (`{exited=true,status=N}` / `{signaled=true,status=N}`) to a shell-style
  code; death by signal is `128 + signal`.
* `new_tmp_path()` - a unique scratch path under `/tmp`. Replaces `mktemp`, which would be a subprocess per file.
* `list(t)` - returns `t`, or `nil` for an empty table: see [JSON](#json).
* `truncate_output(s)` - see [Output cap](#output-cap).

### `shell(cmd)` and the lua-eco 3.x exit-notification bug

`shell()` runs a short housekeeping command without blocking the event loop (stdout and stderr merged) and returns
`rc, output`.

Its output goes to a **file, not a pipe**, on purpose:

* lua-eco 3.x (OpenWrt 25.12.x) can lose a child's exit notification when the child's stdout is read **before**
  `wait()` (measured: about 15% of concurrent calls stalled until their timeout);
* the opposite order - `wait()` first - deadlocks as soon as the output exceeds the pipe buffer.

Waiting on a child that writes to a file has neither problem. Regression tests: "concurrent shell()" in
`client/test/test-controller-agent.lua` (verified to fail on 3.14 with the old pipe-based code) and the concurrent
config-update scheduler test.

## Running commands

`run_command(cmd)` runs the command as **one** process: `sh -c "exec >>OUT 2>&1<newline>CMD"` (ash `exec`s the last
simple command itself). The agent supervises it in a `p:wait(1)` loop **without blocking the event loop**, and kills it
with `SIGKILL` after `COMMAND_TIMEOUT_SEC`: exit code 124 and `[AGENT TIMEOUT: Command exceeded N seconds limit]`
appended to the output (after the output cap, so it is never cut off). Returns `output, rc, original_size`.

* The output goes to a file, not a pipe - see [`shell(cmd)`](#shellcmd-and-the-lua-eco-3x-exit-notification-bug).
* The **newline** (not `;`) after the redirect matters: `sh` parses a `-c` string line by line, so the redirect is in
  place before the command is parsed and even a syntax error lands in the output.
* On a timeout only the process itself is killed; children it started in the background survive (as before).
* lua-eco differences: the pid is `p:pid()` on 3.x and `p.pid` on 4.x (`process_pid`), the kill is `sys.kill(pid, 9)`
  on both.
* Any other exit code is reported as is, incl. 137 for a process killed by someone else (e.g. the OOM killer).

Until agent 1.1.0 a separate `controller-agent-cmd-wrapper.sh` (command + watchdog subshell + `sleep`) ran every
command - 4 processes per task instead of 1.

### Output cap

A command may print gigabytes, and on a device that is an OOM - in the agent's memory, and in `/tmp`, which is RAM too.

* **While the command runs** `run_command` checks the output file once per second. As soon as it is larger than the
  limit, the first `MAX_TASK_OUTPUT_BYTES + 1` bytes are read into memory **once**, and from then on the file is emptied
  whenever it exceeds the limit again (its size added to a counter). The command writes with `O_APPEND` (`>>`) and
  simply continues at the new end of the file - it is **not killed**, which matters for long, state-changing commands
  (e.g. `apk upgrade`) that `head -c` (SIGPIPE) or `ulimit -f` (SIGXFSZ) would abort halfway. `/tmp` holds at most
  about one second of output; `result_size` becomes approximate (bytes written between the check and the truncation).
* **After it ended** only the head is used - the file is never read beyond the limit, so a 5 MB output keeps 64 KiB in
  RAM. One byte more than the limit is
read so that `truncate_output` can see whether the cut lands in the middle of a UTF-8 character and, if so, back off
(up to 3 bytes) instead of splitting it. When cut:

* a generic task's response carries `truncated = true` and `result_size` (the original size in bytes);
* config command outputs travel in plain string arrays, so the cut is marked in the text itself:
  `[output truncated: N bytes total]`.

The limit can be overridden per device with the UCI option `max_output_bytes`.

## Generic tasks (`/rx/task`)

Payload `{id, task, triggers, persist}`. `triggers` defaults to `["end"]`; a `start` trigger sends an empty-result
start message first. With `persist`, a task file (`generic_<id>`) is written while the command runs and the end-event
is persisted (see [Persisted end-events](#persisted-end-events)). The task file is removed as soon as the command
finished - from then on the end-event file is what must survive.

A payload carrying `compat` (instead of `task`) is an **apk-pin** message, routed to `handle_apk_pin`: it rewrites the
device's apk version constraint (`controller-agent~<compat>` in `/etc/apk/world`, added if absent) via the pure
`rewrite_apk_world` helper - it never runs an apk upgrade.

## Config updates (`/rx/config`)

Payload `{id, files, apply, verify}` - `files` maps target path to full file content. The steps, each reported to the
controller so the user can follow them in near-real-time:

1. **Pre-check** - the running config is verified once before touching anything; a failure only adds the warning
   `Pre-update verification failed` to the `start` event.
2. **start** event.
3. **Lock** - at most one config update at a time: `mkdir /tmp/agent_config_lock` is atomic, exactly one caller gets
   rc 0. A lock older than `CONFIG_LOCK_TIMEOUT_MIN` is orphaned and cleaned up first. A rejected update sends an
   `end` event with `error = "Update locked: ..."`.
4. **Register** the task file (`config_<id>`), so a reboot mid-update can be recovered.
5. **Changed files** - each target's current content is compared in memory with its new content (already decoded from
   the payload - no hashing, no `/tmp` copy); unchanged files are skipped. If nothing changed, an `end` event is sent
   and the lock released. `changed_files` maps target path to new content.
6. **Backup and deploy** - changed targets are copied to `BACKUP_DIR` (flattened name, see below), then each new
   file is written to `STAGING_DIR` (`/etc/controller-agent/staging/`) and moved into place with `os.rename`
   (`install_file`): atomic, so a target is never half-written, even on a power loss. `STAGING_DIR` is on the same
   overlay as `/etc/config` but outside it (UCI would read a stray file inside it as its own package). A target on
   another filesystem (the rename fails) is written in place. New files get mode 644 through the default umask; a
   missing parent directory is created (`mkdir -p`, the only fork on this path). A target that does not exist yet gets an
   *empty* backup: restoring it leaves an empty file, which "erases" what the update created (without it a failed
   first update would leave its new file behind, and anything that acts on that file - e.g. the usteer apply command,
   which follows `/etc/config/usteer` - would keep acting on it during the rollback). An empty file is a valid, inert
   UCI config.
7. **apply** event, then the apply commands (stopping at the first failing one).
8. **Network stabilization pause** (5 s) - applying network config may briefly cut the device off.
9. **Verify** commands.
10. **Rollback** if apply or verify failed: backups are restored and the apply commands re-run, then another 5 s
    pause. `rollback_success` is `nil` (not attempted), `true` or `false`.
11. **end** event, then cleanup: backups, task file, lock.

The `end` event's `result_apply`, `result_verify` and `result_rollback` lists alternate command and output
(`execute_command_sequence`): each command is one entry, exactly as sent, and its output is the next entry with
every line prefixed by ` > ` - so a command and its output are visually distinguishable in the controller's task
detail. An empty output is an empty string (dropped from the display).

Backup names flatten the target path with `%`: `/etc/config/network` -> `%etc%config%network`. `%` cannot be used as a
`gsub` replacement string directly (it is gsub's escape character), so `get_backup_path` uses a replacement
*function*, whose return value is taken literally.

`verify_config`, `config_update_verify_rollback` and `config_update_cleanup` are declared before
`handle_config_update` and `handle_leftover_config_task` so both close over them as upvalues.

## System upgrade (`/rx/upgrade`)

Payload `{id, url, sha256, size_bytes, target_version, keep_config}`. This is
`handle_system_upgrade` - the firmware-upgrade task. The agent downloads the
image from the controller, verifies it, and runs `sysupgrade`; because
`sysupgrade` kills the agent, the task is not *finished* by the agent but by the
controller observing the device come back on the target firmware version (via
the heartbeat's `fw`, see
[MQTT callbacks and heartbeat](#mqtt-callbacks-and-heartbeat)).

The steps, each reported over `tx/upgrade_response` with an `event` so the
controller can track progress in near-realtime:

1. **`rcv`** and **`start`** events.
2. **Lock** - the same config lock as a config update, so an upgrade and a config
   update never run at once. A rejected upgrade sends an `apply` event with
   `error = "Update locked: ..."`.
3. **Pre-flight** (`preflight_repo_script`, bounded by
   `UPGRADE_PREFLIGHT_TIMEOUT_SEC`) - the firstboot reinstall (see
   [`setup.md`](setup.md) "Firmware upgrades") depends on the apk repo being
   reachable and `controller-agent` being installable, so this is proven *before*
   any flashing: `controller-agent.list` non-empty, `apk update` succeeds,
   `apk list controller-agent` lists the package. A failure aborts the upgrade
   (`preflight failed: ...`) without touching services or downloading.
4. **Free RAM first** - `stop_ram_heavy_services` runs *before* the download (and
   before the core upgrade - apk can be OOM-killed on a RAM-starved device): the
   image lands in `/tmp` (tmpfs), and a RAM-starved device can otherwise end up
   stuck needing a hard reboot. It delegates to the bootstrap package's shared
   helper (`controller-agent-bootstrap.sh free-ram` = `/etc/init.d/uhttpd stop;
   wifi down`), so the agent-upgrade and firmware-upgrade paths stop/restore the
   same service list in one place. This firmware path frees RAM *unconditionally*;
   the agent-upgrade path uses `free_ram_if_required` instead (gated on
   `MemAvailable` + the 1-min load average scaled by core count, see
   [`setup.md`](setup.md)).
5. **Core upgrade** - a best-effort `apk update && apk upgrade
   controller-agent-bootstrap` (its exit code is ignored), so the bootstrap that
   reinstalls the agent after the flash is itself current. `sysupgrade` only
   keeps `/etc/init.d/controller-agent-bootstrap` +
   `/usr/sbin/controller-agent-bootstrap.sh` (via `keep.d`) - the package itself
   is dropped - so a stale script would otherwise be the one performing the
   first-boot reinstall. This runs in the agent, *not* in the bootstrap script
   (upgrading that package removes its own running script and service).
6. **Pre-download RAM check** - `min(MemAvailable, /tmp free) ≥
   size_bytes/1024 + RAM_SAFETY_MARGIN_KB`, fail-closed (abort) when the number
   can't be read. `read_tmp_free_kb` parses `df -Pk /tmp` (the 4th column).
7. **Download** - `curl -fsSL --cacert /etc/controller-agent/certs/ca.crt -o
   /tmp/firmware-upgrade.bin <url>` (curl is a controller-agent package
   dependency; the device already trusts the controller's cert via its root CA).
8. **Verify** - `sha256sum` of the downloaded file is compared to the payload's
   `sha256` (busybox `sha256sum` - the same applet `/sbin/sysupgrade` itself
   uses). A mismatch aborts.
9. **Compatibility** - `sysupgrade -T <image>` (test mode, no flash) is reported
   as the `compat` event; a non-zero exit aborts with the `-T` output ("image
   incompatible or config cannot be preserved"). This is the "major image
   change" guard - config-keepable images only.
10. **Going down** - the `apply` event is persisted (`publish_end_event`) and a
    2 s sleep lets its QoS1 PUBACK out, then `sysupgrade <image>` runs (with `-n`
    only if the payload says `keep_config == false`; the happy path keeps config).
    Immediately before the flash the agent writes one line to the device system
    log (`logger -t controller-agent "firmware upgrade: flashing target version
    <version> (device will reboot)"`), so an imminent flash/reboot is visible in
    `logread -f` instead of looking like a spontaneous reboot.

Every abort (steps 3-10) removes the downloaded image, restores the stopped
services (`wifi up; /etc/init.d/uhttpd start`), releases the lock, and reports
an `apply` event with the reason, so a refused/failed upgrade never leaves the
AP degraded or a large image in `/tmp`. The persisted
`apply` end-event file lives under `TASK_DIR` and is deliberately *not* kept by
`keep.d` - the flash wipes it; delivery relies on the QoS1 publish landing
before the reboot.

## Recovery after a reboot or restart

On the first connect, and after every reconnect, leftover task files are processed. `check_system_reboot` treats an
`uptime` under 60 s as "the system just rebooted".

* **Generic task file** - after a reboot the end-event `System rebooted during task execution` is sent; without a
  reboot the file is just cleaned up.
* **Config task file** - skipped while a config lock exists (the update may still be running). Otherwise the stored
  payload is re-evaluated:
  * files not up to date -> `error: Config-update failed. Update-task finished but config-files are not up-to-date`;
  * up to date but no reboot -> `error: Config-update failed. Apply commands might have failed`;
  * up to date after a reboot -> verify, roll back if needed, report. **No apply commands run** in this path: the files
    were already applied before the reboot.
* An unreadable task file is cleaned up.

Task ids are kept as **strings** throughout (an all-digit id used to be converted to a number, which the backend's
string `id` field rejects).

## Persisted end-events

A task's final report is the one message that must not be lost, and the offline queue lives in RAM - it is gone when the
agent restarts (for example through the stuck-connect watchdog). So for tasks that asked for persistence (generic
`persist`, and **every** config update) the end-event is also written to `TASK_DIR/end_<kind>_<id>` (first line the
topic suffix, the rest the payload) and removed only when the broker acknowledged it (`on_acked`).

After an agent restart, leftover `end_*` files are re-sent once, after the first successful connect
(`replay_pending_end_events`) - at-least-once; the backend treats a repeated end as idempotent. Files created by *this*
process are skipped on replay (`pending_end_files`): the MQTT module already retries those itself. Unreadable files are
removed.

Non-persisted generic tasks write nothing (monitoring tasks would otherwise wear the flash).

## Task scheduler

Generic tasks run in bounded concurrency (`LIMITS[profile].concurrency`: `MAX_CONCURRENT_GENERIC_TASKS` = 3, 1 in the
[low-memory profile](#low-memory-profile); excess payloads wait in a FIFO and start as slots free up). Config updates are never run in parallel - `acquire_config_lock()` enforces that even if two are
dispatched back-to-back. Every task is its own coroutine under `pcall`, so one failing task cannot take the agent down.

## Logging

The agent's stdout/stderr go to syslog via procd (`logread`). The UCI option `debug` (read at startup, so change
it with `/etc/init.d/controller-agent restart`) decides how much of the task traffic is logged:

* **off** (default): one line per inbound message, `Received task on <topic>: id=<id> (<n> bytes)`, no payload. The
  id is read from the start of the raw payload without decoding it (the server always encodes `id` first); `id=?` if
  it is not there.
* **on**: the full inbound payload, and every outgoing response (generic `start`/`end`, all config events, replayed
  end-events) - logged in `mqtt_publish_wrapper`. Heartbeats are never logged.

**Warning:** with debug on, the log contains the full config files, including Wi-Fi keys and other secrets. Turn it on
only for troubleshooting and off again afterwards.

## MQTT callbacks and heartbeat

The callbacks the MQTT module invokes (`handle_mqtt_on_connect`, `handle_mqtt_on_message`) **must return quickly**: the
work is handed to new coroutines, never done inline on the connection's own coroutine, or packet processing (pings,
acks) would stall while a ubus call or shell command waits.

The heartbeat payload is built by the MQTT module's heartbeat task - QoS1, ephemeral, because its acknowledgement is the
module's dead-link signal:

| Field | Source |
|---|---|
| `type` | always `"heartbeat"` |
| `uptime`, `mem` | `ubus call system info` (`mem` in bytes, incl. `available`) |
| `v` | the controller-agent package version, read once at startup from `/usr/lib/controller-agent/version` (shipped by the package's Makefile); left out when unreadable |
| `bv` | the controller-agent-bootstrap package version, read once at startup from `/usr/lib/controller-agent-bootstrap/version` (shipped by the bootstrap package's Makefile); left out when unreadable |
| `fw` | the OpenWrt release (`release.version`), read once at startup from `ubus call system board`; left out when unreadable. The controller uses it to confirm a firmware upgrade ~seconds after reconnect instead of waiting for the hourly hardware-model task |
| `mem_rss_anon_kb` | `RssAnon` of the agent's own process, read from `/proc/self/status` (no fork); left out if unreadable |
| `mem_lua_kb` | the Lua heap, `collectgarbage("count")` rounded |
| `profile` | `normal` / `low`, see [Low-memory profile](#low-memory-profile) |

The server stores the two agent values (with `mem.available`) as `agent-memory` statistics, at most one row per device
per 60 s; older agents without these fields simply get no rows.

## JSON

`controller-agent-json.lua` is a thin wrapper around **lua-cjson**, the standard JSON library for Lua 5.4 (`luci.jsonc`,
which the agent used on Lua 5.1, cannot be loaded there). Nothing is implemented beyond adapting two behaviors of cjson
that the agent's code relied on jsonc for:

* **`decode`** - cjson raises on invalid input (jsonc returned nil) and parses JSON `null` into a truthy sentinel
  (jsonc: nil), so `data.triggers or {"end"}` would pick up the sentinel. `decode()` returns `nil, error` on bad input
  and removes nulls (a null object member is simply absent; null array elements are dropped).
* **`encode`** - plain `cjson.encode`. One quirk: an **empty Lua table is encoded as `{}`** (jsonc: `[]`), because Lua
  cannot tell an empty list from an empty object. The agent therefore leaves empty lists **out** of its messages
  (`list(t)` returns `nil` for an empty table). An absent list reads as empty everywhere; a `{}` where a list is
  expected does not. (Checked: nothing in backend or frontend reads these fields as typed arrays.) Numbers keep cjson's
  14 significant digits - fine for sizes, exit codes and uptimes.

Other libraries were rejected: `dkjson` 2.5 hangs when encoding large numbers on Lua 5.4 and prints `5.0` for integral
floats (which the backend's integer fields reject).

The tests (`client/test/test-controller-agent-json.lua`) pin the cjson quirks down, so a cjson change that alters the
wire format fails loudly.

## Cleanup script

`controller-agent-cleanup.sh` is the hourly safety-net cron (installed by the package's `postinst` - see
`client/package/controller-agent/Makefile`). Under normal operation the agent removes everything itself at the end of
every task (`unregister_task`/`cleanup_config_backups`); the cron only ever has anything to do when that path was never
reached - a crash, `kill -9` or power loss. It removes, by age:

* **task files** (`/etc/controller-agent/tasks`, `TASK_MAX_AGE_MIN`, default 1440 = 1 day) - a real task never takes
  anywhere near that long (`COMMAND_TIMEOUT_SEC` = 1800 s/30 min max, `CONFIG_LOCK_TIMEOUT_MIN` = 60 min for a stuck
  config lock), so anything older is orphaned.
* **staged files** (`/etc/controller-agent/staging`, `STAGING_MAX_AGE_MIN`, default 60 min) - a staged file only exists
  between its write and its rename (moments), so one older than this was left by an interrupted config-update.
* **a partial firmware image** (`UPGRADE_IMAGE_PATH`, `FIRMWARE_IMAGE_MAX_AGE_MIN`, default 60 min) - a download is
  bounded by the server's 10-minute upgrade timeout, so an older image can only be a partial download left by an
  interrupted run (the agent removes it on any normal abort).

**Config backups** are handled separately (`BACKUP_COUNT_THRESHOLD` = 30, `BACKUP_MAX_AGE_FROM_NEWEST_MIN` = 30): purge
only once backups have piled up past a normal single batch, and even then only files clearly older than the most recent
backup - not a fixed "keep the last N" count. `backup_changed_files()` backs up every changed file of one config-update
together, so a healthy (in-progress or just-finished) batch's files all land within moments of each other; a gap bigger
than the window from the newest file means those older ones are leftovers from a previous, never-cleaned-up run.

The newest backup's age is computed in whole minutes (`find -mmin`'s own granularity) and **deliberately not** via
`stat`: real-device testing found this image's busybox `stat` doesn't yield a usable mtime through `-c '%Y'` (either the
flag or the applet is missing), which used to make `cleanup_config_backups()` silently no-op forever. `find -mmin` is
already relied on elsewhere in the script and confirmed working, so `newest_backup_age_min()` uses only that: a binary
search over minute-thresholds (~14 `find` calls to cover a full week) for the smallest N where "younger than N minutes"
has a match, rather than one `stat`/`date` read per file.

All thresholds and paths are env-overridable (`TASK_DIR`, `BACKUP_DIR`, `STAGING_DIR`, `UPGRADE_IMAGE_PATH`,
`TASK_MAX_AGE_MIN`, ...) so the unit test can use short, real elapsed-time windows instead of fabricating file
timestamps.

## Test hooks

Everything between `-- BEGIN TEST-ONLY` and `-- END TEST-ONLY` is removed from the published apk package by
`scripts/dev/util_strip_test_hooks.sh` (called from `scripts/build_device_package.sh`); the unit tests run against the file
unstripped. Keep the marker pairs balanced and un-nested - the strip script fails otherwise, and fails if no block was
found at all (a silent no-op would ship the hooks).

The block distinguishes "run directly by the eco interpreter" from "loaded via `require()`" using the chunk's own
varargs `...`, not `arg[0]`: `arg[0]` always names the top-level script being run (when required from a test, the
*test runner's* file name), so matching it against this file's name is unreliable in either direction. `require()` always
binds `...` to the module name (truthy); running the file directly without arguments - as the init script and
`test/e2e/device/entrypoint.sh` do - leaves `...` empty. When required, the block returns the internals for unit-testing
and skips the startup code below it. The `_set_*_for_testing` functions are the injection points for the MQTT client,
ubus connection, client id and output limit, which only exist after startup; `_set_full_gc_for_testing` replaces the
full collect so tests can count it, `_set_debug_for_testing` toggles debug logging.

## Tests

| Suite | Script |
|---|---|
| agent + JSON, under real lua-eco 3.x and 4.x, plus the startup smoke test | `scripts/dev/test_unit_client_service.sh` |
| the MQTT module (fake eco, virtual time) | `scripts/dev/test_unit_client_mqtt.sh` |
| the cleanup script | `scripts/dev/test_unit_client_cleanup.sh` |
| the bootstrap (reinstall + upgrade) script | `scripts/dev/test_unit_client_reinstall.sh` |
| firmware upgrade (device) | `scripts/dev/test_integration_device_upgrade.sh` |
| network failures, TLS server authentication | `scripts/dev/test_integration_device_network.sh`, `scripts/dev/test_integration_device_tls.sh` |
| end to end | `scripts/dev/test_integration_e2e_device.sh` |

See [`../Testing.md`](../Testing.md).
