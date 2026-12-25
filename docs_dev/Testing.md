# DEV Testing

Docker & the docker-compose-plugin are required for running the containerized tests.

Tests depend on the dev-certificates! Initialize them via: `bash scripts/dev/init_dev.sh`

----

## LLM/AI Test-Tools

For the AI-environment see: /workspace/dev/llm/DockerfileOpenCode

DEV-Utils:

* Podman to test-run single containers
  * use "--network=host"
  * run containers that generate files on inside the /workspace/ with the same UID/GID as outside
* Lua 5.4 (interpreter + `luac5.4`, matching what lua-eco runs) for the client-side agent code; the agent's own tests run inside the OpenWrt containers under `eco`
* Go
* Python3-PIP with active VENV
* Curl, JQ, Git, Yamllint
* NodeJS

----

## Overall

```bash
bash ./scripts/dev/test_all.sh

# or to show the output of all tests:
bash ./scripts/dev/test_all.sh -v
```


----

## Unit Tests

### Server-Side: Backend

```bash
bash ./scripts/dev/test_unit_backend.sh
```

### Server-Side: Frontend (WebUI logic)

The pure logic behind the WebUI (`server/frontend/src/lib/*.test.ts`): online / contact-lost / offline state from the heartbeat age, the search and multi-select filters, relative timestamps, and the polling helper (no overlapping requests, pause while the tab is hidden). Node's built-in test runner executes the TypeScript directly, so there is no extra test framework; the components themselves are covered by the WebUI end-to-end test below.

```bash
bash ./scripts/dev/test_unit_frontend.sh

# or, with a local Node 24, from server/frontend/:
npm test
```

### Client-Side: Agent Service

