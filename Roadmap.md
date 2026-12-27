# Roadmap

Remaining tasks to close the gap between the current implementation and the
target-state workflow described in [`Vision.md`](Vision.md). Derived from a
review of `server/backend` against `Vision.md`, cross-checked with
`CHANGELOG.md`'s standing "known gaps". Completed work
(the former "A1/A2 blocking infra", "F. Single-binary distribution",
"G. Client-package distribution", "E15/E16 device-monitoring",
"B5: Groups", "B7: Task status granularity", "E13: Group-broadcast
dispatch", "B9: Grouped/aggregate stats endpoint", "B11: Device
online/offline state tracking + history", "D12: WebUI auth strategy", "A4: Strip test logic from the
agent", "A6: Migrate the client agent's MQTT+TLS stack to lua-eco/mbedTLS" (which also delivered the core of
the old "A7: multi-version integration tests"), the v1 scope of "D11: WebUI" items, "B23: Network/VLAN names &
descriptions", "D13: Onboarding blob field", "B25: Move device between groups", "B18: SSH (dropbear) settings",
"B22: Firmware upgrade" (now reduced to the B22 follow-ups below), the manual half of "E14" (config apply),
"E17"'s `config_status` (desired-vs-applied signal), the "D11" fleet dashboard, and "A10"'s apk-repository system
setting) has been
removed here - see `CHANGELOG.md` for what shipped and when. (B5 in particular
had gone stale here for a while - it shipped back in `CHANGELOG.md`
v0.0.19 but its entry and other tasks' "blocked on B5" wording lingered
until this pass; every dependency on it below is now corrected to
reflect that groups themselves - the table, CRUD API, and per-group
settings - already exist.)

Each task has an ID (used in the dependency graph below), a suggested
**owner**, and a one-line rationale. Owner meanings:

* **You** - needs a decision, credential, or hands-on device work only you
  can make/do.
* **Agent** - implementation grunt-work; can be handed off end-to-end.
* **Either** - agent can draft/scaffold it, but you should review the shape
  before it goes further (design-sensitive).

## Dependency graph

```mermaid
flowchart TD
    subgraph A["A. Remaining hardening"]
        A5["A5: PROXY protocol support\n(optional reverse-proxy in front)"]
        A7["A7: Release and architecture coverage\n(supported window, mips/arm/riscv64)"]
        A8["A8: Agent follow-ups\n(timing, unconfigured agent, IPv6)"]
        A9["A9: Prometheus exporter\n(backend stats for troubleshooting)"]
        A10["A10: Controller-hosted apk repo\n(bundled agent package)"]
        A11["A11: Status API for monitoring systems\n(brief fleet status as JSON)"]
    end

    subgraph B["B. Data model additions"]
        B6["B6: Abstracted config model\n+ plugin/template system"]
        B8["B8: Device stats history\n(network-load rate still open)"]
        B13["B13: NIC role aliasing (LAN/WAN)\nfor network-load aggregation"]
        B14["B14: Wi-Fi client tracking\n(who is connected where, signal)"]
        B15["B15: Installed packages & services\n(fleet-wide, security queries)"]
        B16["B16: Minimal firewall config\n(block inbound to the device)"]
        B17["B17: Service management\n(start/stop/enable/disable from the UI)"]
        B19["B19: Device log ingestion\n(logread, error filtering)"]
        B20["B20: Device health state\n(healthy/warning/error)"]
        B21["B21: Firmware version + release check\n(per-model, cached)"]
        B22["B22: Firmware follow-ups\n(MQTT transfer, local build)"]
        B24["B24: Advanced wireless options\n(encryption mode, hidden, ...)"]
        B26["B26: Cron-job management\n(device scheduled tasks)"]
        B27["B27: Root password management\n(set/rotate fleet-wide)"]
        B28["B28: Raw/extra config options\n(per-section key=value passthrough)"]
    end

    subgraph E["E. Task-push orchestration\n(backend =[pub]=> mqtt <=[sub]= device)"]
        E14["E14: Config-change-detection\n-> per-device resolve -> dispatch"]
        E17["E17: Config-update delivery\nconfirmation & drift detection"]
        E18["E18: Graceful / minimal-diff\nconfig apply (no full restart)"]
    end

    subgraph C["C. Near-real-time delivery (to the WebUI)"]
        C10["C10: Push mechanism (SSE/WebSocket)"]
    end

    subgraph D["D. WebUI"]
        D11["D11: WebUI remaining scope\n(config forms, dashboards, live status)"]
        D12["D12: Device-detail page\n(uptime graph, raw config view)"]
        D14["D14: Building/floor-plan maps\n(device placement, coverage)"]
    end

    subgraph F["F. Multi-user auth & access control"]
        F1["F1: SAML/LDAP authentication\n(SSO with IdP groups)"]
        F2["F2: API-key system\n(scoped keys, per user)"]
        F3["F3: Access roles\n(read-only / operator / admin)"]
        F4["F4: Device-group-based roles\n(role scoped to a group)"]
    end

    B6 --> E14
    B6 --> E17
    B8 --> B13
    B15 --> B17
    B19 --> B20
    B14 --> D14

    E14 --> E17
    E14 --> D11
    C10 --> D11

    F1 --> F2
    F1 --> F3
    F3 --> F4
```

