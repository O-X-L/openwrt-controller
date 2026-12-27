# Onboarding script: `apk/setup.sh`

The script that turns a fresh OpenWrt device into a managed one. This document holds what used to be inline comments in
`apk/setup.sh` and `apk/update_repo.sh` - moved here because these scripts are downloaded by every device during
onboarding/re-pointing. See also [`agent.md`](agent.md) (what runs afterwards) and
[`../../Design.md`](../../Design.md) ("Client-Side").

## How it gets to the device

1. In the WebUI the user creates a device. The backend (`internal/onboarding.BuildOnboardingCommand`) builds **one
   shell command** for it:

   ```sh
   apk add curl && curl -sSL 'https://openwrt.internal:8444/setup.sh' -o /tmp/setup.sh && echo <blob> | sh /tmp/setup.sh
   ```

   `<blob>` is the device's config (`internal/onboarding.BuildConfigBlob`: `server`, `server_port`, `connect_id`,
   `connect_key`, the three PEMs - plus the repo URL, signing pubkey and agent compatibility line), gzipped and
   encrypted with the global onboarding passphrase.
2. `setup.sh` is **hosted** with the apk repo and is generic - nothing is baked in. The repo URL, signing pubkey and
   agent compatibility line ride inside the encrypted blob, so the command itself stays short and those values are
   hidden from casual tampering in transit.
3. Keeping this logic in a hosted script - instead of embedding it in the generated command - means the per-device command
   carries only what is truly device-specific (the blob), not the fixed apk-trust/feed setup every device needs
   identically.

The blob is the *transport* format; the passphrase protects the config **in transit**, before it reaches the device.

## What the script does

| Step | Detail |
|---|---|
| 1. Dependencies | `apk add coreutils-base64 coreutils-stty uencrypt-mbedtls lua-eco-hmac lua-eco-sha256` |
| 2. Blob | read from stdin (`cat`) |
| 3. Passphrase | from `$ONBOARDING_PASSPHRASE` if set, else prompted on the controlling terminal |
| 4. Decrypt | `decrypt_config` (below); fields parsed with `get_field` (`sed -n "s/^<name>=//p"`) |
| 5. Validate | `server`, `connect_id`, `connect_key` must be non-empty, else abort |
| 6. Repo + agent | writes the repo public key to `/etc/apk/keys/controller-agent.pem`, the feed to `/etc/apk/repositories.d/controller-agent.list`, `apk update`, `apk add controller-agent~<compat>` |
| 7. Write | `ca.crt`, `client.crt`, `client.key` (mode 600) under `/etc/controller-agent/certs/`; `/etc/config/controller-agent` (mode 600) |
| 8. Start | `/etc/init.d/controller-agent enable` + `start`, writes `/etc/controller-agent/.timestamp-onboarding.txt` |
| 9. Cleanup | the `EXIT` trap removes the transient packages |

Decrypting (step 4) happens **before** the package is installed (step 6), so a wrong passphrase leaves the agent
**not installed at all** - nothing is written to `/etc/config/controller-agent`, no certs, no package.

Note what the package install itself does: OpenWrt's standard `default_postinst` (`/lib/functions.sh`, run for every
package) **enables and starts** each init script a package ships (`"$i" enable` - unless it is an upgrade - and then
`"$i" start`). So by the time `setup.sh` writes the real config, `controller-agent` was already started once with the
still-empty default config; the explicit `enable` + `start` at the end restarts it with the real config.

## Firmware upgrades

`sysupgrade` writes a new firmware image and keeps only a backup of config files: what `/etc/sysupgrade.conf`
and `/lib/upgrade/keep.d/*` list, plus changed config files of installed packages. Packages installed afterwards (the
agent and its lua-eco dependencies) are **not** reinstalled - `sysupgrade -k` only saves a list of them.

A separate **`controller-agent-bootstrap`** package (a hard dependency of `controller-agent`, installed
automatically with it) owns everything that must survive the flash. Keeping this hook out of the agent
package itself is deliberate: removing/reinstalling/upgrading `controller-agent` then never touches the
thing responsible for bringing it back. The bootstrap package is **not version-pinned** - its latest
version is always safe to install.

