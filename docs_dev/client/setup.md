# Onboarding script: `client/setup.sh`

The script that turns a fresh OpenWrt device into a managed one. This document holds what used to be inline comments in
`client/setup.sh` - moved here because the script is downloaded by every device during onboarding. See also
[`agent.md`](agent.md) (what runs afterwards) and [`../../Design.md`](../../Design.md) ("Client-Side").

## How it gets to the device

1. In the WebUI the user creates a device. The backend (`internal/onboarding.BuildOnboardingCommand`) builds **one
   shell command** for it:

   ```sh
   apk add curl && curl -sSL 'https://openwrt.internal:8444/setup.sh' -o /tmp/setup.sh && echo <blob> | sh /tmp/setup.sh
   ```

   `<blob>` is the device's config (`internal/onboarding.BuildConfigBlob`: `server`, `server_port`, `connect_id`,
   `connect_key`, and the three PEMs, base64-encoded), gzipped and encrypted with the global onboarding passphrase.
2. `setup.sh` is **hosted** with the apk repo. `scripts/build_device_package.sh` publishes it after substituting the
   `REPO_PUBKEY_B64` placeholder with the real apk repo-signing public key (see `scripts/dev/generate_apk_signing_key.sh`).
   The key is baked in at build time and deliberately not passed through the per-device command.
3. Keeping this logic in a hosted script - instead of embedding it in the generated command - means the per-device command
   carries only what is truly device-specific (the blob), not the fixed apk-trust/feed setup every device needs
   identically.

The blob is the *transport* format; the passphrase protects the config **in transit**, before it reaches the device.

## What the script does

| Step | Detail |
|---|---|
| 1. Dependencies | `apk add coreutils-base64 coreutils-stty uencrypt-mbedtls lua-eco-hmac lua-eco-sha256` |
| 2. Repo + agent | writes the repo public key to `/etc/apk/keys/controller-agent.pem`, the feed to `/etc/apk/repositories.d/controller-agent.list`, `apk update`, `apk add controller-agent` |
| 3. Blob | read from stdin (`cat`) |
| 4. Passphrase | from `$ONBOARDING_PASSPHRASE` if set, else prompted on the controlling terminal |
| 5. Decrypt | `decrypt_config` (below); fields parsed with `get_field` (`sed -n "s/^<name>=//p"`) |
| 6. Validate | `server`, `connect_id`, `connect_key` must be non-empty, else abort |
| 7. Write | `ca.crt`, `client.crt`, `client.key` (mode 600) under `/etc/controller-agent/certs/`; `/etc/config/controller-agent` (mode 600) |
| 8. Start | `/etc/init.d/controller-agent enable` + `start`, writes `/etc/controller-agent/.timestamp-onboarding.txt` |
| 9. Cleanup | the `EXIT` trap removes the transient packages |

Installing the agent (step 2) happens **before** decrypting, so a wrong passphrase leaves the agent installed but
**unconfigured**: nothing is written to `/etc/config/controller-agent`, no certs.

Note what the package install itself does: OpenWrt's standard `default_postinst` (`/lib/functions.sh`, run for every
package) **enables and starts** each init script a package ships (`"$i" enable` - unless it is an upgrade - and then
`"$i" start`). So by the time `setup.sh` decrypts anything, `controller-agent` is already enabled and was started once
with the still-empty default config. Consequences:

* on a **successful** onboarding the explicit `enable` + `start` at the end simply restarts it with the real config;
* after a **failed** onboarding the agent stays enabled and unconfigured: it exits with `Missing connect_id or
  connect_key` and procd respawns it every 5 s until onboarding is run again successfully (log noise, a little CPU).
  This is how it always was; `setup.sh` does not stop or disable it on failure, because it cannot tell an unconfigured
  agent from one that works - re-running the command with a mistyped passphrase on an already-onboarded device must
  not take its agent down.

## Firmware upgrades

`sysupgrade` writes a new firmware image and keeps only a backup of config files: what `/etc/sysupgrade.conf`
and `/lib/upgrade/keep.d/*` list, plus changed config files of installed packages. Packages installed afterwards (the
agent and its lua-eco dependencies) are **not** reinstalled - `sysupgrade -k` only saves a list of them.

The package therefore ships `/lib/upgrade/keep.d/controller-agent`, so the device keeps its identity:

* `/etc/config/controller-agent` (server, `connect_id`, `connect_key`)
* `/etc/controller-agent/certs/` (the device's certificates)
* `/etc/apk/keys/controller-agent.pem` and `/etc/apk/repositories.d/controller-agent.list` (the repo `setup.sh` set up)
* `/etc/ssl/certs/ca-certificates.crt` (the CA bundle with the repo's cert appended by the onboarding command)

The rest of `/etc/controller-agent/` is deliberately not kept: task files, config backups and staged files belong to
the old firmware - a leftover config task file would make the reinstalled agent run its recovery (verify, maybe roll
back to the old firmware's backups). End-events not yet acknowledged at upgrade time are lost; the server marks those
tasks `timed_out`.

After the upgrade `apk update && apk add controller-agent` brings the agent back as the **same** device - no new
onboarding (the repo cert is still in the kept `ca-certificates.crt`, so the self-signed repo still verifies). `sysupgrade
-l` on a device lists what would be kept. Devices onboarded with an agent older than 1.1.1
need the package upgraded first (`apk update && apk upgrade controller-agent`) for the list to exist. Reinstalling the
agent automatically after an upgrade (an image with the agent built in, or a first-boot hook) is part of Roadmap B22.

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

The script is patched by pattern, so these lines must stay at column 0:

* `REPO_PUBKEY_B64=...` - substituted at build time (`scripts/build_device_package.sh`);
* `REPO_APK=...` - substituted by the tests and `scripts/dev/run_dev_device.sh` to point at a locally served feed

`decrypt_config` is extracted by name (`awk '/^decrypt_config\(\) \{/,/^\}$/'`) by
`scripts/dev/test_integration_device_decrypt.sh`, so it must keep its one closing brace at column 0 and no other line of the
function (including the embedded Lua script) may start with `}`.

## Tests

| Suite | What it covers |
|---|---|
| `scripts/dev/test_integration_device_decrypt.sh` | the shipped `decrypt_config` against a blob from the **real controller**, per OpenWrt release: every field matches, five failure modes give clear errors with nothing on stdout, OpenSSL is never installed; reports timing and disk |
| `scripts/dev/test_integration_device_setup.sh` | the full flow with the SDK-built package: apk trust, install, blob parsing, certs/UCI layout, `sysupgrade -l` keeping identity + repo, disk budget, transient packages gone, a failing onboarding leaving nothing behind |

See [`../Testing.md`](../Testing.md).
