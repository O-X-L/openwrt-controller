#!/usr/bin/env bash
# Interactive OpenWrt device shell for manually running the REAL onboarding
# command copied from the WebUI - unlike scripts/dev/test_integration_e2e_device.sh
# (which onboards a device via the API and writes its UCI config itself,
# fully automated end-to-end), this script never calls the API itself: you
# create the device in the WebUI, and this script's own prompt is where you
# paste its onboarding command (see the docker-attach-stream note below for
# why it's a plain prompt here rather than a paste into the container's own
# shell). Runs it, then drops you into an interactive shell in the same
# container either way - including when it failed, to investigate why.
#
# Uses the real, apk-capable OpenWrt userland image
# (client/test/build_openwrt_rootfs_image.sh - the same image
# scripts/dev/test_integration_device_setup.sh's Check 3 and the automated
# e2e suite's device container both build from): the real onboarding
# command's first step is `apk add curl`, which only apk-based OpenWrt
# (25.12+) can run.
#
# The one substitution made: the onboarding command's own
# `curl -sSL '<SetupScriptURL>' -o /tmp/setup.sh` step is transparently
# redirected (see util_device_fake_curl.sh) to a freshly-built, local
# copy of client/setup.sh - itself pointed at a local HTTP server serving
# build/pkg/ (mirrors scripts/dev/test_integration_device_setup.sh's own Check 3). Both that setup.sh
# copy and the curl wrapper are bind-mounted into the container, never baked
# into an image, so a re-run always reflects your current working tree with
# no rebuild step.
#
# Runs with --network=host (not joined to dev/docker-compose.yml's own
# network): the onboarding command never mentions the `api` container by
# its compose DNS name at all - the server/port a device connects to is
# whatever Global System Settings says (device_controller_endpoint/_port,
# embedded in the onboarding command's encrypted config blob), so the
# simplest way to make that resolve is host networking against the `api`
# service's own published ports - set device_controller_endpoint/_port to
# 127.0.0.1/8883 (https://localhost:8443/settings) before onboarding a
# device meant for this container, or it won't be reachable.
#
# The container has no procd, which on a real device registers the "system"
# ubus object. Without it the agent sends no heartbeat at all ("last heartbeat:
# never") and `ubus call system board` (the hardware-model monitoring task)
# fails, leaving the device unmanaged (config updates refused). Once onboarding
# has installed lua-eco, util_device_fake_system.lua is started to stand in for
# it; the model it reports is DEV_DEVICE_MODEL - set it to a model from
# server/backend/internal/config/openwrt_models to test that hardware's
# templates. `wifi` (config updates' `wifi reload`) is a no-op stub
# (util_device_fake_wifi.sh) - there is no radio here - and so is the usteer
# service (util_device_fake_usteer.sh, mounted as /etc/init.d/usteer): the real
# one needs procd, and a config update that uses usteer would fail and roll back.
#
# The default test model reads its MAC address from a file this script creates
# (see DUMMY_MAC_FILE below; DEV_DEVICE_MAC sets it). A real model in
# DEV_DEVICE_MODEL reads its own file instead - /sys/class/net/eth0/address
# unless the model names another - which only exists if the host has such an
# interface (host networking), so the device may show no MAC.
#
# Usage: [DEV_DEVICE_MODEL="Ubiquiti UniFi AP Pro"] [DEV_DEVICE_MAC=02:00:5e:00:00:01] scripts/dev/run_dev_device.sh

set -euo pipefail

cd "$(dirname "$0")"
SCRIPT_DIR="$(pwd)"
cd ../..
REPO_ROOT="$(pwd)"
export REPO_ROOT

if ! which docker >/dev/null || ! which curl >/dev/null || ! which jq >/dev/null || ! which python3 >/dev/null; then
  echo "ERROR: docker, curl, jq and python3 are required"
  exit 1
fi

if [ ! -f "${REPO_ROOT}/dev/certs/api.crt" ]; then
  echo "ERROR: dev/certs/ isn't set up yet - run scripts/dev/init_dev.sh first"
  exit 1
fi

# dev/docker-compose.yml's `frontend` service reads these (its bind-mounted
# node_modules/ should stay owned by the invoking host user, not root) -
# harmless if unused here, but avoids the same "variable not set" warning
# scripts/dev/run_dev.sh already works around the same way.
export DOCKER_UID="$(id -u)"
export DOCKER_GID="$(id -g)"

PROJECT="openwrt-controller"
compose_wrapper() {
  docker compose -p "$PROJECT" --progress quiet -f "${REPO_ROOT}/dev/docker-compose.yml" "$@"
}

echo "### Ensuring the dev stack is up (reused if already running - never torn down first) ###"
# Only api + frontend: `test-device` is the e2e-device suite's simulated device
# (base image built by test_integration_e2e_device.sh) - this script starts its
# own real device container below from the rootfs it builds itself.
(cd "${REPO_ROOT}/dev" && compose_wrapper up -d --build api frontend)

echo "### Building the controller-agent apk package fresh (build/pkg/) ###"
"${REPO_ROOT}/scripts/build_device_package.sh"

