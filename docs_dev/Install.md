# Installing the OpenWRT-Controller System

The controller is **one container**: the HTTPS API with the WebUI, the MQTT broker the devices connect to, and the background
jobs, with SQLite as the database. Everything it keeps lives in one volume (`/data`). This page covers installing it,
logging in, and onboarding devices. For what the parts do see [`Overview.md`](../Overview.md) and [`Design.md`](../Design.md).

## Server Service

### Requirements

* A host with Docker (or Podman), reachable by your access points under a **DNS name or IP address** that stays
  the same - devices are configured with it.
* Two ports open towards the network: **8443/tcp** (WebUI and API, for you) and **8883/tcp** (MQTT over mutual TLS, for the
  devices). The controller only ever *receives* connections from devices on 8883; devices need no inbound access.
* Devices running **OpenWrt 25.12 or later** (the agent is an `apk` package; opkg-based releases are not supported) and a
  hardware model the controller knows (see `server/backend/internal/config/openwrt_models`) - others are onboarded but stay
  "unmanaged" (no config updates).
* A device's clock should be right (NTP): its certificates have validity dates.

### Install

Build the image once, from the repository root (it builds the WebUI and the binary, which takes a few minutes):

```sh
git clone https://github.com/O-X-L/openwrt-controller /var/lib/openwrt-controller
cd /var/lib/openwrt-controller
docker build --network=host -t owrt-controller .
```

Put the settings into a file that only you can read. It holds secrets, so keep it secured.

The three values are required:

| Variable | What |
|---|---|
| `OWC_INITIAL_ADMIN_PWD_HASH` | The password you log in to the WebUI as `admin` with, stored as an Argon2 hash (generate with `scripts/hash-password.sh`). Used on the very first start to seed the admin; further users are created in the WebUI. To reset the admin password later, run `scripts/admin-password-reset.sh` (writes a new hash straight into the DB - no restart, no env var needed). |
| `OWC_DEVICE_CONTROLLER_ENDPOINT` | The DNS name or IP address devices reach this host by. The server certificate is created for it and onboarding commands tell devices to connect to it. |
| `OWC_DEVICE_ONBOARDING_PASSPHRASE` | Encrypts each onboarding command's configuration. You type it in on a device when onboarding it. Pick a long random one. |

Other settings are further lines in the file - see [`Config.md`](Config.md) for every
available environment variable and its default. **Afterwards you still have to configure the system
settings and the global Wi-Fi country code in the WebUI - see "Required after the first start" below.** Then check it runs:


```sh
mkdir -p /etc/openwrt-controller
chmod 700 /etc/openwrt-controller

OWC_PWD_HASH="$(scripts/hash-password.sh)"

cat > '/etc/openwrt-controller/config' <<EOF
OWC_INITIAL_ADMIN_PWD_HASH=${OWC_PWD_HASH}
OWC_DEVICE_CONTROLLER_ENDPOINT=controller.example.com
OWC_DEVICE_ONBOARDING_PASSPHRASE=a long random passphrase
EOF
chmod 600 /etc/openwrt-controller/config
```

Add a data-directory and make sure the service-user UID can write to it:
```sh
mkdir -p /var/local/openwrt-controller/
chown -R 10000:10000 /var/local/openwrt-controller/
```

Then start the container. The volume
keeps the database and the PKI across restarts and updates:

```sh
docker run -d --name owrt-controller --restart unless-stopped \
  -p 8443:8443 -p 8883:8883 --network=host \
  -v /var/local/openwrt-controller:/data \
  --env-file '/etc/openwrt-controller/config' \
  owrt-controller
```

```sh
docker logs owrt-controller           # "created the PKI", "API server starting"
curl -k https://localhost:8443/healthz  # {"status":"ok", ...}

# if you need to troubleshoot the container:
docker run -it --rm --entrypoint=/bin/sh --network=host owrt-controller:latest
```

### What the first start does

<details>

* Creates the database (`<DATA-DIR>/controller_sqlite.db`) and seeds the admin user.
* **Creates the controller's own PKI** in `<DATA-DIR>/pki` when it is not there yet: a root CA (`ca.crt`/`ca.key`), a sub-CA
  (`subca.crt`/`subca.key`) that signs the device certificates, and a server certificate (`api.crt`/`api.key`) valid for
  `OWC_DEVICE_CONTROLLER_ENDPOINT`, `localhost`, `127.0.0.1` and `OWC_TLS_EXTRA_HOSTNAMES`. Devices trust the **root CA**;
  it is embedded in every onboarding command. Files that exist are never replaced.
