# Overview

Quick orientation for a fresh session. For the full picture read
[`Design.md`](Design.md) first - this file is just a map of where things
live and how far each part is along.

## What this is

A controller server-system that manages OpenWRT devices over encrypted MQTT
(mTLS, client-cert auth). Devices *pull* their tasks/config from the
server and *push* their heartbeat/stats to it. Device identity is the
server-assigned `connect_id` (see `Design.md`'s "Device Identity" section),
never hardware/MAC.

## Layout

```
Design.md              - the design doc. Read this first.
CHANGELOG.md            - one entry per shipped feature/session
Roadmap.md              - remaining tasks vs. Vision.md
Overview.md             - this file
Dockerfile              - the production image (WebUI + controller); examples/docker/ has the compose file
docs_dev/              - the rest of the developer docs, consolidated here:
                         backend.md (server architecture), client/ (agent,
                         mqtt-module and setup design notes), docs_dev/Config.md,
                         docs_dev/Install.md, docs_dev/Testing.md, docs_dev/Client-Side.md,
                         docs_dev/Troubleshooting.md, docs_dev/Contribute.md

client/                 - OpenWRT-side agent (Lua 5.4 on lua-eco). Implemented + unit-tested.
                            Its design notes (why the code is the way it is,
                            lua-eco 3.x/4.x pitfalls, limits, message flows)
                            live in docs_dev/client/ - not as comments in the
                            Lua files, because the package ships to every
                            device and those files carry only a one-line
                            pointer.
  package/controller-agent/   - the OpenWrt package (apk format, PKGARCH:=all):
                                init script, cleanup cron script, default UCI config,
                                controller-agent.lua (the agent's logic) +
                                controller-agent-mqtt.lua (the only file that
                                talks to lua-eco: hides its 3.x/4.x
                                differences, reconnect, offline queue,
                                dead-link watchdogs) + controller-agent-json.lua
                                (lua-cjson adapter), controller-agent-cleanup.sh
                                (hourly-cron safety-net purge of orphaned
                                task-files/config-backups, registered via the
                                package's postinst/prerm appending to/removing
                                from /etc/crontabs/root)
  Dockerfile.openwrt-sdk       - the real, current OpenWrt SDK (not the
                                stale `openwrt/sdk` Docker Hub image) +
                                host build deps, used by
                                scripts/build_device_package.sh
  test/                       - Lua unit tests (the agent runs under real lua-eco
                                inside the OpenWrt userland image; the mqtt
                                module under plain Lua 5.4 with a fake eco);
                                also build_openwrt_rootfs_image.sh +
                                Dockerfile.openwrt-rootfs - builds the
                                throwaway, real OpenWrt userland Docker image
                                every scripts/dev/test_integration_device_*.sh /
                                test_integration_device_config_templates.sh test
                                installs the real apk package into / renders
                                config against, shared by all of them rather
                                than each building its own copy
  setup.sh                    - the actual onboarding logic, fetched and run
                                by the short onboarding command server/backend's
                                onboarding package generates (curl + pipe the
                                encrypted config blob into it via `sh`). It is
                                generic - the repo URL, repo-signing pubkey and
                                agent compatibility line ride inside the blob,
                                so it decrypts first, then trusts the repo key,
                                registers the feed, `apk add controller-agent~<compat>`,
                                and lays out /etc/config/controller-agent + certs
                                (see internal/onboarding.BuildConfigBlob). apk
                                only - OpenWrt >=25 ships apk exclusively,
                                24.10-and-earlier opkg exclusively; opkg
                                support was dropped (see CHANGELOG.md)

server/
  example/                - REFERENCE ONLY: a separate Go+SvelteKit example project,
                           used purely as a style/structure template. Not part
                           of the controller.
  backend/                - the actual Go backend. See docs_dev/backend.md
                           for details; summary below.
  frontend/               - the WebUI (Roadmap.md's D11): SvelteKit 2 + Svelte 5
                           (runes) + TypeScript + Tailwind v4, built via
                           `npm run build` (adapter-static) straight into
                           server/backend/web/dist/ and embedded into the
                           controller binary itself (server/backend/web's
                           go:embed) - served same-origin alongside /api/*
                           and /a/*, no separate frontend-server
                           process/port the way server/example/'s reference
                           layout has (this project's single-binary goal,
                           CHANGELOG.md v0.0.8, applies here too). v1 scope:
                           login (exchanges an API token for a session),
                           device list/create/detail (onboarding-command
                           display, task dispatch + polled task history),
                           group tree (create/rename/delete), each
                           group's General settings, and the singleton
                           global system settings (the endpoint/port/
                           passphrase an onboarding command is built from -
                           warns in-page and via a nav icon when a required
                           one is missing, CHANGELOG.md v0.0.36). Network/system/
                           wireless config forms and stats dashboards are a
                           follow-up pass. For local iteration (hot reload)
                           it's served by dev/docker-compose.yml's
                           `frontend` service (Vite dev server, :5173)
                           against the same stack's `api` container; the
                           embed only picks up a fresh build after the Go
                           binary itself is rebuilt.

dev/                    - local dev fixture, now a full docker-compose stack:
  docker-compose.yml      an `api` container (public HTTPS API + embedded
                          MQTT broker - see server/backend/
                          internal/mqttservice.EmbeddedBroker), backed by
                          SQLite by default (dev/sqlite/) - Postgres is an
                          opt-in (OWC_DB_DRIVER=postgres) - plus a
                          `frontend` container (SvelteKit dev server, Vite
                          HMR on :5173, against server/frontend/ directly).
                          No reverse-proxy component at all - `api`
                          terminates both its own HTTPS listener and device
                          mTLS directly.
  certs/                  pre-generated dev CA/server/client certs (cmd/devcerts),
                          plus generate_apk_signing_key.sh (a separate,
                          unrelated EC keypair used to sign the client apk
                          package/repo-index - not part of the x509 PKI)

scripts/                - top-level scripts.
  client-package related: build_device_package.sh (builds the apk package +
                           signed repo index against client/Dockerfile.
                           openwrt-sdk, output to build/pkg/),
                           build_local_apk_repo.sh (sync the public mirror or
                           build a local agent apk repo),
                           publish_repo.sh (maintainer: publish apk/ to the
                           public mirror), test_client_package_install.sh
                           (builds it fresh and actually installs it in a
                           throwaway real OpenWrt userland container - both
                           from a local file and via a served custom feed),
                           test_unit_client_service.sh
   server/backend related: run_dev.sh (whole docker-compose stack: api + db
                            + frontend dev server), run_dev_device.sh (drops
                            you into a shell inside the real, apk-capable
                            OpenWrt userland image
                            client/test/build_openwrt_rootfs_image.sh builds,
                            so you can create a device in the WebUI yourself
                            and paste its real onboarding command in by hand;
                            its setup.sh fetch is transparently redirected to
                            a freshly-built local copy via
                            util_device_fake_curl.sh)

build/                  - gitignored build output (e.g. build/pkg/ from
                          build_device_package.sh). Not checked in.

scripts/dev/llm-container.sh / dev/llm/         - dev-container wrapper for running Claude
                                       Code against this repo. Tooling, not
                                       part of the product.
```

## server/backend (the Go backend)

One binary, one Go module (`controller`), see `docs_dev/backend.md`
for the full picture:

* **`cmd/controller`** - the whole server-side stack in a single process:
  the public HTTP API (entity onboarding via `POST /api/devices`,
  generic-task / config-update dispatch, status lookups) and the embedded
  MQTT broker (subscribes to every device's `tx/*` topics, persists what it
  sees) together. The API hands a task straight to the broker in-process -
  no internal HTTP hop between them.

Key internal packages: `internal/pki` (self-signed CA, **ECDSA/P-521** CA keys / P-384 leaf keys,
issues one client-cert per device at onboarding), `internal/onboarding`
(builds the copy-paste onboarding command), `internal/db` (SQLite by
default, Postgres as an opt-in, both via GORM - devices + tasks + the
`User`/`APIToken`/`Session` auth tables below), `internal/apiserver` +
`internal/mqttservice` (HTTP handlers / embedded broker wiring / the
in-process `Publisher` that replaces the old internal API↔mqtt-service
handoff).

**Auth**: DB-backed users, API tokens and browser sessions
(`internal/apiserver/auth`, `Roadmap.md` D12/F2/F3) replace the old single
static bearer token. A `User` row carries a role
(`admin` / `read-write` / `read-only`, enforced in `AuthMiddleware`) and an
Argon2-hashed password; the very first `admin` user is seeded from
`OWC_INITIAL_ADMIN_PWD_HASH` at first startup (the controller hard-fails at
boot if that's unset/invalid and no user exists yet - no more "auth
disabled" fallback). Users log in to the WebUI with username + password
(`POST /a/session`, `sid`+`csrf` cookies, same session/CSRF-header pattern
`server/example/`'s reference project uses); per-user API keys (UUID4,
hashed `APIToken` rows) are created via `POST /a/token` once logged in.
The WebUI itself never holds a raw key day-to-day - it exchanges its
username+password once for a browser session; scripts/CI can present a raw
key directly as `Authorization: Bearer <token>` on `/api/*` without ever
touching cookies.

`templates/device/{network,system,wireless}/default.go.tmpl` - Go
`text/template`-syntax OpenWRT config-file templates for the abstracted,
per-group settings model (`Roadmap.md`'s B6; see `internal/types/
device_*_settings.go`), rendered by `internal/configtemplate` (`Render*`)
and validated by `scripts/dev/test_integration_device_config_templates.sh`.
Wiring render->dispatch into the config-update path is still open - see
`Roadmap.md`'s B6/E14 entries.

Tests: unit tests throughout (`scripts/unit_test.sh`, no external deps) plus
a containerized integration suite (`test/integration/`, needs Docker - runs
against both SQLite and Postgres, plus the same in-process embedded MQTT
broker the backend uses in production, and a simulated MQTT agent standing
in for `client/package/controller-agent/files/usr/sbin/controller-agent.lua`).

Run everything: `dev/docker-compose.yml` (see "Run (dev)" in
`docs_dev/backend.md`).

## State of things (see CHANGELOG.md for detail)

**Done:** client agent (LUA, fully implemented + unit-tested); Go backend
(devices/onboarding/PKI, generic-task + config-update + firmware-upgrade
dispatch, heartbeat ingestion, task status tracking, unit + integration tests,
full stack containerized); a controller-side firmware-image registry
(fetch-from-firmware-selector / upload, cached + sha256-verified, served to
devices over a dedicated device-facing HTTPS listener); the firstboot reinstall
hook that brings the agent back after `sysupgrade`; DB-backed API-token +
session auth; a first WebUI (see `server/frontend/` above) covering devices,
groups, General settings, global system settings, and the Firmware tab.

**Not done / known gaps:**
* The WebUI has the group-level network, wireless, system and SSH forms and the
  stats charts, but no per-device settings overrides (static IPs aside) and
  no dispatch-on-save; status is still polling-only (`Roadmap.md`'s C10, a
  real push mechanism, isn't built).
* opkg (24.10-and-earlier OpenWrt) support was dropped entirely in favor
  of apk - see CHANGELOG.md if an existing pre-25 fleet ever needs
  onboarding again.
