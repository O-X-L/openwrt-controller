# Controller Backend

Minimal Go backend for the OpenWRT Controller described in the root
[Design.md](../Design.md). One binary:

* **`cmd/controller`** - runs the whole server-side stack in a single
  process: the public HTTP API (entity onboarding, task/config dispatch,
  status lookups) and the embedded MQTT broker
  (`internal/mqttservice.EmbeddedBroker`, built on
  `github.com/mochi-mqtt/server/v2`) together. The broker authenticates/
  ACL-scopes devices directly against the devices table and subscribes to
  every device's `tx/*` topics; the API's task/config handlers hand a
  payload straight to the broker in-process (`mqttservice.LocalPublisher`) -
  there's no HTTP hop or second process/container involved anymore. Can be
  run directly (`go run ./cmd/controller`) or containerized (`Dockerfile`).

## Architecture notes

* **Device identity & PKI**: the root of trust is an external PKI - the
  service never generates its own root. It's handed an intermediate sub-CA
  (cert + key, ECDSA/P-521 - chosen over Ed25519 for broader client-cert
  support on embedded TLS stacks, and over RSA for smaller keys/faster
  signing; leaf certs use P-384) via `OWC_CA_CERT_PATH` / `OWC_CA_KEY_PATH`, defaulting to
  `/data/pki/subca.{crt,key}` - produced by `cmd/devcerts` (run via
  `scripts/dev/init_dev.sh`), the same `internal/pki.Bootstrap` the controller
  runs at startup. The dev stack
  mounts the top-level `dev/certs/subca.crt` there, which may be a
  root+sub-CA chain bundle (also used as-is by the embedded broker's
  `ClientCAs` pool, see below) -
  `internal/pki.LoadCA` picks out whichever cert in it matches the key, so
  it doesn't need a separate single-cert file. If it's missing entirely,
  that's a provisioning error, not something the service papers over by
  fabricating a substitute root. Onboarding a new entity (`POST /api/devices`)
  uses this sub-CA to dynamically sign a fresh client-certificate (CN =
  `connect_id`, see Design.md's "Device Identity" section) and persists the
  issued cert+key to disk as `<sub-CA dir>/clients/<connect_id>.{crt,key}`
  (`internal/pki.WriteClientCert` - so `/data/pki/clients/<connect_id>.{crt,key}`
  in the dev stack). The device itself is handed something different as its
  own trust anchor, though: `OWC_ROOT_CA_CERT` (the *root*, not the sub-CA) -
  a device only ever verifies the *server's* TLS cert (the embedded
  broker's, signed directly by the root), never another device's, so
  handing it the sub-CA instead would leave it unable to verify the broker
  at all. Onboarding then returns the full copy-paste command described in
  Design.md's "Client-Side" section.
* **There's no reverse-proxy/haproxy component at all - the `api`
  container is the direct public entrypoint for both the HTTPS API and
  the embedded MQTT broker.** The broker's own listener (`OWC_MQTT_LISTENER`,
  default `0.0.0.0:8883`) terminates device mTLS directly, using the same
  `OWC_TLS_CERT`/`OWC_TLS_KEY` server cert as the API's own HTTPS listener
  (root-CA-signed - one
  cert for both listeners, since they're the same process on the same
  hostname now). `OWC_CA_CERT_PATH` (the same sub-CA `internal/pki` signs
  device certs with) is the `ClientCAs` pool a connecting device's client
  cert is verified against. Device identity is
  then bound at the MQTT level too: username/password
  (`connect_id`/`connect_key`) is checked directly against the devices
  table's `connect_key_hash` by `internal/mqttservice`'s
  `OnConnectAuthenticate` hook - there is no separate broker-side
  credential store to provision at all. Per-device topic ACL
  (`OnACLCheck`) restricts each device to its own `openwrt/<connect_id>/
  {rx,tx}/#` namespace; the backend's own publish/subscribe calls use the
  broker's in-process "inline client" API instead of a real connection, so
  they bypass this ACL entirely (no more privileged static broker-user).