* Starts the API on 8443 (HTTPS) and the MQTT broker on 8883.

If you already have a PKI you want to use, put `ca.crt`, `subca.crt`, `subca.key`, `api.crt` and `api.key` into the volume
before the first start (the root CA's *key* is not needed); nothing is created
then. Set `OWC_PKI_AUTO_INIT=false` to make a missing file an error instead of creating it.

</details>

### Opening the WebUI

Open `https://<endpoint>:8443/` and log in as `admin` with the password you hashed above. Your browser warns about the certificate, because it is
signed by the controller's own root CA.

<details>

Either accept it, or import the root CA into your browser/OS:

```sh
docker cp owrt-controller:/data/pki/ca.crt ./controller-root-ca.crt
```

Do **not** replace `api.crt`/`api.key` with a publicly trusted certificate: the same certificate is what the MQTT broker shows
to devices, and devices only trust the controller's root CA. For a browser-trusted WebUI put a reverse proxy with a normal
certificate in front of **8443 only** (devices keep talking to 8883 directly).

</details>

### Required after the first start

> **Two things have to be configured in the WebUI before you onboard devices. Starting the container is not enough.**
>
> 1. **The system settings** (**Settings → System settings**): the *device controller endpoint*, the *device controller port*
>    and the *device onboarding passphrase*. They are what every onboarding command is built from. In this installation the
>    three values from the config-env-file fill them in, and the page then shows them as locked ("env var") - open the page and check that
>    they are what your devices must use. While one is missing the page says **"Device onboarding is currently blocked"** and
>    **Add device** cannot produce a command. Changing the endpoint or port later does *not* update devices that are already
>    onboarded.
> 2. **The Wi-Fi country code of the global group** (**Groups → global group → Wireless → Country code**, e.g. `DE`).
>    It sets the allowed channels and transmit power, and the controller refuses to save the global group's wireless settings
>    without one. Until it is set the Wireless tab shows a red banner, and **Apply** is refused for any device that has Wi-Fi
>    networks ("wifi networks are configured but no country code is set"). Every other group inherits it.

### First steps in the WebUI

1. Do the two things above.
2. **Groups**: set up the networks (SSIDs) under **Wireless**, the VLANs under **Network**, and the time zone, time servers and
   logging under **System**, the SSH port, password logins and authorized keys under **SSH** - best on the global group, so
   everything inherits it; sub-groups only override what differs.
3. **Devices → Add device**: name it (and pick its group). The onboarding command appears **once**: copy it now.
4. Onboard the device (next section). It shows up as *Online* within a few seconds of starting its agent.
5. **Apply** on the device page sends the group's settings to the device.

----

## Onboarding a device

Both ways below end the same: the agent (`controller-agent`) is installed and configured with the device's identity, certificates and the root CA.


### Preparation

1. The device needs to reach `OWC_DEVICE_CONTROLLER_ENDPOINT` on port 8883.

2. The device needs to be able to resolve the controller-hostname.

3. The device needs to run OpenWRT >25 and have the "`apk`" package-manager installed.

4. To manage device-configuration, the device-model has to be supported! Else the agent is only monitoring the device.

  For supported models see inside the repository: "`./supported_device_models/`"

  We are happy to accept contributions for extending this list of supported models. Most only need a very minimal config added.

### Option 1: Automated onboarding (default)

By default the onboarding command fetches the agent package from the
project's **public apk-repository** (served from GitHub or Codeberg - see
`OWC_REPO_MIRROR`), so there is nothing to configure:

1. Add the new device over the WebUI and copy the whole onboarding-command.

2. Paste the whole onboarding-command into the shell of the new device.

For an offline/self-sustained setup, or to sign the packages with your own
key, run a **local apk-repository** instead - see
`docs/source/usage/local_apk_repo.rst`. In short:

```sh
cd /var/lib/openwrt-controller
bash scripts/build_local_apk_repo.sh sync   # or: build (needs docker/podman)
```

Then set `OWC_REPO_URL=https://<YOUR-DOMAIN>:8444` (and
`OWC_REPO_SIGNING_PUBKEY` if you built your own) and restart the controller
so onboarding commands point at it.

#### How-to change the Repository

`update_repo.sh` (served from the repo, next to `setup.sh`) re-points an
already-onboarded device to a new repository without touching its identity or
config. Its usage is `sh update_repo.sh <public|internal> <github|codeberg|oxl.app|<url>`.