The bootstrap package ships `/lib/upgrade/keep.d/controller-agent-bootstrap`, so the device keeps its identity:

* `/etc/config/controller-agent` (server, `connect_id`, `connect_key`)
* `/etc/controller-agent/certs/` (the device's certificates, plus `repo.ca.crt` for a self-hosted repo)
* `/etc/apk/keys/controller-agent.pem` and `/etc/apk/repositories.d/controller-agent.list` (the repo `setup.sh` set up)
* `/etc/init.d/controller-agent-bootstrap` (the reinstall init script below)
* `/etc/rc.d/S98controller-agent-bootstrap` (its enabled-state symlink, so it still runs on the first boot after the flash)
* `/usr/sbin/controller-agent-bootstrap.sh` (the reinstall script itself)

`/etc/apk/world` is deliberately **not** kept: it holds the *old* firmware's `base-files=` and `kernel=` version pins,
and keeping it across a `sysupgrade` makes those stale pins conflict with the new image's packages, breaking any later
`apk add` (`world[base-files=...]` / `world[kernel=...]` "breaks" errors). The new image's own world file is used
instead, and the reinstall re-establishes the agent with a plain `apk add controller-agent` (latest version - the
controller re-pins its compatibility line afterwards through the apk-pin task).

`/etc/ssl/certs/ca-certificates.crt` (the system CA bundle, owned by the `ca-bundle` package) is also deliberately
**not** kept. Keeping it would freeze the bundle at onboarding time, so the new firmware's updated bundle (newly
added/rotated root CAs) never reaches the device - which eventually breaks `apk update` against the official OpenWrt
feeds with `certificate is self-signed or not signed by a trusted CA`. The agent's own TLS never depended on it (the
MQTT broker and firmware downloads pin `/etc/controller-agent/certs/ca.crt` explicitly), and the default (public) apk
repo is served with a publicly trusted certificate, so nothing internal needs to be trusted there either. A self-hosted
repo served with an internal/self-signed CA is handled the same way: onboarding persists that CA to
`/etc/controller-agent/certs/repo.ca.crt` (which *is* kept), and the firstboot reinstall re-injects it into the fresh
bundle before `apk update` (see `apk/update_repo.sh` for re-trusting it manually after a key/cert rotation). Because
that file is a trust anchor it is written root-owned with mode `600`, and its directory
`/etc/controller-agent/certs/` is root-owned `700`, so an unprivileged user can neither replace it nor even list the
directory's contents.

The rest of `/etc/controller-agent/` is deliberately not kept: task files, config backups and staged files belong to
the old firmware - a leftover config task file would make the reinstalled agent run its recovery (verify, maybe roll
back to the old firmware's backups). End-events not yet acknowledged at upgrade time are lost; the server marks those
tasks `timed_out`.

The reinstall itself runs as an **init script**, `/etc/init.d/controller-agent-bootstrap` (kept across the flash),
rather than a `uci-defaults` hook: `uci-defaults` runs in `preinit`, *before* the network is up, so a network reinstall
there only times out and stalls the boot. Its enabled state is kept too - the `/etc/rc.d/S98...` symlink is listed in
`keep.d` (a `uci-defaults` hook would not work here: `default_postinst` runs and deletes every `/etc/uci-defaults/`
script at package-install time, so one could never survive to a later `sysupgrade`). On the first boot after a
`sysupgrade` the init script runs with `START=98` - after the
network (`S20network`), before the agent (`S99`) - waits for a default route, re-injects a self-hosted repo's CA from
`/etc/controller-agent/certs/repo.ca.crt` into the fresh system CA bundle (idempotently - it detects an already-present
copy by matching the cert's first base64 body line), then retries `apk update && apk add controller-agent` (backoff,
bounded attempts). On success `default_postinst` enables + starts the agent and it reconnects as the **same** device
(no new onboarding - the repo feed still verifies because the default/public repo uses a publicly trusted certificate).
On repeated failure it logs a marker via `logger` (see `logread`); the init script stays enabled and simply retries on
the next boot.

The init script is a **procd service** (`USE_PROCD=1`) with two entry points. Its `start`/boot path runs the
reinstall-only mode at `START=98` (see above); its `upgrade` action is the on-demand, controller-driven agent upgrade.
Because the init script launches through procd, the `upgrade` process runs in procd's own process group - outside the
scope of the agent that dispatched it - so the `/etc/init.d/controller-agent restart` at the end (which loads the newly
installed agent version) does not kill the process driving the upgrade. The `upgrade` mode frees RAM first -
but only when required (`free_ram_if_required`: stop `/etc/init.d/uhttpd` + `wifi` when `MemAvailable` is below
`FREE_RAM_THRESHOLD_KB` (default 20480 = 20 MiB) or the 1-min load is at/above `CPU_LOAD_THRESHOLD` (default
0.7) times the core count, restored afterwards) - then runs `apk update && apk upgrade controller-agent`, and
only restarts the agent when the installed version actually changed. The load threshold scales with the core
count (load/cores is the utilization fraction), so `0.7` is ~70% busy on a 1-core device but only ~18% on four
cores - with enough free RAM and CPU the agent upgrade does not drop Wi-Fi for nothing.
The *unconditional* `free-ram`/`restore-ram` helpers are shared with the agent's firmware-upgrade path (see
[`agent.md`](agent.md) "System upgrade"), which always frees RAM before downloading an image into `/tmp`. The bootstrap's own `postinst` only
*enables* the init script and deliberately does **not** `start` it: at install time it would otherwise run inside the
very `apk` transaction that is still installing `controller-agent` (this package is its dependency), re-running `apk`
from within `apk` against a half-installed agent.

