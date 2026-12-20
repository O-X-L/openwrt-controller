# Contribute

How to develop on this repository: the manual version bumps to make, a quick
build/run/test overview, and where the other docs live.

## Versioning — bump these by hand

There is no automated versioning. Two independent "lines" are versioned by
hand, and each has more than one place to update:

### Controller service (the backend binary)

| File | Format | Purpose |
|---|---|---|
| `server/backend/VERSION` | `N.N.N` | Baked into the image at build time (read by both Dockerfiles), reported on `GET /healthz` and shown in the WebUI header. |
| `CHANGELOG.md` | `## vN.N.N - …` | The human-readable change log. |

Bump **both together**: the `VERSION` file is the same number minus the `v`
that the changelog's header uses. A stale `VERSION` file makes every build
report the wrong version.

### Controller-agent (the OpenWrt device package)

| File | Format | Purpose |
|---|---|---|
| `client/package/controller-agent/Makefile` | `PKG_VERSION:=N.N.N` (and `PKG_RELEASE:=N`) | The apk package version; the Makefile also writes it to `/usr/lib/controller-agent/version` on the device. |
| `server/backend/internal/agent/agent.go` | `ExpectedVersion = "N.N.N"` | The version the backend *expects* devices to run - used to classify each device's reported agent version (`up-to-date` / `update-available` / `outdated` / `very-old`). |

Bump **both together**: the backend's `ExpectedVersion` must equal the
Makefile's `PKG_VERSION`, otherwise every device is mis-classified against the
wrong "should-be" version.

The controller service version and the agent package version are independent of
each other - a backend release does not imply an agent release (and vice versa).

## Build, run, test

The dev stack is Docker-based:

```bash
scripts/dev/init_dev.sh    # first time: generate dev certs (tests depend on them)
scripts/dev/run_dev.sh     # build + start the api + frontend containers
```

Direct (non-container) iteration:

```bash
# backend
cd server/backend
go build ./...
go test ./...

# frontend (WebUI logic; Node 24)
cd server/frontend
npm test        # unit tests (Node's built-in test runner)
npm run check   # svelte-check (types + template errors)
npm run build   # production build into server/backend/web/dist
```

Full test suite: `scripts/dev/test_all.sh` (see `Testing.md` for the individual
unit/integration/e2e scripts and what each covers).

## Agent apk repo (device onboarding)

Devices onboard from the project's public apk repository by default. For a
self-hosted/offline repo, `scripts/build_local_apk_repo.sh sync` mirrors the
public packages, or `build_local_apk_repo.sh build` builds them from source
(calls `build_device_package.sh`). Maintainers publish to the public repo with
`scripts/publish_repo.sh`. See `docs/source/usage/local_apk_repo.rst` and
`Install.md` for the full onboarding flow.

## Admin password helpers

```bash
scripts/hash-password.sh               # -> Argon2 hash for OWC_INITIAL_ADMIN_PWD_HASH
scripts/admin-password-reset.sh        # reset the admin password directly in the DB
```

## Conventions

* **CHANGELOG** - one entry per shipped feature/session (not per commit); fold
  in-flight fixes back into the still-open entry at the top. See the header
  comment in `CHANGELOG.md`.
* **Auth** - roles are `admin` / `read-write` / `read-only`, enforced in
  `server/backend/internal/apiserver/middleware.go`. Read-only users can still
  manage their own API keys.

## Repository layout

```
server/backend/    Go backend: HTTPS API + embedded MQTT broker + jobs
server/frontend/   SvelteKit WebUI (built into server/backend/web/dist)
client/package/    controller-agent: Lua agent + OpenWrt apk packaging
client/test/       agent tests (run under lua-eco in a throwaway OpenWrt userland)
scripts/           build/test/dev helper scripts
test/              e2e + integration test harnesses
dev/               dev docker-compose
install/           single-container install compose + .env.example
```

## Further reading

* `Design.md` - architecture and rationale.
* `Vision.md` / `Roadmap.md` - planned work (feature IDs referenced in code/comments).
* `Config.md` - every environment variable.
* `Install.md` - operator install/upgrade.
* `Troubleshooting.md` - diagnosing a running controller.
* `Testing.md` - the test suites in detail.