# build_openwrt_rootfs_image.sh always re-downloads the rootfs tarball
# unconditionally (see its own doc comment) - fine for an occasional test
# run, too slow for this script's own much-more-frequent interactive use.
# Skip it once the image already exists locally (set REBUILD_ROOTFS=1 to
# force a refresh - e.g. to pick up a newer upstream snapshot).
ROOTFS_IMAGE_TAG="localhost/owrt-controller-test-rootfs:local"
if [ "${REBUILD_ROOTFS:-0}" != "1" ] && docker image inspect "${ROOTFS_IMAGE_TAG}" >/dev/null 2>&1; then
  echo "### Reusing existing ${ROOTFS_IMAGE_TAG} (set REBUILD_ROOTFS=1 to refresh) ###"
  ROOTFS_IMAGE="${ROOTFS_IMAGE_TAG}"
else
  echo "### Building the real, apk-capable OpenWrt userland image ###"
  ROOTFS_IMAGE=$("${REPO_ROOT}/client/test/build_openwrt_rootfs_image.sh")
fi

DEV_SETUP_SCRIPT="$(mktemp)"
HTTPD_PID=""

# Runs on every exit path (a clean `exit` from the shell, Ctrl-D, Ctrl-C, or
# an early failure below) - `|| true` on each step: a benign teardown
# hiccup must never mask/replace the actual exit status.
cleanup() {
  echo "### Cleanup ###"
  [ -n "$HTTPD_PID" ] && { kill "$HTTPD_PID" >/dev/null 2>&1 || true; }
  rm -f "${DEV_SETUP_SCRIPT}"
}
trap cleanup EXIT

echo "### Copying the just-built (generic) setup.sh for the fake-curl redirect ###"
HTTP_PORT="${HTTP_PORT:-18098}"
# setup.sh is generic - the repo URL/pubkey/compat come from the onboarding
# blob (generated by the controller), so there is nothing to patch here.
cp "${REPO_ROOT}/build/pkg/setup.sh" "${DEV_SETUP_SCRIPT}"
chmod 755 "${DEV_SETUP_SCRIPT}"

echo "### Serving build/pkg/ locally ###"
python3 -m http.server "${HTTP_PORT}" --directory "${REPO_ROOT}/build/pkg" >/tmp/run_dev_device_httpd.log 2>&1 &
HTTPD_PID=$!
sleep 1

CONTAINER_NAME="run-dev-device-$$"
CONTAINER_PATH="/opt/dev/bin:/usr/bin:/bin:/usr/sbin:/sbin"

# Started detached (not -it): pasting a large/fast block of text into a
# docker-attached tty is unreliable - confirmed reproducible, independent of
# the container's own tty settings (not a canonical-mode line-length issue -
# the real onboarding command measures ~2.3KB, comfortably under that cap),
# a known class of issue with Docker's interactive attach stream itself, not
# this image or the command. Since pasting into a *local, non-docker* shell
# works fine, the onboarding command is instead read right here (this
# script's own terminal) and handed to the container via `docker exec`,
# which passes it as a single argument through the Docker API - never
# through a live tty stream at all. `tail -f /dev/null` just keeps the
# container alive between commands; nothing reads its output. ubusd is
# started here (backgrounded, then kept alive across the later `exec` -
# exec replaces the calling process's own image but keeps its existing
# children, same as test/e2e/device/entrypoint.sh's identical pattern)
# since controller-agent.lua hard-requires a *live* ubusd to connect to
# (ubus.connect() failing is fatal) - nothing else starts one in this
# minimal rootfs (no procd/init system, unlike a real device).
docker run -d --network=host --name "${CONTAINER_NAME}" \
  -v "${DEV_SETUP_SCRIPT}:/opt/dev/setup.sh:ro" \
  -v "${SCRIPT_DIR}/util_device_fake_curl.sh:/opt/dev/bin/curl:ro" \
  -v "${SCRIPT_DIR}/util_device_fake_system.lua:/opt/dev/fake_system.lua:ro" \
  -v "${SCRIPT_DIR}/util_device_fake_wifi.sh:/opt/dev/bin/wifi:ro" \
  -v "${SCRIPT_DIR}/util_device_fake_iwinfo.sh:/opt/dev/bin/iwinfo:ro" \
  -v "${SCRIPT_DIR}/util_device_fake_usteer.sh:/etc/init.d/usteer:ro" \
  "${ROOTFS_IMAGE}" \
  sh -c 'mkdir -p /var/lock /var/run; ubusd & sleep 1; exec tail -f /dev/null' >/dev/null