The bootstrap package also ships `/usr/lib/controller-agent-bootstrap/version` (its `PKG_VERSION`), which the agent
reports in its heartbeat (`bv`) so the controller can show which bootstrap version a device runs.

`sysupgrade -l` on a device lists what would be kept. Devices onboarded with an agent older than 1.1.1 need the
package upgraded first (`apk update && apk upgrade controller-agent`) for the list to exist.

### Why `coreutils-stty`

busybox's own `stty` applet is not guaranteed on every OpenWrt build (confirmed missing on at least one real target).
Without it the passphrase prompt fails outright (`stty: not found`) instead of degrading gracefully, so it is installed
unconditionally rather than on demand.

### The passphrase prompt

stdin is the piped config blob (already fully consumed by `cat`), not a terminal - a plain `read` would see EOF at once,
whether or not an operator is sitting at a terminal. The passphrase is therefore read from the **controlling terminal**
(`/dev/tty`, with `stty -echo`). `ONBOARDING_PASSPHRASE` lets the script be driven non-interactively - the integration
tests have no TTY - without touching the interactive path real operators get.

## Transient packages and the cleanup trap

`TRANSIENT_PKGS` (`curl`, `coreutils-base64`, `coreutils-stty`, `uencrypt-mbedtls`, `lua-eco-hmac`, `lua-eco-sha256`) are
needed only while onboarding. An `EXIT` trap removes them and cleans the apk cache - **on failure too**, so a wrong
passphrase does not leave them behind. The agent's own dependencies (lua-eco included) are not in the list.

## Decrypting the blob without OpenSSL

`decrypt_config <base64 blob> <passphrase>` prints the decrypted, gunzipped blob on stdout; on failure it prints the
reason on stderr and returns non-zero (nothing on stdout).

**Format.** The blob is the container format of `openssl enc -aes256 -pbkdf2 -a`: `"Salted__"` + 8-byte salt +
AES-256-CBC ciphertext, key and IV from PBKDF2-HMAC-SHA256 with 10,000 iterations, as written by the backend's
`internal/util.EncryptAES256OpenSSL`.

**Why not the `openssl` CLI.** It pulls `libopenssl3` (~6.3 MiB) onto the device - even if only transiently during
onboarding, on a device that is already tight on disk, and it defeats the agent's move to lua-eco/mbedTLS (CHANGELOG.md v0.0.43).
`mbedtls-util` cannot be used either: it only ships `cert_req` and `gen_key`.

**How it works instead.**