The agent (`controller-agent.lua`) and its JSON module run on lua-eco's Lua 5.4 interpreter, so these tests run under `eco` inside the throwaway OpenWrt userland per release - i.e. against that release's real lua-eco (25.12.x: 3.x, snapshot: 4.x): real `eco.sys.exec`, real shell commands and files; only MQTT and ubus are faked. Includes regression tests for a lua-eco 3.x bug (a child's exit notification is lost when its stdout is read before `wait()`), the output cap, persisted end-events, and message shapes.

```bash
bash ./scripts/dev/test_unit_client_service.sh

# one release:
OPENWRT_RELEASES="25.12.6" bash ./scripts/dev/test_unit_client_service.sh
```

### Client-Side: Agent Cleanup Script

```bash
bash ./scripts/dev/test_unit_client_cleanup.sh
```

### Client-Side: Agent Bootstrap Script

The first-boot bootstrap/reinstall script (`controller-agent-bootstrap.sh`) runs on a host shell, with `apk`/`ip`/`logger` stubbed by fake executables on `$PATH` (so the OpenWrt-specific tooling isn't required). It covers the no-op-when-installed path, the unpinned `apk add controller-agent` install, retry-then-fail, the bounded network wait, and the self-hosted repo CA re-injection (idempotent, and a no-op without a repo CA).

```bash
bash ./scripts/dev/test_unit_client_reinstall.sh
```

### Client-Side: MQTT Module (`controller-agent-mqtt.lua`)

The module that hides lua-eco's version differences from the agent (CHANGELOG.md v0.0.43). Runs under **Lua 5.4** (the interpreter lua-eco uses - the same one the agent's own unit tests above run under). lua-eco is replaced by a fake with virtual time, so reconnect backoff, the offline queue and its limits, ack tracking, the ack-timeout and stuck-connect watchdogs, the heartbeat, DNS-vs-IP handling and both eco API shapes are tested deterministically in milliseconds. The real lua-eco 3.x/4.x behavior is covered by the network and TLS integration tests below.

```bash
bash ./scripts/dev/test_unit_client_mqtt.sh
```

----

## Integration-Tests

The "Server-Side: Config Templates" and both "Client-Side" tests below share one throwaway, real OpenWrt userland Docker image (built by `client/test/build_openwrt_rootfs_image.sh` + `client/test/Dockerfile.openwrt-rootfs`) rather than each building their own copy - built once, reused by all three.

### OpenWrt releases

The unit-client, network and TLS suites run several releases **in parallel** by default: each release gets its own controller, device, proxy, containers and ports (base ports + 10 per release), the controller is compiled once, and each release's output is printed when it finishes - so wall-clock time is roughly that of the slowest release, not the sum. Until then a status line per unfinished release (its current scenario) is printed every 30 s (`NET_PROGRESS_SECONDS`); the network suite alone takes about 6-7 minutes, mostly the two 60 s soak phases. `PARALLEL=0` runs them one after another and shows everything live (small machines, or to read a single log top to bottom). The compose-based e2e suite cannot overlap (fixed compose project and ports) and always runs one release at a time.

By default these suites run against the OpenWrt *snapshot* userland. What real devices ship differs per release (e.g. 25.12.x carries `lua-eco` 3.x, the snapshot 4.x - see CHANGELOG.md v0.0.43), so every suite that builds its rootfs through `build_openwrt_rootfs_image.sh` can be pointed at a release:

```bash
OPENWRT_RELEASE=25.12.6 bash ./scripts/dev/test_integration_device_config_templates.sh

# all device-side suites across all releases, one summary table:
bash ./scripts/dev/test_device_release_matrix.sh
OPENWRT_RELEASES="25.12.6" SUITES="network tls" bash ./scripts/dev/test_device_release_matrix.sh
```

Each release gets its own cached image (`localhost/owrt-controller-test-rootfs-<release>:local`; the snapshot keeps the original shared tag). `test_integration_e2e_device.sh` is release-aware now too: it builds its device image from the same apk-based rootfs (`client/test/build_openwrt_rootfs_image.sh`, `OPENWRT_RELEASE`).

### End-to-End Tests (Device)

```bash
bash ./scripts/dev/test_integration_e2e_device.sh
```

### End-to-End Tests (WebUI)

Drives the real embedded WebUI (built + served by the `api` container itself,
`server/backend/web`) in a real, throwaway headless-Chrome container (via
Podman, `--network=host`) using WebdriverIO - login, group/device creation,
task dispatch, logout. See `test/e2e-webui/README.md`.

```bash
bash ./scripts/dev/test_integration_e2e_webui.sh
```

### Server-Side: Backend

Containerized, in-process suite (`server/backend/test/integration/`), run against both the SQLite and Postgres backends - see `backend.md`'s "Tests" section for details.

```bash
bash ./scripts/dev/test_integration_backend.sh
```

### Server-Side: Config Templates

Renders `internal/configtemplate.Cases` (the main hardware shapes `internal/config/openwrt_models.OpenWRTModel` distinguishes - DSA-style single/multi-NIC, swconfig-style with a switch chip) via `server/backend/test/configtemplates/gen`, then validates every rendered network/system/wireless/usteer config file with the real `uci` binary inside a throwaway, real OpenWrt userland container - not just that `text/template` executes without error, but that the *output* is actually well-formed UCI a real device would accept.

```bash
bash ./scripts/dev/test_integration_device_config_templates.sh
```

### Client-Side: Network Failures (MQTT layer)

Runs a simulated agent (`test/network/fixtures/agent_sim.lua`, using only the `controller-agent-mqtt` abstraction) against the **real controller** (built from source and started on the host with the dev PKI), on a real OpenWrt userland per release - so each release's own `lua-eco` version (25.12.x: 3.x, snapshot: 4.x) is what gets tested. A fault-injecting TCP proxy (`test/network/fixtures/fault_proxy.py`) sits between agent and controller to simulate a hard drop (FIN/RST), a silent drop (dead link, no FIN/RST) and a peer that accepts TCP but never answers TLS. Asserts that the agent queues replies made while offline, notices dead links, reconnects, and is usable again. See the script's header for the lua-eco behaviors this guards against.

The **soak** scenario is the memory guard: a generator publishes QoS1 messages nonstop (tiny ones, then large ones, alternating) while the link is down for `SOAK_SECONDS` (default 60) and then while it flaps for the same time. It asserts that the offline queue never exceeds its caps (200 messages / 256 KiB) and that both caps were really reached, that process RSS and the live Lua heap stay flat within each phase (`SOAK_MAX_GROWTH_KB` 1024, `SOAK_MAX_LUA_GROWTH_KB` 512; absolute ceiling `SOAK_MAX_RSS_KB` 12288), that the agent process never restarts (a restart would hide a leak), and that it drains the queue and works afterwards. Typical numbers: RSS about 3 MB throughout, growth within a phase under 30 kB.

It runs against the real `client/package/controller-agent/files/usr/sbin/controller-agent-mqtt.lua`. Takes roughly 7 minutes with the releases running in parallel; needs `go`, `curl`, `jq`, `python3` and podman/docker.

```bash
bash ./scripts/dev/test_integration_device_network.sh

# subset:
OPENWRT_RELEASES="25.12.6" SCENARIOS="hard-drop silent" bash ./scripts/dev/test_integration_device_network.sh
```

### Client-Side: TLS Server Authentication

Restarts the **real controller** with a crafted server certificate per case (signed by the dev sub-CA, so the chain is the real one) and checks, per release's own `lua-eco`, whether the simulated agent connects or rejects: valid cert by hostname and by IP, a CA-signed cert for another hostname or without a matching SAN, a device-style (client-auth-only) cert presented as the server, an expired cert, and a cert from an unrelated CA. For every rejected server it also asserts the device never sent its credentials. `lua-eco` 3.x does not verify the hostname (documented limitation, reported as a WARN - safe only while the PKI invariant in `client/mqtt-module.md` holds); any other deviation from the expectation table in the script's header fails the test. Takes roughly 2 minutes per release.

```bash
bash ./scripts/dev/test_integration_device_tls.sh

# subset:
OPENWRT_RELEASES="25.12.6" CASES="san-mismatch expired" bash ./scripts/dev/test_integration_device_tls.sh
```

### Client-Side: Onboarding Decrypt

`apk/setup.sh` decrypts the onboarding config blob **without OpenSSL** (PBKDF2 in lua-eco + `uencrypt`; see `client/setup.md`). This test fetches a real onboarding command from the **real controller**, extracts the exact `decrypt_config` function that ships, installs the same transient packages `setup.sh` does into each release's rootfs, and checks: the blob decrypts and every field matches the API response (ids, key, all three PEMs); a wrong passphrase, an empty one, a non-base64 blob, a blob that is not encrypted, and a truncated blob each fail with a clear message and nothing on stdout; no OpenSSL package is ever installed. It also reports the key-derivation time and the disk cost of the tool chain. Runs releases in parallel; takes about 15 seconds.

```bash
bash ./scripts/dev/test_integration_device_decrypt.sh
```

### Client-Side: Setup

Builds the real apk package (needs the OpenWrt SDK image, i.e. a working Docker) and installs it into a throwaway OpenWrt userland. Five checks: install from a local file, install via a served feed, the full `setup.sh` onboarding flow (blob decrypt, cert/UCI layout, onboarding-only packages removed again, OpenSSL never installed), the disk budget in `device_requirements.txt` (`DISK=1MB`; currently ~0.8 MB), and a **failing** onboarding (wrong passphrase) that must leave nothing configured. The install checks also verify that the agent's lua-eco modules and every dependency of the package actually load.

```bash
bash ./scripts/dev/test_integration_device_setup.sh
```

### Client-Side: Cleanup Script

Installs the real apk package into a throwaway, real OpenWrt userland container and validates `controller-agent-cleanup.sh` end-to-end there (cron registration on install/removal on uninstall, task-file/config-backup retention) - under the container's real busybox `find`/`stat`, not just the host's bash/GNU coreutils the unit test runs under. Takes a couple of minutes (real elapsed-time waits, no fabricated timestamps - see the script's own header).

```bash
bash ./scripts/dev/test_integration_device_cleanup.sh
```

### Client-Side: Firmware Upgrade

Builds the real apk packages and runs the *container-faithful* parts of a firmware upgrade against a throwaway OpenWrt userland (a real flash/reboot can't be represented in a container): the agent's pre-flight (apk repo reachable + `controller-agent` available), `curl` download + `sha256sum` verify, `sysupgrade -T` refusing a deliberately invalid image, and the firstboot bootstrap script bringing the agent back from a local feed. The full upgrade orchestration is covered by the agent's Lua unit tests (`test-controller-agent.lua`).

```bash
bash ./scripts/dev/test_integration_device_upgrade.sh
```