# The dummy models' MAC address file (openwrt_models.DummyMACAddressFile) -
# with --network=host the container has no eth0 of its own to read. Edit that
# file in the container to change the MAC; the controller picks the new value
# up with its daily identity refresh. DEV_DEVICE_MAC sets the initial one
# (default: random, locally administered, so parallel dev devices differ).
DUMMY_MAC_FILE="/etc/owrt-controller-test-mac"
DEV_DEVICE_MAC="${DEV_DEVICE_MAC:-$(printf '02:%02x:%02x:%02x:%02x:%02x' $((RANDOM % 256)) $((RANDOM % 256)) $((RANDOM % 256)) $((RANDOM % 256)) $((RANDOM % 256)))}"
if ! [[ "${DEV_DEVICE_MAC}" =~ ^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$ ]]; then
  echo "ERROR: DEV_DEVICE_MAC must look like 02:00:5e:00:00:01, got '${DEV_DEVICE_MAC}'"
  docker rm -f "${CONTAINER_NAME}" >/dev/null 2>&1 || true
  exit 1
fi
docker exec "${CONTAINER_NAME}" sh -c "echo '${DEV_DEVICE_MAC}' > ${DUMMY_MAC_FILE}"

teardown_container() {
  docker rm -f "${CONTAINER_NAME}" >/dev/null 2>&1 || true
}
trap 'teardown_container; cleanup' EXIT

echo
echo "=== Create a device in the WebUI (https://localhost:8443/devices) ==="
echo "Paste its onboarding command below (its setup.sh fetch is transparently"
echo "redirected to the local copy just built). Leave it blank to skip straight to a"
echo "plain interactive shell instead."
echo
read -r -p "Onboarding command: " ONBOARD_CMD || true

echo "Hint: DEV Onboarding-Passhrase => 'dev-onboarding-passphrase'"

if [ -n "${ONBOARD_CMD}" ]; then
  echo
  echo "=== Running it ==="
  # -it here (unlike the plain `docker exec` this would otherwise be) is
  # about client/setup.sh's own passphrase prompt, not the onboarding
  # command itself: setup.sh reads it from /dev/tty directly (not stdin),
  # which needs a real controlling terminal to exist at all - without one,
  # `read ... < /dev/tty` fails outright ("No such device or address").
  # Safe to attach one here: it's the passphrase (short, typed) that needs
  # it, not the onboarding command (already passed whole as a single sh -c
  # argument above, unaffected by tty semantics either way - the earlier
  # truncation bug was about a bulk paste *through* an attach stream, not
  # about a tty being attached at all).
  #
  # Deliberately not fatal (set -e would otherwise skip straight to cleanup
  # on failure) - a failed onboarding attempt is exactly when you want the
  # interactive shell below to investigate, not lose it.
  if ! docker exec -it -e "PATH=${CONTAINER_PATH}" "${CONTAINER_NAME}" sh -c "${ONBOARD_CMD}"; then
    echo
    echo "WARNING: the onboarding command exited with an error - dropping into a shell"
    echo "         to investigate instead of stopping here."
  fi
fi

# Pin the agent's own server setting to 127.0.0.1 regardless of what
# device_controller_endpoint said at onboarding time - matches this
# container's own --network=host (see the warning above the docker run
# call). A no-op if setup.sh never got far enough to write the file at all
# (e.g. onboarding failed, or was skipped by leaving the prompt blank).
if docker exec "${CONTAINER_NAME}" test -f /etc/config/controller-agent 2>/dev/null; then
  echo
  echo "=== Pinning /etc/config/controller-agent's server to 127.0.0.1 ==="
  docker exec -e "PATH=${CONTAINER_PATH}" "${CONTAINER_NAME}" \
    sh -c "uci set controller-agent.main.server='127.0.0.1' && uci commit controller-agent"
fi

# Stands in for procd's "system" ubus object (see the header comment). Needs
# lua-eco, i.e. only exists once onboarding has installed the agent package.
if docker exec -e "PATH=${CONTAINER_PATH}" "${CONTAINER_NAME}" sh -c 'command -v eco >/dev/null 2>&1'; then
  echo
  echo "=== Starting the fake ubus 'system' object (model: ${DEV_DEVICE_MODEL:-OWRT-Controller Test AP (DSA, 1 NIC)}) ==="
  docker exec -d -e "PATH=${CONTAINER_PATH}" -e "DEV_DEVICE_MODEL=${DEV_DEVICE_MODEL:-OWRT-Controller Test AP (DSA, 1 NIC)}" \
    "${CONTAINER_NAME}" eco /opt/dev/fake_system.lua
  sleep 1
fi

echo
echo "=== Dropping into an interactive shell in the same container (exit or Ctrl-D to tear down) ==="
echo "/etc/init.d/controller-agent start/stop/restart won't do anything here - it's"
echo "USE_PROCD=1, and this minimal rootfs has no procd (or any init system) running to"
echo "actually carry it out. Run the agent directly instead:"
echo "  start (foreground, live output, Ctrl-C to stop): eco /usr/sbin/controller-agent.lua"
echo "  start (background):  eco /usr/sbin/controller-agent.lua & echo \$! > /tmp/agent.pid"
echo "  stop:                 kill \$(cat /tmp/agent.pid)"
echo "  restart:               stop, then start again"
echo "This container keeps running until you exit this shell - open another one from a"
echo "second terminal any time with: docker exec -it ${CONTAINER_NAME} sh"
echo
docker exec -it -e "PATH=${CONTAINER_PATH}" "${CONTAINER_NAME}" sh