1. `base64 -d` turns the argument into the binary blob (error: `not valid base64`).
2. A small lua-eco script (written to a temp dir, run with `eco`) checks the `Salted__` magic and derives 48 bytes with
   PBKDF2-HMAC-SHA256 using `eco.hash.hmac` + `eco.hash.sha256`: 48 bytes = 32 (AES-256 key) + 16 (IV) = two SHA-256
   blocks. It writes the raw ciphertext to a file and prints key and IV as hex.
3. `uencrypt -d -c aes-256-cbc -k <key> -i <iv>` (mbedTLS, ~11 KiB) decrypts, `zcat` gunzips.
4. An empty result means a wrong passphrase (a wrong key yields garbage that is not gzip data):
   `could not decrypt the onboarding config - wrong passphrase?`

**Error messages.** not valid base64 / not an encrypted blob (no `Salted__` magic) / no passphrase given / wrong passphrase
or truncated blob.

**Secrets on the command line.** The passphrase reaches the lua-eco script through the *environment*, not argv (argv is
world-readable in `/proc`). `uencrypt` can only take key and IV on its command line, so the derived key and IV are visible
to other local processes for the few milliseconds it runs. Accepted: the blob only protects the config in transit, the
operator already holds both blob and passphrase, and the previous `openssl enc -k <passphrase>` exposed the passphrase
itself.

**Cost.** PBKDF2 in lua-eco takes about 0.15 s on x86; on a small MIPS router expect seconds (not measured on hardware).
It runs once per onboarding, before the agent starts. Disk: the old tool chain (`openssl-util`) needed ~7.5 MB, the new one
~0.5 MB - most of which is lua-eco itself, which stays for the agent.

## Patching for tests and the dev device

`setup.sh` is generic and carries no baked values, so there is nothing to
substitute at build time: the repo URL / pubkey / compat line come from the
decrypted onboarding blob. The two install paths (`install_from_repo` /
`install_from_local`) are both defined in `setup.sh` and selected by argument 1:
`sh setup.sh` installs from the repo, `sh setup.sh local` (or
`sh setup.sh <path>.apk`) installs from a local file.

`decrypt_config` is extracted by name (`awk '/^decrypt_config\(\) \{/,/^\}$/'`) by
`scripts/dev/test_integration_device_decrypt.sh`, so it must keep its one closing brace at column 0 and no other line of the
function (including the embedded Lua script) may start with `}`.

## update_repo.sh

`apk/update_repo.sh` repoints an already-onboarded device's apk repository (signing key, URL and optional CA cert)
without touching the agent's identity, certs or config - e.g. after the repo moves or its key/cert rotates. Unlike
`setup.sh` it never touches the agent's identity and reads no onboarding blob.

    sh update_repo.sh <public|internal> <github|codeberg|oxl.app|<url>> [<repo-pubkey-b64>]

* `public` - a project-signed repo; the three public mirrors' URLs and the project's signing key are baked in
  (`sh update_repo.sh public github` / `codeberg` / `oxl.app`).
* `internal` - a private/local repo (`sh update_repo.sh internal <url>`), optionally with your own signing key
  (`sh update_repo.sh internal <url> <repo-pubkey-b64>`).

A custom `<url>` always means `internal` - even for a self-hosted copy of the project-signed packages (a synced mirror):
without a repo-pubkey the script keeps the project's public key (and says so). `coreutils-base64` is only installed
transiently (and removed again) when an operator-supplied base64 pubkey/CA cert actually needs decoding. `REPO_CERT_B64`
is an optional base64 CA cert to (re)trust for the repo (a self-signed/internal CA): it is persisted to
`/etc/controller-agent/certs/repo.ca.crt` *and* appended to the system CA bundle for the current session.

## Tests

| Suite | What it covers |
|---|---|
| `scripts/dev/test_integration_device_decrypt.sh` | the shipped `decrypt_config` against a blob from the **real controller**, per OpenWrt release: every field matches, five failure modes give clear errors with nothing on stdout, OpenSSL is never installed; reports timing and disk |
| `scripts/dev/test_integration_device_setup.sh` | the full flow with the SDK-built package: apk trust, install, blob parsing, certs/UCI layout, `sysupgrade -l` keeping identity + repo, disk budget, transient packages gone, a failing onboarding leaving nothing behind |

See [`../Testing.md`](../Testing.md).