`A5` is also standalone and, unlike everything else in this list, isn't
motivated by a gap against `Vision.md` - it's a deliberately deferred,
late-stage item with no current need (see its own entry below for why now
isn't the time).

`A7` and `A8` are standalone follow-ups of the finished client-agent migration
(`CHANGELOG.md` v0.0.43): neither blocks anything else.

Note the two different "push" concerns don't collapse into one task: **E**
is the backend-to-device direction (publish a task onto MQTT, device pulls
it), fully separate from **C10**, which is device-status-to-browser
(pushing already-known task/stats state to whoever has the WebUI open).

## Task list

### A. Remaining hardening

* **A5 - PROXY protocol support** (late-stage; no current need - see
  below). Since haproxy was removed entirely (`CHANGELOG.md` v0.0.8,
  "single binary, single execution"), `internal/apiserver`'s HTTP(S)
  listener and `internal/mqttservice.EmbeddedBroker`'s device-facing mTLS
  listener both terminate their connections directly - every
  `r.RemoteAddr`/`cl.Net.Remote`/`hello.Conn.RemoteAddr()` this backend
  logs (see `CHANGELOG.md` v0.0.15's `remote_addr`-everywhere logging work)
  is genuinely the connecting peer's own address, not a
  proxy's. Putting any reverse-proxy/load-balancer/TLS-offloading
  appliance back in front of this service (e.g. for HA across multiple
  `controller` instances, or a WAF) breaks that silently: every request
  and device connection would appear to originate from the proxy's own
  IP instead, which is bad on its own for the audit-style logging just
  added, and would be actively wrong input to any future per-IP
  rate-limiting/allowlisting. PROXY protocol (v1/v2, the HAProxy-authored
  preamble a proxy sends ahead of the real handshake to hand over the
  original client IP/port) is the standard fix, but has to be threaded
  through carefully here specifically because of `internal/mqttservice`'s
  TLS-handshake-level revocation check (`verifyNotRevoked`, `A3` /
  `CHANGELOG.md` v0.0.13): it captures the remote address via
  `tls.Config.GetConfigForClient` *before* the TLS handshake even starts,
  so a PROXY-protocol-aware listener wrapper has to sit in front of that,
  not just in front of the HTTP listener. Also has to be opt-in and
  IP-allowlisted (a new env var, never trusted by default) - blindly
  honoring a PROXY protocol preamble from an arbitrary connecting peer is
  a spoofing vector, letting any device/client claim any source IP for
  itself. No dependencies, doesn't block anything else - genuinely
  nothing to build until a reverse-proxy deployment topology is actually
  chosen again. Owner: **You** to decide if/when that's needed and the
  trust-config shape (e.g. which CIDRs to trust per listener); **Agent**
  to implement once scoped (likely via
  `github.com/pires/go-proxyproto` or equivalent).
* **A7 - Release and architecture coverage.** The device-side tests run per
  OpenWrt release (`OPENWRT_RELEASE` / `OPENWRT_RELEASES`, see `docs_dev/Testing.md`) because
  what ships in a release's feeds differs: stable 25.12.x carries lua-eco 3.x, the
  snapshot 4.x, with different APIs and different TLS behaviour (the per-release
  network/TLS/decrypt/unit suites pin that down; `CHANGELOG.md` v0.0.43). Still open:
  (1) **which releases form the supported window** - the defaults (`25.12.6 snapshot`)
  are hardcoded in the scripts and have to be bumped by hand as releases appear; decide
  the window and whether the newest stable should be discovered automatically;
  (2) **architectures** - the containers are x86-64 only, so per-architecture package
  differences are untested (lua-eco has no riscv64 build in 25.12.6; mips/arm are
  unverified), and so are the hardware-dependent numbers: PBKDF2 time in `setup.sh`
  (~0.15 s on x86, seconds expected on small MIPS routers) and the agent's RAM use -
  closing that needs qemu-user or real devices; (3) the CI soak is minutes long
  (`SOAK_SECONDS`, 60 s per phase), a real device wants an occasional multi-hour run.
  Owner: **You** to decide the window and provide hardware/qemu access; **Agent** to
  implement.
* **A8 - Agent follow-ups after the lua-eco migration.** Points the migration left on
  purpose: (1) **timing** - detecting a dead link takes up to ~15 s
  (`ACK_TIMEOUT_SEC`), a stuck connect plus procd respawn up to ~35 s
  (`CONNECT_LIMIT_SEC` + 5 s); never checked against the config-update flow's
  verify/rollback timing (the agent pauses 5 s after applying), which matters for
  updates that cut the device off; (2) **unconfigured agent** - the package's own
  post-install enables and starts the agent (OpenWrt's `default_postinst`), so after a
  failed onboarding it exits with `Missing connect_id` and procd respawns it every 5 s
  indefinitely; idea: stop and disable it on a failed onboarding only if no
  `connect_id` is configured yet (never on an already-onboarded device - a mistyped
  passphrase must not take a working agent down); (3) **IPv6** - AAAA resolution is only
  unit-tested against a fake DNS; (4) **lua-eco maintenance risk** - single-maintainer
  library, two API generations in the field; fallback: vendor lua-eco in our own repo;
  (5) the shell scripts in the package (cleanup, init script) still carry
  comments - move them to `docs_dev/client/` like the Lua files and `setup.sh`?
  (6) **DNS resolution** - `eco.dns` is a raw resolver that reads
  `/etc/resolv.conf` itself rather than the system resolver, so on devices where
  dnsmasq shadows the DHCP-assigned servers behind `127.0.0.1`, internal names
  (`.intern`) fail to resolve; idea: read the DHCP `dns-server` list from ubus
  (`network.interface.<iface> status`) and hand it to
  `eco.dns.query(..., {nameservers=...})` in the agent's `resolve()`, falling back
  to `/etc/resolv.conf`.
  (7) **mDNS resolution (opt-in)** - for zero-config "simple home setups" where
  the controller advertises `openwrt-controller.local` and its IP may change: a
  small Lua mDNS client (build one DNS query, multicast it to `224.0.0.251:5353`
  via `eco.socket.udp`, parse the A/AAAA answer) used by `resolve()` for `.local`
  names. Opt-in and lean: ship it as a separate `controller-agent-mdns` package
  whose Lua module the agent loads only when present, so there is no multicast
  surface unless it is installed. Single-broadcast-domain only (flat home LAN) -
  a convenience for small setups, not a general discovery layer.
  Owner: **You** for (1)'s acceptable limits, (2) and (5); **Agent** to implement.

* **A9 - Prometheus exporter in the backend service.** Reminder so it does not get
  lost: expose a `/metrics` endpoint (Prometheus text format, the
  `prometheus/client_golang` library) with system stats that help when something
  is wrong - the controller is a single binary with an embedded MQTT broker and its
  own jobs, so a question like "why are devices flapping / tasks timing out / the
  disk filling" currently needs log reading. Candidates:
  * *Process:* Go runtime (goroutines, heap, GC pauses), open file descriptors,
    uptime and build info (`built_at`/`started_at` are already on `/healthz`).
  * *Database:* connection-pool stats, database size, query errors; rows per big
    table (`stats`, `tasks`) and how long the retention/rollup jobs took.
  * *MQTT broker:* connected clients, messages in/out per topic kind, rejected
    connects (bad cert/key), publishes dropped because a device was offline.
  * *Tasks and scheduler:* tasks per status (queued/dispatched/failed/timed_out),
    dispatch-to-response latency, last run, duration and errors of each scheduled
    and cleanup job (a stalled job is invisible today).
  * *Fleet gauges:* devices online / contact lost / offline, config status counts
    (up to date / outdated / unknown), and per-group counts - aggregated, see below.
  * *HTTP API:* requests, errors and latency per route and status class.
  Things to settle: *access* - `/metrics` must not be open to everyone (a bearer
  token, or a separate listener such as `OWC_METRICS_LISTENER` that defaults to
  loopback/off); *cardinality and privacy* - no device names, connect IDs or MAC
  addresses as labels (they would blow up the series count and leak identities), so
  fleet numbers are per group or global, never per device; *scope* - start with the
  backend itself (the fleet's own telemetry lives in the stats endpoints and
  could be exported later). Owner: **Either** - the agent can scaffold the endpoint
  and the first metrics; you decide which questions the metrics have to answer.

* **A10 - Controller-hosted apk repository (bundled agent package).** The
  system-setting half shipped (`CHANGELOG.md` v0.0.75): a Settings -> apk-repository
  tab picks the public mirror (`github` / `codeberg` / `oxl.app`) or a custom
  URL (`OWC_REPO_URL`), replacing the env-var-only configuration. What remains
  is the controller-hosted mirror:
  * *The controller as a local HTTP mirror.* Bundle the built agent package for the controller's own version
    (`build/pkg/`: the `.apk`, `packages.adb`, `setup.sh`) into the server container image and serve it from the
    controller, so a device onboards from the controller alone and the agent version always matches the controller
    version. Needs the image build to run `scripts/build_device_package.sh` first (a release step), and `setup.sh` to be
    rendered per controller, as the repo URL is not known at build time. `docs_dev/Install.md` meanwhile describes copying the
    package to the device by hand.
  What to keep in mind: (1) the agent's *dependencies* (`lua-eco` and friends, plus `curl` and the transient
  onboarding tools) come from the official OpenWrt feeds and are architecture-specific - so "no internet on the
  device" only holds if those are mirrored too, per architecture and release; the bundled repo alone only removes
  the dependency on our own host. (2) Integrity: `setup.sh` runs as root and receives the passphrase, so it must not
  come over plain HTTP unchecked - either HTTPS the device trusts (the controller's certificate is signed by its own
  root CA, which a fresh device does not have yet) or pin its SHA-256 in the onboarding command, which the WebUI shows
  over HTTPS (the apk packages themselves are signed). Owner: **Either**.

* **A11 - Status API for external monitoring systems.** A small read-only JSON
  endpoint that answers "what is the state of the fleet right now" for an external
  monitoring/alerting tool (Nagios/Icinga, Uptime Kuma, Zabbix, a cron health-check,
  ...): one row per device with its id, name, group, online/offline, config status,
  last heartbeat/seen, firmware and model - the same data the device list already
  shows, in a compact, stable, machine-friendly shape (e.g.
  `GET /api/monitoring/status`). Distinct from A9's Prometheus exporter: A9 is
  time-series metrics for troubleshooting the backend itself, this is a
  point-in-time summary a monitoring tool polls and alerts on. Shares A9's access
  question - it must not be anonymously readable, so gate it the same way (a bearer
  token or a separate listener defaulting to loopback/off) - and, once F4 lands,
  it should respect the same group scoping as the rest of the API. Owner:
  **Either**.

### B. Data model additions

* **B6 - Abstracted config model + server-side plugin/template system.**
  ~~Today `handle_config_update` is a raw `path -> full UCI file text` blob
  with no UCI-aware validation or building.~~ **Partially done**: the
  abstracted, per-group, inheritance-aware config model now exists for the
  three config-file categories 
  (`internal/types/device_{network,system,wireless}_settings.go` +
  `internal/db/store_{network,system,wireless}_settings.go` +
  `internal/apiserver/settings/{network,system,wireless}.go`), following
  the exact pattern `GeneralSettings`/`v0.0.22` established: one row per
  group, every overridable field a pointer (nil = inherit), full-replace on
  PUT, `ResolveEffective*` walking the group ancestor chain nearest-first.
  List-valued settings (VLANs, WIFIs, timeservers, channel lists) use the
  same nil-means-inherit convention, with a non-nil (possibly empty) list
  always fully replacing the inherited one rather than merging with it.
  `GET /api/settings/{kind}/{target}/{id}` now also serves `network`/
  `system`/`wireless`, alongside the existing `general`. One cross-field
  constraint from Vision.md is enforced today: a wireless config's WIFI
  entry that isn't untagged must reference a VID that actually exists in
  the same group's resolved network settings (`validateWifiVLANReferences`
  in `internal/apiserver/settings/wireless.go`) - the first real instance
  of a cross-settings-kind constraint, not just per-field validation.
  Go `text/template`-syntax file templates for all three categories exist
  too (`server/backend/templates/device/{network,system,wireless}/
  default.go.tmpl`). **Device-model linking (`v0.0.26`)**: `internal/
  config/openwrt_models` holds the fixed set of supported hardware models
  (one file per manufacturer, aggregated into one lookup), a device
  reports its own model via a new `hardware-model` monitoring task
  (`ubus call system board`), and `types.Device.Model` links it once the
  reported model is recognized - nil (unmanaged) blocks config-update
  dispatch entirely (`internal/apiserver/task.HandleCreateConfig`) while
  leaving monitoring/generic tasks unaffected. The templates resolve
  NIC/radio info through the linked model
  (`Model.NICs`/`Model.Wifi{2,5,6}GDevicePath`), including a
  swconfig-style `Model.Switch`/`Model.SwitchPorts` branch in the network
  template for older switch-chip hardware (e.g. Ubiquiti UniFi AP Pro)
  alongside the DSA-style path, instead of a per-device column. Confirmed
  (`v0.0.26`'s review): only AP-style hardware is targeted today, so every
  `Model.SwitchPorts` entry (CPU port and physical LAN ports alike)
  becoming an 802.1q trunk member for every additional VLAN is an
  intentional simplification, not a bug - a real router/switch model would
  need this revisited (per-port VLAN membership isn't expressible in
  `SwitchPorts` as a flat `[]int` today), deliberately deferred until one
  is actually in scope. **The rendering engine itself now exists too
  (`v0.0.27`)**: `internal/configtemplate`'s `RenderNetwork`/
  `RenderSystem`/`RenderWireless` actually parse+execute the embedded
  templates (`controller/templates`, `//go:embed`) against a model +
  resolved settings, and `scripts/dev/test_integration_device_config_templates.sh`
  validates the rendered output for the three main hardware shapes with
  the real `uci` binary inside an OpenWrt container - which caught a real
  bug immediately (a non-hex VLAN/WIFI `UID` produced a UCI section name
  `uci` itself rejects; both `UID` fields and the reserved VLAN-ID-1 case
  are now validated, `v0.0.27`; `Render*` is wired into the manual
  config-apply path since `v0.0.44` - `internal/apiserver/task.HandleApplyConfig`
  resolves -> renders -> dispatches, see E14. Still open: a real
  plugin-system per config-file *type*
  (today it's three fixed Go types, not a pluggable/extensible set);
  OpenWRT-*version*-specific template selection on top of the
  model-specific piece that now exists (only one `default.go.tmpl` per
  category, no per-model variants yet either); further cross-field
  constraints beyond the one VLAN-reference check; and no manual
  link/unlink-a-device's-model override (only the device's own report can
  set it today - worth adding now that the WebUI's device-detail page
  exists and could host one). Owner: **You** to scope the
  plugin/per-model-template-selection design and which further constraints
  are in-bounds; **Agent** to wire E14's auto fan-out (detect save -> resolve
  -> render -> dispatch) once scoped.
* **B8 - Device stats history.** ~~Only a single last-heartbeat snapshot per
  device is stored; no time-series/history table.~~ **Mostly done**: a
  `stats` table exists (`internal/db/store_stat.go`, `types.Stat`),
  written by `internal/scheduler`+`mqttservice.HandleTaskResponse` for the
  monitoring-tasks in `internal/monitor.Tasks` (cpu-load, ram-usage,
  diskspace-usage-main, diskspace-usage-tmp, network-load) - see
  `docs_dev/backend.md`'s "Device monitoring". Raw values are kept
  (no periodic rollup/downsampling at the raw-table level) but no longer
  forever: `internal/cleanup`'s stats-retention job purges rows older than
  `OWC_STATS_RETENTION_HOURS` (default 60 days) hourly - deliberately much
  longer than the separate task-retention job's default (`CHANGELOG.md`
  v0.0.18, 1 day) since stats are meant to be kept as history, unlike a
  dispatched-task row. **Whether older data should be rolled up is now
  resolved** (`CHANGELOG.md` v0.0.32): `internal/statrollup`'s multi-tier
  cascading rollup (5m -> 1h -> 1d, each fed by the tier below it, its own
  progressively-longer-lived retention per tier) is exactly that, and is
  what `GET /api/stats_group/{id}/timeseries/{task}` is built on. **The
  network-load rate gap is now closed** (`CHANGELOG.md` v0.0.49):
  `mqttservice.recordNetworkLoad` diffs each device's `/proc/net/dev` sample
  against its previous one and stores a bytes/sec rate gauge summed over the
  device's configured NICs (`OpenWRTModel.NICs`), so `network-load` is no
  longer excluded from the rollup or the aggregate endpoint. What remains is
  B13's NIC-role aliasing - the gauge is a per-device *total*, not split by
  WAN/LAN role, so cross-device totals still can't be broken down by role.
  Owner: **You**/**Agent**, see B13.
* **B10 - Clone-group API endpoint.** An endpoint to duplicate an existing
  group - including all of its own linked settings (`GeneralSettings` +
  the B6 device-settings kinds: network/system/wireless, with their VLANs/
  WIFIs) - under a different, user-chosen parent group. No such operation
  exists today (`POST /api/groups` only ever creates an empty group with
  no settings). Useful once a group tree has any depth: cloning a
  known-good sibling/template group is much less error-prone than
  recreating its whole settings stack by hand. Groups and B6's settings
  model are both already in place - this is a new operation over existing
  data, not a new data model. Design questions worth settling first: does it clone only
  that group's own direct overrides (never touching what it inherits from
  its old ancestors - the natural reading, since the clone's new parent
  determines its own inheritance from there on) or something deeper; does
  it recurse into child groups (a subtree clone) or just the one group;
  and whether member devices ever come along (almost certainly not - a
  clone is a settings template, not a device migration). Owner: **You** to
  settle those questions; **Agent** to implement once scoped.
* **B13 - NIC role aliasing (LAN/WAN) for network-load aggregation.**
  Flagged explicitly during B9's session so it doesn't get lost: the
  `network-load` gauge is a per-device *total* across the device's configured
  NICs (`OpenWRTModel.NICs`), with no per-port role attached - so while the
  total is aggregatable now (`CHANGELOG.md` v0.0.49 closed B8's rate gap), it
  can't be broken down into "WAN" vs "LAN" throughput. A single-NIC device
  needs no input at all (its one port is unambiguous); a multi-NIC device
  needs the user to explicitly designate which port is which role. Design
  questions: where does that mapping live (a new per-device override table?
  part of the `openwrt_models` per-model lookup, for models whose port layout
  is fixed regardless of which unit it is?); does the WebUI have a natural
  place for such a control yet (D11's device-detail page exists, but has no
  per-device settings forms). Owner: **You** to scope; **Agent** to implement
  once scoped.

* **B14 - Wi-Fi client tracking (connected client devices, their MAC addresses
  and signal strength).** **Partially done** (`CHANGELOG.md` v0.0.45): the
  aggregate half - a `wifi-clients` monitoring task (AP models only, sampled
  faster than the other tasks via `OWC_MONITOR_WIRELESS_INTERVAL_SEC`,
  default 30s) storing per-sample client **count**, **average** and **worst**
  signal, charted on the device and group statistics pages - is shipped, so the
  first bullet below is done. The rest (per-client tracking) is open.
  Monitor the clients connected to the Wi-Fi of every
  managed access point (`OpenWRTModel.AP == true`) as a **generic task**, exactly
  like the other monitoring tasks: the agent runs one command per interval and
  the backend parses the output server-side (`internal/monitor`). Two hard
  requirements for a fleet of >100 APs: keep the **response payload small**
  (compact per-client records, not hostapd's full JSON) and keep the **interval**
  at the monitor interval (60 s default), not "every few seconds" - a faster
  cadence would flood the `tasks`/`stats` tables (each run is a stored row). On
  the device the station lists are available from hostapd
  (`ubus call hostapd.<iface> get_clients`) or `iwinfo <iface> assoclist`. Concretely:
  * ~~*Per-device + per-group statistics* (Vision's aggregate shape, like the other
    stats): connected-client **count**, **average** connection quality and
    **worst** connection quality per sample - `GET /api/stats_...` aggregate +
    timeseries, same as cpu-load. Signal quality is in dBm, which is negative:
    "worst" means lowest/most-negative dBm.~~ (done in v0.0.45)
  * *Hashed MAC list.* Store the list of connected clients' MAC addresses
    **hashed** (a truncated MD5, or a keyed HMAC, so the raw MAC is never
    persisted) per sample - privacy: a MAC is personal data (GDPR). Hashing
    means lookups only work against the same hash, which is exactly what the
    track view below needs. Phones increasingly use randomised MACs that differ
    per SSID and rotate, so "the same client" is only ever approximate.
  * *Track-a-client view.* A WebUI input for a raw MAC that is hashed on the fly
    and looked up across all APs, showing a table per match: timestamp, Wi-Fi
    device (AP), trigger (`connect` / `disconnect` - derived server-side by
    diffing consecutive snapshots, i.e. a client appearing/disappearing), and
    the average connection quality.
  * *Path visualization* (follow-up, ties into D14's building maps): render the
    client's roaming path across the APs it visited on the floor plan.
  Still open: exact retention of raw vs. down-sampled history (a rollup like
  B8's), whether a randomised-MAC "client" should be keyed by something stronger,
  and the connect/disconnect edge semantics (a grace period before a missing
  client counts as "disconnected").
  Owner: **You** to settle retention and the hashing/privacy choice; **Agent**
  to implement once scoped.

* **B15 - Installed software packages and services (with their states), for
  fleet-wide queries.** The package-inventory half shipped (`CHANGELOG.md`
  v0.0.76): each device's installed packages are recorded hourly (`apk list
  --installed` → `device_packages`) and listed on the device page with a
  per-package "Upgrade"; what remains is the fleet-wide query/view below and the
  service-state half. Reminder so it does not get lost: collect, per device, which
  software packages are installed (with their versions) and which services exist
  with their state (enabled at boot? running?), so that questions can be asked
  across the whole fleet - mainly security-related ones ("which devices still have
  package X older than version Y?", "where is telnet/an old uhttpd/dropbear running
  or enabled?", "which devices lack `usteer` although a config uses it?"). On the
  device: the package list (`apk list -I`; the agent requires apk, so there is no
  opkg case), the init
  scripts in `/etc/init.d/` (`<name> enabled` for boot state) and
  `ubus call service list` for what is actually running; the OS release and kernel
  (`/etc/openwrt_release`, `ubus call system board`) belong with it, since they say
  which advisories apply. Things to settle before building it:
  * *Schedule and transport.* Packages and services change rarely - an identity-style
    task (once at first contact, then daily, plus once after every successful config
    update or reboot) fits, not the 60-second monitoring interval. A package list is
    a few hundred lines per device, so the agent should send a compact result and the
    backend store a diff, not the raw output per run.
  * *Storage.* Normalised tables (`device_packages`: device, name, version;
    `device_services`: device, name, enabled, running) that are replaced per device
    on change, so a fleet query is one indexed SQL query - not a scan of task output.
  * *Queries.* First an API and a WebUI view to filter devices by package (name,
    version range) and by service state, with CSV export (like the device list's).
    Matching against known vulnerabilities (a CVE/advisory feed) is a second step and
    needs a decision on where that data comes from.
  Owner: **You** to scope (which security questions matter first, where
  vulnerability data comes from); **Agent** to implement once scoped.

* **B16 - Minimal firewall configuration (block inbound connections to the
  device).** Reminder so it does not get lost: render a small `/etc/config/firewall`
  that blocks connections *to the access point itself* (policy `input` DROP or
  REJECT) while leaving `forward` and `output` unfiltered. The agent only ever
  connects outward (MQTT to the controller), so the controller link is unaffected;
  what stays open has to be listed deliberately. Things to settle before building it:
  * *What must stay reachable.* Replies to our own traffic come back by connection
    tracking, so that is automatic - but a minimal ruleset also needs: DHCPv4
    (UDP 67/68) and DHCPv6 (UDP 546) for a device that takes its address by DHCP;
    **ICMPv6** (neighbour discovery and router advertisements - blocking it breaks
    IPv6 altogether) and, normally, ICMP echo so the device can be pinged;
    usteer's inter-AP traffic (UDP 16720, only between the access points, see
    `CHANGELOG.md`); and SSH (`dropbear`) from the management network, if SSH is
    wanted at all. An opt-in list of further allowed ports/networks is probably
    enough for "minimal".
  * *Scope of the filter.* An access point bridges its clients' traffic at layer 2;
    that traffic does not pass the firewall's `forward` chain unless bridge
    filtering is switched on, so "forward unfiltered" is mostly the default anyway -
    only traffic *to* the device's own addresses (`input`) is affected. The zone
    should cover every interface the device has an address on (`untagged` and the
    `vlan_<uid>` interfaces, see the network settings).
  * *Settings model.* A fourth settings kind next to network/system/wireless (B6's
    pattern: group-level, inherited, a Firewall tab in the WebUI), with a switch, the
    input policy, "allow ping", "allow SSH from <network>", and the extra list. No
    per-device overrides at first.
  * *Delivery and safety.* A new rendered file plus `/etc/init.d/firewall reload`
    applied after the network config (needs `firewall4`, in the default image from
    22.03 on). A wrong ruleset can lock the device out of everything but the
    controller link, so the existing verify step (ping the controller, with
    rollback on failure) is the safety net - and it should also cover the
    controller-side connection after the reload.
  Owner: **You** to decide what has to stay reachable (SSH? ping? which networks);
  **Agent** to implement once scoped.

* **B17 - Service management from the WebUI.** Reminder so it does not get lost: a
  list of the services that exist on a device, with their state (enabled at boot,
  running), and buttons to start, stop, enable and disable them - done the way the
  reboot button is: a pre-defined endpoint (e.g.
  `POST /api/devices/{id}/services/{name}/{action}`) that dispatches a generic task
  running `/etc/init.d/<name> <action>`, so the WebUI never sends free-form
  commands, the task shows up in the device's task history with its command and
  output, and an offline device is refused (409). The list itself comes from B15
  (the services it collects), or from a live query of the device when the page is
  opened. Things to settle before building it:
  * *Validation.* The service name is spliced into a shell command: accept only a
    name that is in the device's known service list (or at least `[A-Za-z0-9_.-]+`,
    no path separators), and only the actions `start`, `stop`, `restart`, `enable`,
    `disable` (and perhaps `reload`).
  * *Services that must not be cut.* Stopping or disabling `controller-agent` ends
    the connection the controller manages the device through (it can then only be
    brought back by hand); `network`, `firewall` and `dropbear` can lock a device out
    the same way. Options: refuse stop/disable for the agent, ask for an explicit
    confirmation for the others, and show restart (which keeps working) as the
    normal action.
  * *Services the controller manages itself.* `usteer` follows the wireless config
    (an apply restarts or leaves it); a manual stop is undone by the next apply that
    changes its file, so the list should mark such services as managed, and
    disabling them by hand should warn - this is why the usteer apply command does
    not stop or disable anything on its own.
  * *Feedback.* The result of the task, then a re-read of the service's state, so the
    list shows what is true after the action rather than what was asked.
  Depends on B15 for the list. Owner: **Either** - agent can build the endpoint and
  the list; you decide which services are protected and how much confirmation the UI
  asks for.

* **B19 - Device system-log ingestion (error filtering).** Continuously read each
  device's system log (`logread -f`) and publish only the *relevant error
  messages* to the controller in intervals (~30 s), so a user can open a log
  list on the device-detail page. Unlike the pull-based monitoring tasks,
  `logread -f` is a long-running tail, not a one-shot command - the agent either
  needs a second always-on loop (it already runs every task as an `eco.run`
  coroutine, so one more is natural; a separate init-service is the fallback if
  it must be isolated from the main agent), buffering matched lines and flushing
  them on the ~30 s tick. Things to settle before building it:
  * *Filtering.* What counts as an error, and where the filter lives - a fixed
    device-side list of `logread` priority levels/substrings keeps the payload
    small (the same concern as B14), the server can refine further. Decide the
    matching rules.
  * *Storage & retention.* A `device_logs` table (device, timestamp, level,
    message), retention shorter than the stats tables (logs are noisy), capped
    size per device.
  * *Transport.* Publish on the device's own `tx/*` topic rather than the
    heartbeat; decide whether an offline gap is backfilled or dropped (dropping
    is fine - logs are best-effort, not critical).
  * *WebUI.* A log list on the device-detail page (paged, filtered, newest
    first); a real-time tail is a C10 nicety, polling is fine to start.
  Owner: **You** to decide the error-filter criteria and retention; **Agent**
  to implement once scoped.

* **B20 - Device health state (healthy / warning / error).** Categorize every
  device as `healthy`, `warning` or `error`, derived server-side from the signals
  it already reports (and B19 once it lands): disk full, high CPU load, high RAM
  usage, error logs, stale config, contact lost. Show it as a small icon in the
  device-list (checkmark / yellow exclamation-mark / red cross) with the reasoning
  on hover, and as an extended-reasoning block on the device-detail page. Things
  to settle:
  * How to record and visualize the error/problem history over time 
    (also for group-view to get a quick overview if any devices have had repeated issues or
    if maybe some shared network-uplink has had an issue;
    maybe giving each issue-category a specific color and visualizing those issue-dot over time)
  * *Thresholds.* The exact per-signal thresholds (e.g. disk >90%, load >N% of
    cores, RAM >90%) and how they combine into the three-level verdict -
    configurable per group (a GeneralSettings extension) or global constants.
    * Over CPU/RAM load limit for N times over last day should be shown as error
  * *Where computed.* On read (cheap for a small fleet) vs. a cached column
    updated by a job - the `config_status` precedent is "computed on read", fine
    until fleets grow (same caching note as that field).
  * *Severity of "contact lost".* A device that stopped heartbeating is arguably
    an error, but it is already a separate online/offline signal (B11) - decide
    whether that folds into health or stays distinct.
    * Repeatedly connection-loss to controller should be marked as error
  Owner: **You** to set the thresholds and the warning/error taxonomy; **Agent**
  to implement once scoped.

* **B21 - Firmware version reporting + available-update check.** Show the
  device's firmware version in the device list and detail page, with an indicator
  when a newer release is available and a stronger warning when it is very old.
  **Mostly done**: `monitor.parseHardwareModel` keeps `release.version` and
  stores it as `Device.FirmwareVersion` (v0.0.45), shown as "Firmware Version"
  on the device page and a "Version" column in the device list; and v0.0.67
  adds the update check itself - the backend fetches the official release index
  (`.versions.json`) on startup and hourly and classifies each device's firmware
  on read as `up-to-date` / `update-available` (same branch, older point
  release) / `outdated` (one branch behind) / `very-old` (two or more branches
  behind), shown as an icon in the device list and a text description with the
  "should-be" version on the device page. Remaining:
  * *Per-model release availability.* The current check compares against the
    global latest stable only. A per-model check - which releases actually
    exist for a given model (`FirmwarePlatform` + `FirmwareID` on
    firmware-selector.openwrt.org), cached in the DB - would flag a model that
    never got a newer branch as up-to-date on its own branch's latest.
  * *"Very old" threshold.* The current check hardcodes "very-old" as two-or-
    more branches behind. Whether that should instead be "N releases behind" or
    "older than a date" is still undecided.
  Owner: **You** to decide the "very old" threshold and per-model data source;
  **Agent** to implement once scoped.

* **B22 - Firmware follow-ups (after the shipped upgrade).** The `sysupgrade`
  upgrade itself shipped in `CHANGELOG.md` v0.0.75: an upgrade button,
  `handle_system_upgrade` dispatch, a sha256-verified single-use download token,
  and the agent's preflight/verify/apply flow with a first-boot reinstall hook.
  Three follow-ups remain:

  * **TODO - Uplink-aware RAM-freeing stop-list.** The shared RAM-free step
    (`controller-agent-bootstrap.sh free-ram` = `/etc/init.d/uhttpd stop; wifi
    down`) is used by both the firmware-upgrade and the agent-upgrade paths. It
    assumes the device's uplink is wired; a device whose only path to the apk repo
    (and controller) goes over Wi-Fi (uplink / bridge / mesh topology) would cut
    its own network. The stop-list must become uplink-aware (skip `wifi down` when
    Wi-Fi carries the uplink) before such topologies are supported.

  * **TODO - Firmware-image transfer over MQTT (pull).** The image is currently
    fetched over a dedicated device-facing HTTPS listener (`OWC_FIRMWARE_LISTENER`).
    Moving the transfer onto MQTT (chunk the image, publish over the existing
    mTLS topic, device reassembles to `/tmp`) would keep *every* device
    interaction inside mTLS MQTT - a smaller attack surface for multi-site /
    possibly-public-WAN devices that otherwise reach the HTTP listener. Deferred:
    it needs chunked flow-control/backpressure, which conflicts with the
    monitoring stack's fire-and-forget QoS 0 simplicity today.

  * **TODO - Local firmware build from the controller (`scripts/build_firmware_image.sh`).**
    A third image source for the firmware-management WebUI, next to
    fetch-from-firmware-selector and upload: build the image on the controller
    itself by running `scripts/build_firmware_image.sh` (which already resolves a
    model's target platform and runs Image Builder in a throwaway container), so an
    operator is not tied to the official firmware-selector web-app - e.g. to bake in
    extra packages (`--packages`) or overlay files (`--files`). This needs two things:
    (1) the build runs on the controller host, so the server must have a container
    engine available there; and (2) the downloaded image-builder archives - which
    differ per OpenWrt version *and* per target platform - should be cached on the
    controller's data volume for a bounded time (the script already caches them under
    `build/imagebuilder-cache` on the host; the controller needs the same, with a
    retention window) so rebuilding the same version does not re-download them from
    `downloads.openwrt.org`.

* **B24 - Advanced wireless options.** Go through OpenWrt's common wireless
  options (https://openwrt.org/docs/guide-user/network/wifi/basic#common_options1)
  and decide which to surface: the exact encryption mode (only a constrained set
  is validated today - `CHANGELOG.md` v0.0.44), a per-network `hidden` flag
  (already on `DeviceSSID` for display, but not a wireless setting a user can
  set), plus others (channel and `htmode`/channel-width, country, `wmm`,
  `isolate`, band steering, `key` vs. `sae_password`, ...). Each becomes a field
  on `types.DeviceWirelessSettings` (B6 pattern: nullable, inherited) and a
  template line; `htmode` and channel defaults can be seeded per device-model in
  `openwrt_models` (like `MemoryMB`) so a model ships with sane defaults the
  operator can still override. The decisions here are
  mostly product scope: which options matter for a fleet of APs, and which stay
  "advanced, leave alone". Owner: **You** to pick the set; **Agent** to implement.

* **B26 - Cron-job management (device scheduled tasks).** Manage each device's
  cron jobs (``/etc/crontabs/``) from the WebUI the way B17 manages services: list
  the entries and add/remove/disable them through a pre-defined endpoint that
  dispatches a generic task, so the WebUI never sends free-form shell. Builds on
  B17's endpoint shape rather than being a new mechanism. Things to settle before
  building it: *validation* (a job is a schedule + command spliced into crontab -
  accept only a validated shape or a fixed set of known jobs, no arbitrary shell),
  and *scope* (per-device only, or a per-group inherited list like the settings
  kinds). Owner: **Either** - draft the endpoint + validation shape first.

* **B27 - Root password management.** Set/rotate the device's root password from
  the controller - a system setting (per-group inherited, like the other kinds) so
  it can be rotated fleet-wide without SSH-ing into each device, complementing
  B18's SSH settings. Rendered as a hashed ``/etc/shadow`` entry applied with the
  system config, with the usual verify/rollback safety net (a wrong hash must not
  lock the device out; SSH/dropbear keep working). Things to settle: *generation*
  (where the password/hash comes from and how it is stored), *scope* (one group-wide
  password vs per-device), and *exclusion* (skip devices you have no SSH/recovery
  path for). Owner: **You** to scope; **Agent** to implement once scoped.

* **B28 - Raw/extra config options (per-section `key=value` passthrough).** A
  generic escape hatch next to the curated settings kinds: attach arbitrary
  `key=value` pairs at any level (group/device, a network interface, a wireless
  SSID, a system option) that are rendered verbatim into the generated UCI
  config, so a power user can set anything OpenWrt supports without waiting for a
  named field - the validated model stays the safe default. Things to settle:
  *scope* (group-inherited and merged, or device-only), *rendering* (how raw
  pairs merge with/override model-rendered fields, and how E17's drift-detection
  treats them), and *safety* (passthrough is unvalidated, so it is explicitly
  "advanced, use at your own risk" and must still ride the existing
  apply/verify/rollback path). Owner: **Either** - draft the shape first.

### E. Task-push orchestration (backend =[pub]=> mqtt <=[sub]= device)

The publish plumbing itself already exists and works today
(`internal/apiserver/task/create.go` -> `internal/mqttservice.Publisher`/
`LocalPublisher` -> the embedded broker -> the device's `rx/task`/
`rx/config` topic, a direct in-process call) - but only as a manual,
single-device, one-shot call triggered by one API request. Everything
below is the orchestration layer that's missing on top of that plumbing:
deciding *when* and *for whom* to actually call it.

* **E14 - Config-change-detection -> per-device resolve -> dispatch (auto
  fan-out).** The manual half shipped in `CHANGELOG.md` v0.0.44:
  `internal/apiserver/task.HandleApplyConfig` resolves a single device's group
  settings through B6's inheritance layer, renders its concrete files
  (`internal/deviceconfig` -> `internal/configtemplate`) and dispatches one
  config-update task - triggered on demand from the WebUI's Apply button. What
  is still open is Vision's "When a config-change is detected (server-side)..."
  flow: the server must *notice* an abstracted group-config was saved, then for
  *each* affected device individually resolve and dispatch - never the same
  payload fanned out to many devices. The group-membership query this needs
  (`DeviceStore.ListDevicesByGroups`/`GroupStore.ListDescendantGroupIDs`,
  `CHANGELOG.md` v0.0.32) already exists now, built for E13's scheduler
  refactor. Depends on B6's plugin/per-model-template-selection design
  (abstracted config to resolve). Owner: **Agent**, once B6's design is
  settled.
* **E17 - Config-update delivery confirmation & drift detection.**
  (Note: `config_status` - `up_to_date` / `outdated` / `unknown`, computed on
  every device read since `CHANGELOG.md` v0.0.44 - already flags when the
  *desired* config has changed since the last apply; what it does not catch is
  the device's own state drifting, which is angle 2 below.) Confirmed today:
  the embedded broker publishes at QoS 0/no-retain
  (`EmbeddedBroker.Publish`, `internal/mqttservice/broker.go`) and the
  agent connects with `clean_session=true`
  (`controller-agent-mqtt.lua`), so a task
  published while a device is offline is silently dropped - mochi-mqtt
  only fans a publish out to currently-connected clients, no queuing, no
  error. Worse, `respondWithDispatch`/`scheduler.go` mark the task
  `"dispatched"` on any nil `Publish` error, and mochi-mqtt returns nil
  whether zero or many clients actually received it - so a lost
  config-update looks identical to a delivered one, forever (nothing ever
  corrects the status). Monitoring-tasks shrug this off - `internal/
  scheduler` just re-dispatches every tick, so a missed one self-heals -
  but a one-shot config-update has no such safety net, and Design.md
  itself calls config-update "one of the most critical tasks" - silently
  losing one is the actual failure mode that matters most. Two
  complementary angles, either or both:
  1. **Real delivery guarantees**: QoS 1 + a persistent (`clean_session=
     false`) session so the broker itself queues an undelivered publish
     until the device reconnects (or, more cheaply, have the server check
     whether the device is actually connected - e.g. via the broker's own
     client registry - before marking a task `"dispatched"` rather than
     trusting a nil `Publish` error).
  2. **Periodic read-only "check-mode"/"dry-run" reconciliation**: a
     scheduled task (same shape as `internal/monitor`'s monitoring-tasks)
     that asks the device to report its current config-file state (hashes
     - the agent already has this logic in `determine_changed_files`/
     `get_file_md5sum`) without applying anything, which the server diffs
     against the expected/desired state and flags drift on. This is the
     only one of the two that also catches config drift from causes other
     than a missed publish (e.g. someone editing a file by hand on the
     device) - genuinely necessary for the "consistent and transparent
     config-state between server and client" Vision.md implies, not just
     a delivery-reliability workaround. A real "desired state" to diff
     against is cleanest once B6's abstracted config model exists, but a
     scoped-down version could diff against the last successfully
     dispatched config-update's own payload even before that. Owner:
     **You** to decide which angle(s) to pursue and the check-mode
     interval/desired-state semantics; **Agent** to implement once scoped.

* **E18 - Graceful / minimal-diff config apply.** **Partially done**
  (`CHANGELOG.md` v0.0.46): `deviceconfig.ApplyCommands()` now returns one
  shell guard per file - each a no-op unless its file's mtime is fresh (the
  agent deploys only changed files, so mtime is the per-file "did it change"
  signal) - so a wireless-only update runs just `wifi reload` and a
  network-only update just `network restart` + firewall. Renaming an SSID no
  longer tears down the wired network, re-runs channel selection/DHCP, or
  touches usteer. Still open:
  * *In-place network reload.* `APPLY_COMMANDS_NETWORK` is still `network
    restart`, not the less-disruptive `network reload` (the `todo` on that
    constant) - a network change still bounces every interface; only the
    "network unchanged" case got gentler.
  * *Change detection.* The shipped mechanism is the file mtime (a third
    option, neither of the two below): each apply command self-guards on
    `find <file> -mmin -3`. It needs no agent change, but two applies within
    3 minutes can re-run a step for a file that did not change in the second
    (a redundant restart, not a bug). The two originally-proposed options
    remain if that ever matters: the server sends per-file commands the agent
    filters by `determine_changed_files`, or the server diffs against the
    last-applied hash and sends a scoped list.
  * *Cross-file ordering.* A wireless SSID that references a VLAN must still
    be applied after that VLAN's network change - the mtime guard preserves
    the fixed system/network/wireless/usteer order, so this holds.
  * *Verify scoping.* The verify (ping controller + wifi-loaded) still has to
    guard against lockout, but a wireless-only apply that never touches the
    management network shouldn't need the full ping-until-DHCP wait.
  Owner: **You** to decide on `network reload` vs `restart` for network
  changes; **Agent** to implement.

### C. Near-real-time delivery (to the WebUI)

* **C10 - Push mechanism (SSE/WebSocket).** Status is polling-only today
  (`GET /api/tasks/{id}`); nothing pushes to a browser. The richer status
  model worth pushing now exists (`CHANGELOG.md` v0.0.31's task-status
  granularity). Owner: **Agent** to implement; decide SSE (simpler,
  one-way, fits this use case) vs. full WebSocket.

### D. WebUI

* **D11 - WebUI: remaining scope.** The v1 WebUI exists
  (`server/frontend/`; login, device list/create/detail with onboarding
  command + task dispatch/history, group tree, per-group General settings,
  global system settings, per-group network/wireless/system forms,
  per-device and per-group stats charts, a fleet dashboard (`/dashboard`,
  `CHANGELOG.md` v0.0.75) and a Firmware tab with fetch/upload + upgrade).
  Still open: per-device settings overrides (static IPs aside),
  dispatch-on-save (E14), and a live task-status view, which depends on C10.
  Owner: **Either** - agent can wire pages to endpoints, but review UX/flow
  decisions incrementally rather than as one large dump.

* **D12 - Device-detail page: uptime graph and raw-config viewer.** Two
  troubleshooting features on the device-detail page:
  * ~~*Uptime graph.*~~ **Done** (`CHANGELOG.md` v0.0.45): the heartbeat uptime is
    persisted as a compressed sawtooth (`types.StatSawtooth` +
    `GET /api/stats_device/{id}/sawtooth/{metric}`) and plotted on the device
    statistics page - a downward sawtooth is a reboot, which also makes reboots
    easy to spot.
  * *Raw deployed config files.* A modal opened from a "View config" button on
    the device-detail page, with one tab per config file the controller deploys
    (System, Network, Wireless, usteer, ...) - each tab titled by its short name
    with the full path (e.g. `/etc/config/system`) shown on hover - displaying
    the exact rendered content. This is the same `internal/configtemplate.Render*`
    output `apply_config` sends, so it needs only a read API (e.g.
    `GET /api/devices/{id}/config` returning the rendered files) - no new
    rendering logic - and it directly serves the "Config Apply / Verification
    failed" flow in `docs_dev/Troubleshooting.md`. Values for sensitive keys
    (`key`, `sae_password`, `option password`, ...) are **masked by default**; a
    "Show secrets" toggle under the global System settings (General) gates
    unmasking, so an admin opts in per view instead of leaking secrets by
    default.
  Owner: **Either**; **Agent** can implement (small, read-only, well-scoped).

* **D14 - Building / floor-plan maps.** Let users upload a building map (PNG/JPG)
  and place devices on it at their physical location; show a minimal icon per
  device with a little info on hover and a click-through to the device-detail
  page. Follow-ups:
  * *Regions as groups.* Mark regions on the map and link them to a device group,
    so the map doubles as a spatial view of the group tree.
  * *Estimated Wi-Fi coverage.* Overlay an estimated coverage/heat-map per AP so
    low-coverage areas are visible - this needs B14's client signal data (the
    weak-signal-per-AP view) plus a propagation estimate from each AP's
    placement; the "coverage maps need to know where the APs are" gap in B14 is
    exactly what the map's device placement provides.
  This introduces state the rest of the system has none of - per-device
  coordinates, the uploaded image, and region polygons - so it needs a data model
  (image + placements + regions) alongside the WebUI. Owner: **You** to scope
  (what placement/coverage fidelity is "enough"); **Agent** to implement once
  scoped.

* **D15 - Device list: sort & filter.** Sort the device list by name by default
  (stable, case-insensitive) and offer sort-by on any column, toggled from the
  column headers, plus a filter by firmware- and agent-version. Persist the
  last-used sort/filter state to `localStorage` and restore it on load. Today
  the list comes back in insertion/id order, so a fleet's order drifts as
  devices are added. Client-side sorting/filtering of the already-loaded list -
  no API/backend change. Owner: **Agent** (small, self-contained).

### F. Multi-user authentication & access control

* **F1 - User authentication via SAML / LDAP.** Today the WebUI and API share a
  single built-in admin identity plus API tokens (the former D12 "WebUI auth
  strategy"). Add enterprise single sign-on so an organisation's own directory
  authenticates instead: SAML (a generic IdP) and/or LDAP/Active Directory, with
  the IdP's group membership mapped to controller roles (see F3). Owner: **You**
  to decide SAML vs LDAP vs both and the trust/attribute details; **Agent** to
  implement.

* **F2 - API-key system with the same access control as users.** Extend the
  existing per-admin API token (`CreateAPIToken`/`RevokeAPIToken`, from D12) into
  per-user keys: a key belongs to a user, carries that user's role (F3) and group
  scope (F4), and is listed/revoked per user. This lets scripts and integrations
  use the same RBAC as the WebUI instead of one all-powerful token. Owner:
  **Either**.

* **F3 - Access roles: read-only / operator / admin.** A built-in three-tier role
  model enforced server-side in `AuthMiddleware` (and wherever else trust is
  checked): *read-only* (view devices/stats/tasks, no changes), *operator*
  (manage device/group settings and dispatch config/reboot tasks), *admin*
  (everything: groups, global settings, user/role/key management). Roles come from
  SAML/LDAP group membership (F1) or are set per user/key directly. Owner: **You**
  to define the exact permission matrix; **Agent** to implement.

* **F4 - Device-group-based roles.** Scope a role to one or more groups, so e.g. a
  user is "operator for group X only" and cannot see or act on devices outside
  those groups. Threads a group filter through every device/stat/task/settings
  endpoint (and the monitoring API, A11). Owner: **Either**.

## Suggested order

1. **B6** - needs your input on the plugin/per-model-template-selection
   design before E14 can wire dispatch to it; the abstracted data model
   and rendering engine themselves already exist (see its entry).
2. **E14** - config-change-detection -> per-device resolve -> dispatch,
   once B6's design is settled.
3. **E17** - config-update delivery confirmation & drift detection, once
   B6/E14 give it a real desired-state to check against (a scoped-down
   version - reconciling against the last dispatched payload rather than
   B6's model - could land earlier if this turns out to be urgent before
   B6 is ready). Device online/offline tracking (the former B11) already
   shipped (`CHANGELOG.md` v0.0.41), so E17's device-liveness check (and
   the task-timeout sweep's own guess, `CHANGELOG.md` v0.0.31) now has a
   real signal to correlate against instead of guessing from task silence
   alone.
   **E18** (graceful/minimal-diff apply - see its entry) is a natural
   follow-on to this cluster: apply only what changed instead of a full
   `network restart` on every SSID rename.
4. **C10** - decision (SSE vs. WebSocket) best made before the rest of
   D11 starts rather than bolted on after.
5. **D11** - the remaining WebUI scope, once its dependencies are in place.
6. **B13** - can be picked up opportunistically in parallel; it
   doesn't block the critical path above (it needs your product-design input
   before an agent can pick it up, but doesn't block anything else either).
7. **B14** - the remaining per-client Wi-Fi tracking (hashed MACs,
   connect/disconnect events, the track view - the count + signal aggregate
   already shipped, `CHANGELOG.md` v0.0.45); needs your scoping (privacy,
   retention) first. Independent of the critical path above.
8. **B15** - installed packages and services for fleet-wide (security) queries;
   needs your scoping first (which security questions matter, where vulnerability data comes from).
9. **B16** - minimal firewall (block inbound to the device); needs your decision on
   what stays reachable (SSH, ping, management networks). Follows B6's settings-kind
   pattern, so it can reuse the group forms and the apply/verify path as they are.
10. **B17** - service management; builds on B15 (the service list), then only needs
    the reboot-style endpoint and a list in the WebUI. Needs your decision on which
    services are protected.
11. **A9** - Prometheus exporter; independent and small to start (process, database,
    broker, jobs), so it can be picked up whenever troubleshooting hurts.
12. **A10** - the apk repo as a system setting: the public/custom-mirror half
    already shipped (`CHANGELOG.md` v0.0.75); what remains is the
    controller-hosted mirror (bundling the agent package into the image) and a
    possible dependency mirror - decide first how offline devices have to be.
13. **A7** / **A8** - release/architecture coverage and the agent follow-ups;
   independent of everything above - pick them up once the supported-release window
   is decided, or when a device in the field needs one of the A8 points.
14. **A5** - deliberately last: unlike everything above, it's not closing a
    gap against `Vision.md` - there's nothing to build until a
    reverse-proxy/multi-instance deployment topology is actually chosen.
15. **B19 -> B20** - device log ingestion then health state (health's "error
    logs" signal depends on B19); a natural pair to pick up together, and health
    gives the device-list an at-a-glance signal for almost no user-facing work.
16. **D12** - the device-detail page addition (raw config viewer) is small, mostly read-only, and independent of the B6/E14 critical
    path - a good incremental win while that design settles (D12's uptime graph
    and D13's onboarding-blob field already shipped, `CHANGELOG.md` v0.0.45;
    B25's change-group, v0.0.61).
17. **B24** - advanced wireless options: a small extension of the existing
    wireless settings kind, but needs your product decision on which options to
    surface first (B23's network/VLAN names shipped in `CHANGELOG.md` v0.0.45).
18. **B21** - the remaining firmware *availability* items (per-model release
    availability and the "very old" threshold); version reporting and the update
    check already shipped (`CHANGELOG.md` v0.0.45/v0.0.67), and the upgrade flow
    itself (the former B22) shipped in `CHANGELOG.md` v0.0.75.
19. **B14 -> D14** - Wi-Fi client tracking (hashed MACs, connect/disconnect
    events, the track view) feeds the map's coverage view; the maps data model
    (placements, regions) is its own chunk of work. Needs your scoping first.
20. **F1 -> F3 -> F4** - multi-user auth and roles (SAML/LDAP groups -> read-only/
    operator/admin -> group-scoped roles); needs your IdP and permission-matrix
    decisions first. Independent of the B6/E14 critical path.
21. **F2** - per-user API keys carrying the same roles/scope (F3/F4); can land once
    F3 exists, or alongside it if keys only need the role model to be defined.
22. **A11** - monitoring status API; small, read-only and independent, so it can be
    picked up whenever an external monitoring tool needs it (ideally after F4 so the
    group scoping carries over).
23. **B26** - cron-job management; a natural follow-on to B17 (reuses the
    endpoint shape once service management exists), so it is cheap after B17.
24. **B27** - root password management; needs your scoping (generation/scope/
    exclusions), then reuses the system settings kind + apply/verify path as-is.
25. **B28** - raw/extra config options; depends on B6's template/rendering (raw
    pairs must merge into the same render path), so it slots in once B6/E14 give
    config a real desired-state to render against.
