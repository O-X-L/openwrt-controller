#!/usr/bin/env bash
# Builds the controller-agent apk package + signed repo index + setup.sh and
# publishes them to /var/www/openwrt_controller_repo/, ready to be served to
# devices over HTTPS from the controller host itself (docs_dev/Install.md's
# "Semi-Automated onboarding").
#
# The apk repo-signing keypair is kept *persistent* at /etc/openwrt-controller/
# (repo.key / repo.pub) - deliberately NOT in /var/lib/openwrt-controller, the
# source checkout that scripts/manual-testing/sync-test-server.sh replaces on
# every deploy - and is generated here on first use. Once it exists it is never
# rotated (a new key would invalidate every already-onboarded device). Only the
# public half is copied into the web dir; the private key never leaves
# /etc/openwrt-controller/.
#
# What ends up in /var/www/openwrt_controller_repo/:
#   controller-agent-<ver>-r<rev>_all.apk   the agent package
#   packages.adb                            signed apk repo index
#   setup.sh                                onboarding script, with the repo
#                                           URL and signing pubkey baked in
#   update_repo.sh                          minimal repo updater (re-trusts the
#                                           repo cert/key/URL without a full
#                                           onboarding)
#   controller-agent.pem                    the repo-signing public key
#                                           (safe to publish; setup.sh already
#                                           bakes the same key in)
#
# The URL the repo is reachable at (OWC_REPO_URL) is written into setup.sh's
# and update_repo.sh's REPO_APK line. It is taken from the shell's OWC_REPO_URL,
# else from the controller's own config (/etc/openwrt-controller/config), else
# prompted for - the WebUI's onboarding command fetches setup.sh from
# <url>/setup.sh (see docs_dev/Config.md).
#
# Usage: sudo scripts/build_agent_repo.sh

set -euo pipefail

cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"

WEB_DIR="/var/www/openwrt_controller_repo"
KEY_DIR="/etc/openwrt-controller"
SIGNING_KEY="${KEY_DIR}/repo.key"
SIGNING_PUB="${KEY_DIR}/repo.pub"
BUILD_DIR="${REPO_ROOT}/build/pkg"
# Server-side path to the repo's TLS trust anchor (a CA cert), baked into
# update_repo.sh so devices can refresh their repo trust. Defaults to the
# controller's auto-generated root CA (ca.crt, which signs the api.crt nginx
# serves); override to point at a custom CA (the same file OWC_REPO_CA_FILE
# names in the server env). Note: a leaf/server cert won't work as a CA bundle
# entry - it must be a CA cert.
REPO_CA_FILE="${REPO_CA_FILE:-/var/local/openwrt-controller/pki/ca.crt}"

# Where the controller's own env (docker --env-file) lives; OWC_REPO_URL is
# read from here so the repo URL always matches what the controller's
# onboarding command uses, without re-typing it.
CONTROLLER_ENV_FILE="/etc/openwrt-controller/config"

if [ "$(id -u)" -ne 0 ]; then
  echo "ERROR: must run as root (writes ${WEB_DIR} and ${KEY_DIR})" >&2
  exit 1
fi
command -v openssl >/dev/null 2>&1 || { echo "ERROR: openssl is required" >&2; exit 1; }

# 1. Web dir.
mkdir -p "${WEB_DIR}"

# 2. Persistent repo-signing keypair (generate on first use, never rotate).
if [ ! -f "${SIGNING_KEY}" ]; then
  echo "### Generating apk repo-signing keypair at ${KEY_DIR} ###"
  mkdir -p "${KEY_DIR}"
  chmod 700 "${KEY_DIR}"
  openssl ecparam -name prime256v1 -genkey -noout -out "${SIGNING_KEY}"
  openssl ec -in "${SIGNING_KEY}" -pubout -out "${SIGNING_PUB}"
elif [ ! -f "${SIGNING_PUB}" ]; then
  echo "### Re-deriving missing repo.pub from the existing repo.key ###"
  openssl ec -in "${SIGNING_KEY}" -pubout -out "${SIGNING_PUB}"
else
  echo "### Reusing apk repo-signing keypair at ${KEY_DIR} ###"
fi
# 644 (not 600) so the SDK container - which runs as its build user - can read
# the mounted key; /etc/openwrt-controller is 700, so other host users still
# can't reach the key.
chmod 644 "${SIGNING_KEY}" "${SIGNING_PUB}"
cp "${SIGNING_PUB}" "${WEB_DIR}/controller-agent.pem"
chmod 644 "${WEB_DIR}/controller-agent.pem"

