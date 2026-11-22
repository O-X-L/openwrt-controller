# End-to-End Tests

Exercises the **real** dev-stack (`dev/docker-compose.yml`) from outside, the
same way an admin and a device actually would: HTTPS for the API and real
mTLS for the device/MQTT path both go straight to the merged `api`
container (public HTTP API + embedded MQTT broker,
`internal/mqttservice.EmbeddedBroker` - one binary, one process, see
`docs_dev/backend.md`) - there's no reverse-proxy/haproxy component at
all. This is different from `server/backend/test/integration`, which drives
the Go `apiserver`/`mqttservice` packages in-process against a throwaway
SQLite/Postgres DB (the broker itself is embedded there too, over a
throwaway local TLS listener) - that suite is for fast iteration on the Go
code; this one is for "does the whole thing actually work, wiring included."

## Test cases

* `broadcast_task.sh` - the flow described in `Design.md`'s "Example Flow:
  Broadcasting a Task": onboard N devices, broadcast a `cpu-load
  status`-style task to all of them, and verify each one's result comes back
  through the full pipeline (the merged `api` container's embedded broker →
  its own API, backed by SQLite by default).
* `config_update.sh` - dispatches a config-update (`Design.md`'s
  "Config-Update" section) to a device and checks the happy path: the new
  file content is deployed and the verify command passes, so no rollback
  happens.
* `config_update_rollback.sh` - the same flow with a verify command that's
  rigged to always fail, checking the agent's automatic-rollback safety net
  actually restores the pre-update content. Config-update is called out in
  `Design.md` as "one of the most critical tasks", and a rollback that
  doesn't work is the way a bad config-update strands a real device - so
  this gets its own test case rather than just being a side note on the
  happy path.
* `cert_revocation.sh` - onboards a device, confirms it connects, then
  deletes its device via the API (`Roadmap.md`'s A3: revocation) and forces
  a fresh connection attempt against the same, now-revoked, cert. Checks
  both that the device never reconnects (no `Connected to broker as:` line)
  and that the broker's own log shows the TLS-level rejection
  (`internal/mqttservice`'s `VerifyPeerCertificate` hook) - not just that
  the device failed to connect for some other reason.
* `monitoring_stats.sh` - `Vision.md`'s "Gathering device-stats" flow:
  `internal/scheduler` dispatches each `internal/monitor.Tasks` entry
  (cpu-load, ram-usage, diskspace-usage-main, diskspace-usage-tmp,
  network-load) to the real agent on its own ticker, and this checks
  `GET /api/stats_device/{id}/last/{task}` eventually returns a parsed value for
  all five. Unlike every other test case here,
  it waits on the backend's own schedule rather than dispatching on demand -
  `scripts/dev/test_integration_e2e_device.sh` sets `OWC_MONITOR_INTERVAL_SECONDS=5`
  for the whole suite specifically so this doesn't mean waiting on the real
  60s production interval; the test itself sizes its timeout off whatever
  interval is actually configured (see its `STAT_TIMEOUT`), so it stays
  correct if you override that env var. (The Go integration suite's
  `TestEndToEndMonitoringScheduleAndStatsAPI` covers the same pipeline
  against a simulated agent and its own short synthetic interval, for even
  faster iteration; this one is the real-agent version.)

Each test case is independent: its own onboarded device(s), its own
trap-based teardown. None of them depend on another having run first or
leave state behind for the next one.

## Running

```bash
scripts/dev/test_e2e.sh
```

Requires `docker`, `curl`, and `jq`. Reuses the dev stack if it's already
running (via `docker compose ... up -d --build`, so it also rebuilds `api`
if the Go source changed); otherwise starts it.

Env vars:

* `DEVICE_COUNT` (default `2`) - how many devices to onboard and broadcast
  to.
* `ADMIN_PASSWORD` (default `dev-admin-password`) - the dev admin user's
  password (`dev/docker-compose.yml` seeds its hash via
  `OWC_INITIAL_ADMIN_PWD_HASH`); the script logs in with it and creates an
  API token for its `Authorization: Bearer` calls.
* `OWC_MONITOR_INTERVAL_SECONDS` (default `5`, set by
  `scripts/dev/test_integration_e2e_device.sh` itself) - how often
  `internal/scheduler` dispatches `internal/monitor.Tasks` in the stack
  this suite brings up; `monitoring_stats.sh` waits on it. Override it
  (e.g. back to `60`) if you specifically want to exercise the real
  production interval.

`scripts/dev/test_e2e.sh` is only a thin wrapper: it checks `docker`/`curl`/`jq`
are on `PATH`, brings up the dev-stack, builds the `test-device` image, then
runs every test case listed above in turn, reporting a failure for any of
them at the end rather than stopping at the first one. Each test case
assumes the stack/image already exist, so it's also runnable directly (e.g.
`test/e2e/config_update.sh`) - useful for iterating on one test case without
redoing the compose bring-up/build every time.

`test/e2e/utils.sh` is sourced by every test case (not run directly) and
holds what they all share: the `compose` helper, the API helpers
(`onboard_device`, `create_generic_task`, `create_config_update`, `get_task`,
...), and the device helpers (`provision_device`, `start_test_device`,
`wait_for_device_connected`, `wait_for_task`). Adding a new test case is
usually: write the device-agnostic flow using these helpers, add any new API
call utils.sh is missing, and list the new file in `scripts/dev/test_e2e.sh`'s
`TEST_CASES` array.

## The test device

`device/` containerizes the **real**
`client/package/controller-agent/controller-agent.lua` - not a
reimplementation of it. There's exactly one place the agent's logic lives;
duplicating it in a second, Go- or shell-based stand-in would just be
something else to keep in sync by hand.

The device image's build context is the repo root specifically so
`test/e2e/device/Dockerfile` can `COPY` `controller-agent.lua`, its modules
(`controller-agent-mqtt.lua`, `controller-agent-json.lua`)
straight from `client/package/controller-agent/files/usr/sbin/`. The image
also needs the agent's actual runtime dependencies - `lua-eco` (its Lua 5.4
interpreter, with the mqtt/ssl/ubus/uci/dns modules), `lua-cjson`, and a live
`ubusd` - which the Lua unit tests fake (MQTT and ubus) instead of talking to a
real broker. The base image is the apk-based rootfs of the OpenWrt release under
test (`OPENWRT_RELEASE`, default snapshot; built by
`client/test/build_openwrt_rootfs_image.sh` and passed in as `ROOTFS_IMAGE` by
`scripts/dev/test_integration_e2e_device.sh`) - not a generic Alpine/Debian image,
since `ubus`/`uci` are OpenWRT-specific and the agent must run on that
release's own lua-eco (25.12.x ships 3.x, the snapshot 4.x - CHANGELOG.md v0.0.43).

`test/e2e/device/entrypoint.sh` bridges the gap between how this harness
provisions a device (env vars, since that's what a shell script can act on
without a UCI toolchain of its own) and how the real agent expects to be
configured (a UCI file, `/etc/config/controller-agent`): it writes that file
from `AGENT_SERVER` / `AGENT_SERVER_PORT` / `AGENT_CONNECT_ID` /
`AGENT_CONNECT_KEY`, starts `ubusd` (the agent's `ubus.connect()` at startup
is fatal if it can't reach a running one - the `system.info` object it
optionally queries afterward is not, both call sites handle a nil result
fine, so nothing needs to actually be registered on the bus), and execs the
agent. Certs are mounted straight at `/etc/controller-agent/certs/{ca,client}.{crt,key}`,
the same path real onboarding writes them to. It also creates `/var/run`
before starting `ubusd` - real OpenWrt gets this from `procd`/`preinit` at
boot, which this container skips entirely.

`scripts/dev/test_e2e.sh` provisions one `test-device` container per device (via
`docker compose run`, not a static service in the compose file, since each
instance needs its own onboarded certs/credentials mounted in) on the same
`owrt_controller` network so it can reach `api:8883` (the merged container's
embedded broker) exactly like a real device would. A normal `onboard_device`
API call is all the provisioning a device needs - the embedded broker
authenticates directly against the devices table (`internal/mqttservice`'s
`OnConnectAuthenticate` hook), so there's no separate broker-side credential
step to work around here.