Switch between the public mirrors (the project's signing key is baked in):

```sh
curl -sSL 'https://openwrt-controller.oxl.app/apk/update_repo.sh' -o /tmp/update_repo.sh
sh /tmp/update_repo.sh public codeberg
```

Move devices to a private/local repository (own signing key and/or a
self-signed server certificate): update the repository server-side (re-run
`scripts/build_local_apk_repo.sh` and set `OWC_REPO_URL` accordingly), then on
each device:

```sh
apk update
apk add curl
curl -sSL --insecure 'https://<YOUR-DOMAIN>:8444/update_repo.sh' -o /tmp/update_repo.sh
# a synced mirror (project-signed packages): no pubkey needed
sh /tmp/update_repo.sh internal 'https://<YOUR-DOMAIN>:8444'
# ... or with your own signing key (and a self-signed CA):
REPO_CERT_B64='<ca-cert>' sh /tmp/update_repo.sh internal 'https://<YOUR-DOMAIN>:8444' '<repo-pubkey-b64>'
apk upgrade controller-agent
/etc/init.d/controller-agent restart
```

The optional third argument is the base64 repo-signing public key; without it the
script keeps the project's key (correct for a synced mirror, and it prints a
notice when it falls back). `REPO_CERT_B64` is only needed when the repository
is served with a self-signed/internal CA.

----

### Option 2: Manual onboarding

1. Once per release you have to build the new agent-package on your controller system:

  ```sh
  # enter the directory containing the source-code repository
  cd /var/lib/openwrt-controller/

  # ensure you have docker or podman installed!
  bash scripts/build_device_package.sh

  # afterward you can find the installer-package at:
  ls -l ./build/pkg/
  ```

2. Transfer these files to "`/tmp/`" on the device that should be onboarded:

  * `./build/pkg/controller-agent-<VERSION>.apk`
  * `./build/pkg/setup.sh` (*the same script used for online onboarding*)

  Example:
  
    ```sh
    scp -O -P22 ./controller-agent-1.1.1-r1.apk root@<DEVICE-IP>:/tmp/
    scp -O -P22 ./setup.sh root@<DEVICE-IP>:/tmp/
    ```

3. Create a file called "`onboarding.txt`" to contain the onboarding-config-blob

  (*the text inside the onboarding-command between "`echo `" and "` | sh /tmp/setup.sh`"*)


4. Copy that "`onboarding.txt`" also to "`/tmp/`" on the device (*or create it there in the first place*)

5. Start the onboarding-script (with `local` to install from the copied `.apk`)
   and provide the "`onboarding passphrase`" when you are promted for it:

  ```sh
  cat /tmp/onboarding.txt | sh /tmp/setup.sh local
  ```


### Troubleshooting Onbording-Issues

* Make sure the device can resolve the controller-hostname and is able to connect to it.

  If DNS-resolution is not yet working - you can also add the controller-hostname to "`/etc/hosts`"

* Follow logs on OpenWRT device in realtime (*not saved; no history*) => "`logread -f`"


### After a firmware upgrade

`sysupgrade` keeps the agent's configuration and certificates (agent 1.1.1 and later), but not the package itself.
A separate `controller-agent-bootstrap` package (a dependency of `controller-agent`) ships a bootstrap init script
(`/etc/init.d/controller-agent-bootstrap`, kept across `sysupgrade` via `/lib/upgrade/keep.d/controller-agent-bootstrap`
together with its `/etc/rc.d/` enabled-state symlink and `/usr/sbin/controller-agent-bootstrap.sh`) that runs after the
network is up (a `uci-defaults` hook would run in `preinit`, before the network, and is deleted at package-install
time anyway) and reinstalls the agent automatically -
`apk update && apk add controller-agent` (latest; the controller re-pins its compatibility line afterwards) - so it
reconnects as the same device with no new onboarding. (The
default/public apk repo is served with a publicly trusted certificate, so nothing extra has to be trusted after the
flash; the system CA bundle is intentionally *not* kept across `sysupgrade`, so the new firmware's updated bundle stays
in place. A self-hosted repo's CA is kept separately in `/etc/controller-agent/certs/repo.ca.crt` and re-injected into
the fresh bundle by the bootstrap before `apk update`.)

If that reinstall can't reach the repository (e.g. no internet), reinstall manually:

```sh
apk update && apk add controller-agent
```

Without the internet (manual onboarding above), copy the `.apk` over again and `apk add /tmp/controller-agent-<VERSION>.apk`.

### After onboarding

The device appears in **Devices**. Its hardware model, MAC address, CPU cores and IP addresses are reported by the agent within
a minute or two. If the model is not supported it stays *unmanaged* and cannot be configured. Use **Apply** on the device page
to send it the group's settings; **Reboot** restarts it.