# 3. The URL the repo is served at, resolved before the slow build: the
#    shell's OWC_REPO_URL, then the controller config file, then a prompt.
read_repo_url_from_config() {
  local v
  v="$(sed -n 's/^[[:space:]]*OWC_REPO_URL[[:space:]]*=[[:space:]]*//p' "$1" 2>/dev/null | tail -n 1)"
  # strip one layer of surrounding single/double quotes (docker --env-file allows both)
  v="${v#\"}"; v="${v%\"}"
  v="${v#\'}"; v="${v%\'}"
  printf '%s\n' "$v"
}

REPO_BASE_URL="${OWC_REPO_URL:-}"
if [ -z "${REPO_BASE_URL}" ] && [ -f "${CONTROLLER_ENV_FILE}" ]; then
  REPO_BASE_URL="$(read_repo_url_from_config "${CONTROLLER_ENV_FILE}")"
fi
if [ -z "${REPO_BASE_URL}" ]; then
  read -rp "Repo base URL (e.g. https://controller.example.com:8444): " REPO_BASE_URL
fi
REPO_BASE_URL="${REPO_BASE_URL%/}"
if [ -z "${REPO_BASE_URL}" ]; then
  echo "ERROR: a repo base URL is required (set OWC_REPO_URL in ${CONTROLLER_ENV_FILE} or answer the prompt)" >&2
  exit 1
fi

# 4. Build the package with the existing script, pointed at the persistent key.
rm -f "${BUILD_DIR}"/controller-agent*.apk "${BUILD_DIR}"/packages.adb "${BUILD_DIR}"/setup.sh "${BUILD_DIR}"/update_repo.sh
export APK_REPO_SIGNING_KEY="${SIGNING_KEY}"
export APK_REPO_SIGNING_PUB="${SIGNING_PUB}"
export REPO_CA_FILE="${REPO_CA_FILE}"
bash "${REPO_ROOT}/scripts/build_device_package.sh"

# 5. setup.sh + update_repo.sh must carry the real repo pubkey (baked in by the
#    build above) and the repo URL (patched here). Guard against an empty-key
#    placeholder.
if grep -q '^REPO_PUBKEY_B64=""' "${BUILD_DIR}/setup.sh"; then
  echo "ERROR: setup.sh still has the empty REPO_PUBKEY_B64 placeholder" >&2
  exit 1
fi
REPO_APK_URL="${REPO_BASE_URL}/packages.adb"
REPO_APK_SAFE="$(printf '%s' "${REPO_APK_URL}" | sed -e 's/[\\&|]/\\&/g')"
sed -i "s|^REPO_APK=.*|REPO_APK=\"${REPO_APK_SAFE}\"|" "${BUILD_DIR}/setup.sh"
sed -i "s|^REPO_APK=.*|REPO_APK=\"${REPO_APK_SAFE}\"|" "${BUILD_DIR}/update_repo.sh"

# 6. Publish the artifacts to the web dir (pubkey copied above is preserved).
rm -f "${WEB_DIR}"/controller-agent*.apk "${WEB_DIR}"/packages.adb "${WEB_DIR}"/setup.sh "${WEB_DIR}"/update_repo.sh
APK_FILE=""
for f in "${BUILD_DIR}"/controller-agent*.apk; do
  [ -e "$f" ] || continue
  APK_FILE="$f"
  break
done
[ -n "${APK_FILE}" ] || { echo "ERROR: no controller-agent*.apk produced in ${BUILD_DIR}" >&2; exit 1; }
cp "${APK_FILE}" "${WEB_DIR}/"
cp "${BUILD_DIR}/packages.adb" "${WEB_DIR}/"
cp "${BUILD_DIR}/setup.sh" "${WEB_DIR}/"
cp "${BUILD_DIR}/update_repo.sh" "${WEB_DIR}/"
chmod 644 "${WEB_DIR}"/controller-agent*.apk "${WEB_DIR}"/packages.adb
chmod 755 "${WEB_DIR}"/setup.sh "${WEB_DIR}"/update_repo.sh

echo "### Done - ${WEB_DIR} now contains: ###"
ls -la "${WEB_DIR}"
echo
echo "Serve ${WEB_DIR} over HTTPS and set OWC_REPO_URL=${REPO_BASE_URL}"
echo "so the WebUI's onboarding command fetches setup.sh from here too."