* **Storage: SQLite by default, Postgres as an explicit opt-in** (see
  `Vision.md`'s "start with sqlite, optionally switch to psql"). Both are
  served by the exact same GORM-mediated store code
  (`internal/db/store_entity.go`/`store_task.go`) - only the dialector
  differs, selected via `OWC_DB_DRIVER` (`sqlite`, the default, reading/
  writing `OWC_SQLITE_PATH`; or `postgres`, using the existing
  `OWC_PSQL_*`/`internal/config.GetPSQLConnection` wiring, verified against
  `OWC_ROOT_CA_CERT` when `OWC_PSQL_SSLMODE=verify-full`). The domain types
  in `internal/types` double as the GORM models directly (see their gorm
  struct tags) rather than a separate mapping layer.
* **Task lifecycle**: `POST /api/devices/{id}/tasks` (generic) and
  `POST /api/devices/{id}/config` (config-update) each generate a `task_id`,
  store a `queued` row, then publish it straight to the embedded broker
  in-process (`mqttservice.LocalPublisher`). If that fails, the task stays
  `queued` (not lost) and the response says so (`202` instead of `201`).
  Every `tx/task_response` / `tx/config_response` message updates the
  task's status and appends to its event log (`GET /api/tasks/{task_id}`).
* **Firmware upgrades** (`POST /api/devices/{id}/upgrade`, kind
  `system_upgrade`, topic `rx/upgrade`): the operator picks a cached firmware
  image (the WebUI's Firmware tab, or the `internal/firmwareimage` registry
  fed by `POST /api/firmware-images/fetch` / `/upload`). The handler re-verifies
  the cached file's sha256, issues a single-use download token, and publishes
  `{url, sha256, size_bytes, target_version, keep_config}` to the device. The
  device downloads the image from the controller, verifies it, runs
  `sysupgrade -T` and flashes it; the task transitions `queued → dispatched →
  received → started → upgrading`, and - because `sysupgrade` kills the agent -
  is *finished* by `mqttservice` only once the device reconnects and its
  heartbeat reports a *changed* `fw` (the agent reads `fw` once at startup, so a
  change proves the reboot happened): `finished` on the target version, `failed`
  on any other, or `timed_out` after the upgrade-specific timeout sweep
  (`OWC_UPGRADE_TASK_TIMEOUT_SEC`, default 20 minutes). A heartbeat still
  carrying the pre-upgrade version while the device is flashing does not resolve
  the task. The download is served on a dedicated,
  device-facing HTTPS listener (`OWC_FIRMWARE_LISTENER`, default `0.0.0.0:8445`)
  that serves nothing but the tokenized `GET /fwdl/{token}`, so
  devices never touch the admin API/WebUI.
* **Device monitoring** (Vision.md's "Gathering device-stats"):
  `internal/scheduler.Scheduler` dispatches every `internal/monitor.Tasks`
  entry (`cpu-load` -> `cat /proc/loadavg`, `ram-usage` -> `cat /proc/meminfo
  | head -n 5`, `diskspace-usage-main` -> `df -P /`, `diskspace-usage-tmp` ->
  `df -P /tmp` - `/tmp` gets its own type rather than being folded into
  `diskspace-usage-main` since it's normally its own tmpfs mount on OpenWRT,
  independent of "/" -, `network-load` -> `cat /proc/net/dev`, whose raw
  per-interface cumulative counters are turned into a bytes/sec **rate gauge**
  server-side: `mqttservice.recordNetworkLoad` diffs each device's sample
  against its previous one (an in-memory baseline), sums only the interfaces
  the device's model configures (`OpenWRTModel.NICs` - not VLAN sub-interfaces,
  bridges or Wi-Fi), and stores `rx_bytes_per_sec`, `tx_bytes_per_sec` plus
  packet/error rates, loopback excluded) to every onboarded device that's
  currently connected (`mqttservice.Publisher.IsDeviceConnected`, checked
  against the embedded broker's own client registry) as an ordinary
  `handle_generic_task`, on one shared interval for
  all five (default 60s, overridable via `OWC_MONITOR_INTERVAL_SEC` - a
  single global knob for tooling like the e2e suite to run against a much
  shorter interval, not yet a real per-task/per-deployment setting - see
  Roadmap.md's E15). The dispatched task row is
  tagged with its monitor type; once the device's `tx/task_response`
  arrives, `mqttservice.HandleTaskResponse` recognizes that tag, parses the
  raw command output via `internal/monitor.Parse` into structured JSON, and
  stores it as a `stats` row. `GET /api/stats_device/{id}/last/{task}` (optional
  `?n=` query param, default 10, capped at 500) returns the last N recorded
  values for one device, most-recent first - the non-aggregated half of
  Vision.md's stats API (the aggregated/grouped half is Roadmap.md's B9,
  not built yet). Broadcasts to *every* entity rather than per-group, since
  Roadmap.md's B5 groups don't exist yet either.
  One stat type is not a monitoring-task: `agent-memory`
  (`monitor.HeartbeatStatTypes`) comes from the agent's heartbeat
  (`mqttservice.recordAgentMemory`, at most one row per device per 60s, a
  profile/intake change immediately) and is queried and rolled up like the
  others (`monitor.StatTypes`).
* **Background maintenance jobs**: `internal/cleanup.Runner` runs generic,
  independently-ticking `Job`s against the database - `internal/cleanup.
  NewStatsRetentionJob` hourly purges `stats` rows older than
  `OWC_STATS_RETENTION_HOURS` (default `1440`, i.e. 60 days - stats are
  meant to be kept as history), and `internal/cleanup.NewTaskRetentionJob`
  hourly purges `tasks` rows on two schedules: monitoring tasks older than
  `OWC_TASK_MONITOR_RETENTION_HOURS` (default `2` hours) and management tasks
  (config updates, ad-hoc commands, reboots) older than
  `OWC_TASK_RETENTION_HOURS` (default `168`, i.e. 7 days) - a monitoring
  task's actual outcome lives on in `stats` independently, so only its
  delivery record is dropped, while a management task's history is worth
  keeping to look back on. Both started alongside the scheduler in
  `cmd/controller/main.go`.
  Kept generic on purpose so a future maintenance job (e.g. pruning
  long-expired revoked-certificate records) is just another `Job` passed to
  `cleanup.New`, not a new mechanism.
* **DB-backed users, API tokens + sessions** guard both the public API and
  the WebUI (Roadmap.md's D12/F2/F3): a `User` row carries a role
  (`admin` / `read-write` / `read-only`) and an Argon2-hashed `PasswordHash`
  (same convention as a device's `connect_key_hash`), plus hashed
  `APIToken` rows and browser `Session` rows. The very first "admin" user is
  seeded from `OWC_INITIAL_ADMIN_PWD_HASH` (an Argon2 hash, generated by
  `scripts/hash-password.sh`) the first time the controller starts with zero
  users in the DB - unlike the old single-static-token scheme, there's no
  "leave it unset to disable auth" fallback: an unset or malformed value on a
  genuinely fresh DB makes the process refuse to start, with a message
  explaining why. Log in to the WebUI with username + password (`POST
  /a/session`); API keys are created via `POST /a/token` and work as an
  `Authorization: Bearer
  <token>` header on `/api/*` (for scripts/CI), or exchanged once for a
  browser session (`POST /a/session`, sets an HttpOnly `sid` cookie + a
  JS-readable `csrf` one) - every mutating request over a session cookie
  needs a matching `X-CSRF-Token` header, the same scheme
  `server/example/` uses.
* **The embedded WebUI itself is gated server-side, not just its API
  calls**: `web.NewHandler`'s SPA-fallback branch (what serves `index.html`
  for every client-side route) redirects an unauthenticated request to
  `/login` instead - real static assets (JS/CSS/etc.) are always served
  regardless, since the browser needs them to render `/login` itself.
  `apiserver.IsAuthenticatedRequest` (the same bearer-token/session-cookie
  check `AuthMiddleware` uses, minus the CSRF check - irrelevant for a
  plain page `GET`) is the predicate `route.go` wires in. The frontend has
  its own matching client-side guard too (`+layout.svelte`'s route
  `$effect`) for the one case the server-side gate can't see: a session
  expiring while already inside the SPA, since client-side navigation
  between already-loaded pages never reaches the server at all.

* **Global system settings** (`types.GlobalSystemSettings`, `GET`/`PUT`/
  `DELETE /api/settings/global_system`) are a true singleton - one row for
  the whole installation, unlike every per-group settings kind above: the
  hostname/port a device's onboarding command tells it to connect to
  (`DeviceControllerEndpoint`/`Port`), and the passphrase that encrypts
  that command's config blob (`DeviceOnboardingPassphrase` - AES-256/
  OpenSSL-CLI-compatible, `internal/util.EncryptAES256OpenSSL`;
  `apk/setup.sh` prompts the operator for the same passphrase
  interactively rather than it ever being embedded in the generated
  command). No row need exist at all: every field resolves **env-var-first,
  DB-override-second** (`internal/db.
  GlobalSystemSettingsStore.ResolveEffectiveGlobalSystemSettings` -
  `OWC_DEVICE_CONTROLLER_ENDPOINT`/`_PORT`/`OWC_DEVICE_ONBOARDING_PASSPHRASE`)
  - the deliberate reverse of every other settings kind's own PUT-wins-over-
  env-fallback precedence: an env var the operator actually configured
  always wins over a DB override for that field, since it's deployment-level
  config the operator controls directly and shouldn't be silently shadowed
  by a stray WebUI-set override; a DB override only applies at all once its
  field's env var is unset, and the hardcoded default is the last resort.
  `config.IsDeviceControllerEndpointSetViaEnv`/`PortSetViaEnv`/
  `IsDeviceOnboardingPassphraseSetViaEnv` are what actually decide that -
  deliberately distinct from "the env var's own getter returned a non-empty
  value", since those getters always return *something* (a hardcoded
  default included) even when the env var itself was never set. A `PUT` is
  a full-replace, same as every other settings
  kind - an omitted field reverts to nil (falls back to its env var), not
  "leave whatever was there before" - except `DeviceOnboardingPassphrase`,
  the one secret field here: `GET` never echoes it back (`json:"-"`), so a
  `PUT` that omits that one key specifically leaves whatever's already
  stored untouched instead of clearing it (an explicit
  `"device_onboarding_passphrase": null` still clears it, same as every
  other field) - see `settings.putRequestPassphrase`'s doc comment. `GET`
  also reports `device_onboarding_passphrase_set` (bool, never the value
  itself), `effective_device_controller_endpoint`/`_port` (the resolved
  values, safe to show since neither is secret), and `onboarding_blocked`
  (mirrors `onboarding.RequiredSettingsMissing` - true means the next
  onboarding attempt fails outright) - what the WebUI's Settings page
  (`server/frontend/src/routes/settings/`) uses to warn an operator before
  they hit that failure, including a nav-bar warning icon.

## Run (dev)

`/workspace/dev/docker-compose.yml` builds and runs everything: the merged
`api` container (public HTTPS API + embedded MQTT broker, backed by a
SQLite file under `dev/`, no reverse-proxy in front of it) plus a
`frontend` container running the SvelteKit dev server (Vite HMR on
`:5173`, against `server/frontend/` directly - no rebuild-the-binary step
needed to see a frontend change).

```bash
scripts/dev/run_dev.sh
```

The API is published on `https://localhost:8443`, MQTT/mTLS on
`localhost:8883`, the WebUI dev server on `http://localhost:5173`.
`OWC_INITIAL_ADMIN_PWD_HASH` must be set to an Argon2 hash (generate one
with `scripts/hash-password.sh`) before the very first `docker compose up` -
the controller refuses to start otherwise (see "DB-backed users, API tokens
+ sessions" above); `dev/docker-compose.yml` defaults it to a hash of the
fixed dev password `dev-admin-password` so local dev keeps working
non-interactively. `OWC_DEVICE_ONBOARDING_PASSPHRASE` is optional
(see "Global system settings" above - it's just that env var's fallback,
not a hard requirement); `dev/docker-compose.yml` sets it to a fixed dev
value anyway so onboarding gets real encryption without an extra `PUT
/api/settings/global_system` call first. To use Postgres instead of the default SQLite,
set `OWC_DB_DRIVER=postgres` and the `OWC_PSQL_*` vars on the `api`
service, pointed at your own instance.

The API's self-signed cert means the browser needs to trust it before the
frontend dev server's cross-origin requests to `https://localhost:8443` will
succeed - visit `https://localhost:8443` once and accept the warning first.

### Onboard a device

```bash
curl -k -X POST https://localhost:8443/api/devices -d '{"name":"router-1"}'
```

The response's `onboarding_command` is what you paste onto the device (see
Design.md's "Client-Side" section).

## Tests

```bash
bash /workspace/scripts/unit_test.sh  # unit tests - no external dependencies
bash ./test/integration/run.sh        # containerized integration tests (needs Docker)
```

The integration suite runs each test against **both** storage backends (a
SQLite subtest using a temp file, no container needed, and a Postgres
subtest via the throwaway container in `test/integration/docker-compose.yml`)
- the MQTT broker is embedded in-process by the code under test either way,
so no separate broker container is needed. It exercises the real
`apiserver` and `mqttservice` packages plus a simulated MQTT agent standing
in for `client/package/controller-agent/files/usr/sbin/controller-agent.lua` - full round trip: onboard →
dispatch task → agent responds → status flips to `finished`.

## AI Usage

For transparency: this backend's initial implementation (schema, handlers,
CA, MQTT wiring, tests) was generated with AI assistance from the existing
`Design.md` and `server/example/` reference
project, then reviewed by a human.
