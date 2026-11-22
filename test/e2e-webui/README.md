# WebUI End-to-End Tests

Drives the real embedded WebUI - the actual SvelteKit build
(`server/frontend`), embedded and served by the `api` container itself
(`server/backend/web`), same as production - in a real, throwaway
headless-Chrome container, exactly the way an admin would click through it
in a browser. This is different from `test/e2e/` (which onboards a real
containerized `controller-agent.lua` and exercises the device-facing MQTT
path): this suite never connects a real device - it's testing the
WebUI-to-API integration (login, forms, tables, polling), not device
connectivity, which is already covered separately.

## What it checks

`test/specs/webui.spec.js`, one continuous flow against a fresh browser
session:

1. An unauthenticated visit to `/` redirects to `/login`.
2. Logging in with the dev admin credentials (`admin` /
   `dev-admin-password`, see `docs_dev/backend.md`) lands on `/devices`.
3. Creating a group shows it in the group tree.
4. Creating a device shows its one-time onboarding blob (the raw base64
   config, with its own copy button, never shown again) and the device
   itself in the device list.
5. The device list's search filters the table and a non-matching query
   empties it and offers Reset, which restores it.
6. The device detail page renders the new per-device fields (Firmware
   Version, Wireless clients, Model) and starts with the Statistics card
   collapsed - clicking Show renders its charts (incl. the Uptime
   sawtooth), Hide collapses them again.
7. The group's Network settings save a VLAN with a name and description
   (the B23 labels - controller-side metadata, never rendered into UCI).
8. The group's Wireless settings warn that no country code is set, save a
   country code override, and add an open Wi-Fi network.
9. The group list renames the group and deletes it (the native
   `prompt()`/`confirm()` are stubbed in-page - headless Chrome auto-dismisses
   them without exposing a dialog to WebDriver).
10. Logging out returns to `/login`.

No agent ever connects in this suite, so no task ever reaches a terminal
status and no monitoring values ever populate the charts/columns - the
empty placeholders are the correct, checkable state (a real connected
device is covered separately by `test/e2e/`).

## Running

```bash
bash scripts/dev/test_integration_e2e_webui.sh
```

Requires `docker` (for the dev stack, same as `test/e2e/`), `podman` (for a
throwaway `selenium/standalone-chrome` container - see `docs_dev/Testing.md`'s
Podman conventions), `curl`, `jq`, `node`/`npm`.

The wrapper script: builds the frontend (`server/frontend` ->
`server/backend/web/dist`), brings up `dev/docker-compose.yml` with a
**dedicated SQLite DB** (`OWC_SQLITE_PATH=/data/e2e-webui.db`, removed
each run so it always starts from a clean first-start - the manual-testing
`dev/controller_sqlite.db` is left untouched), starts the browser container
via Podman with `--network=host` so it can reach the stack's
`https://localhost:8443` listener directly, `npm install`s this directory,
then runs the WebdriverIO suite with `ADMIN_USERNAME`/`ADMIN_PASSWORD` set to
the same admin credentials the stack's `api` container was started with
(`dev/docker-compose.yml`'s `OWC_INITIAL_ADMIN_PWD_HASH` default password is
`dev-admin-password`, overridable the same way that variable already is).
Everything started is torn down on exit, success or failure.

## Files

* `wdio.conf.js` - points at the already-running Selenium instance
  (`SELENIUM_HOST`/`SELENIUM_PORT`, default `localhost:4444`) - no
  driver-management `services` entry, since the wrapper script owns that
  container's lifecycle, not WebdriverIO itself. `acceptInsecureCerts:
  true` is required for Chrome to accept the stack's self-signed dev
  certificate.
* `test/specs/webui.spec.js` - the flow above. Reads `ADMIN_USERNAME`
  (default `admin`) and `ADMIN_PASSWORD` (default `dev-admin-password`) from
  the environment, plus `WEBUI_BASE_URL` (default `https://localhost:8443`,
  matching the dev stack).
