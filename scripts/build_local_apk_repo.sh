#!/usr/bin/env bash
# Builds or syncs a local agent apk-repository for self-sustained / offline
# setups (see docs/source/usage/local_apk_repo.rst). Two modes:
#
#   scripts/build_local_apk_repo.sh sync    download the pre-built,
#                                            project-signed packages from the
#                                            public mirror (no build tooling)
#   scripts/build_local_apk_repo.sh build   build the packages yourself
#                                            (needs docker/podman + OpenWrt SDK)
#
# Both publish into the directory the controller serves (OWC_PATH_APKREPO,
# default /var/www/openwrt_controller_repo/), ready to be served over HTTPS by
# the controller's own repo listener (OWC_REPO_LISTENER) or an external web
# server. The repo URL then has to be configured as OWC_REPO_URL.
#
# Usage: [sudo] scripts/build_local_apk_repo.sh [sync|build]

set -euo pipefail

cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"

MODE="${1:-sync}"
OUT_DIR="${OWC_PATH_APKREPO:-/var/www/openwrt_controller_repo}"
KEY_DIR="/etc/openwrt-controller"

# Public mirror tarballs (the whole repo, from which only apk/ is extracted).
GITHUB_ARCHIVE="https://codeload.github.com/O-X-L/openwrt-controller/tar.gz/refs/heads/latest"
CODEBERG_ARCHIVE="https://codeberg.org/OXL/openwrt-controller/archive/latest.tar.gz"

# The controller's own env file (docker --env-file); OWC_REPO_MIRROR is read
# from here so the mirror matches what the controller actually uses.
CONTROLLER_ENV_FILE="/etc/openwrt-controller/config"

read_env_from_config() {
  local v
  v="$(sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*//p" "$2" 2>/dev/null | tail -n 1)"
  v="${v#\"}"; v="${v%\"}"; v="${v#\'}"; v="${v%\'}"
  printf '%s\n' "$v"
}

# The CA cert that signs the repo's TLS server cert, published as ca.crt so
# devices/operators can fetch it (e.g. for a self-signed HTTPS mirror). Env
# override first, then the controller config file's OWC_REPO_CA_FILE /
# OWC_ROOT_CA_CERT, then the controller's own auto-generated root CA.
REPO_CA_FILE="${OWC_REPO_CA_FILE:-}"
if [ -z "$REPO_CA_FILE" ] && [ -f "$CONTROLLER_ENV_FILE" ]; then
  REPO_CA_FILE="$(read_env_from_config OWC_REPO_CA_FILE "$CONTROLLER_ENV_FILE")"
  if [ -z "$REPO_CA_FILE" ]; then
    REPO_CA_FILE="$(read_env_from_config OWC_ROOT_CA_CERT "$CONTROLLER_ENV_FILE")"
  fi
fi
REPO_CA_FILE="${REPO_CA_FILE:-/var/local/openwrt-controller/pki/ca.crt}"

sync_repo() {
  command -v curl >/dev/null 2>&1 || { echo "ERROR: curl is required for sync mode" >&2; exit 1; }
  command -v tar >/dev/null 2>&1 || { echo "ERROR: tar is required for sync mode" >&2; exit 1; }

  MIRROR="${OWC_REPO_MIRROR:-}"
  if [ -z "$MIRROR" ] && [ -f "$CONTROLLER_ENV_FILE" ]; then
    MIRROR="$(read_env_from_config OWC_REPO_MIRROR "$CONTROLLER_ENV_FILE")"
  fi
  MIRROR="${MIRROR:-github}"

  case "$(printf '%s' "$MIRROR" | tr '[:upper:]' '[:lower:]')" in
    codeberg) ARCHIVE_URL="$CODEBERG_ARCHIVE" ;;
    *)        ARCHIVE_URL="$GITHUB_ARCHIVE" ;;
  esac

  echo "### Syncing the agent apk-repository from the $MIRROR public mirror ###"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' RETURN
  curl -fL --retry 3 --retry-delay 2 -o "$tmp/repo.tar.gz" "$ARCHIVE_URL"
  tar -xzf "$tmp/repo.tar.gz" -C "$tmp"
  APK_DIR="$(find "$tmp" -maxdepth 2 -type d -name apk -print -quit)"
  [ -n "$APK_DIR" ] || { echo "ERROR: no apk/ directory found in the archive" >&2; exit 1; }

  mkdir -p "$OUT_DIR"
  rm -f "$OUT_DIR"/controller-agent*.apk "$OUT_DIR"/packages.adb \
    "$OUT_DIR"/setup.sh "$OUT_DIR"/update_repo.sh \
    "$OUT_DIR"/signing.crt
  cp -r "$APK_DIR/." "$OUT_DIR/"
}

build_repo() {
  command -v openssl >/dev/null 2>&1 || { echo "ERROR: openssl is required" >&2; exit 1; }

  SIGNING_KEY="$KEY_DIR/repo.key"
  SIGNING_PUB="$KEY_DIR/repo.pub"
  # Persistent repo-signing keypair - generated on first use, never rotated
  # (a new key would invalidate every already-onboarded device). NIST P-384
  # (secp384r1): ~192-bit classical security - no EC curve is post-quantum.
  if [ ! -f "$SIGNING_KEY" ]; then
    echo "### Generating apk repo-signing keypair at $KEY_DIR ###"
    mkdir -p "$KEY_DIR"
    chmod 700 "$KEY_DIR"
    openssl ecparam -name secp384r1 -genkey -noout -out "$SIGNING_KEY"
    openssl ec -in "$SIGNING_KEY" -pubout -out "$SIGNING_PUB"
  elif [ ! -f "$SIGNING_PUB" ]; then
    echo "### Re-deriving missing repo.pub from the existing repo.key ###"
    openssl ec -in "$SIGNING_KEY" -pubout -out "$SIGNING_PUB"
  else
    echo "### Reusing apk repo-signing keypair at $KEY_DIR ###"
  fi
  # 644 (not 600) so the SDK container's build user can read the mounted key.
  chmod 644 "$SIGNING_KEY" "$SIGNING_PUB"

  echo "### Building the controller-agent package + repo (requires docker/podman) ###"
  export APK_REPO_SIGNING_KEY="$SIGNING_KEY"
  export APK_REPO_SIGNING_PUB="$SIGNING_PUB"
  bash "$REPO_ROOT/scripts/build_device_package.sh"

  mkdir -p "$OUT_DIR"
  cp "$REPO_ROOT"/build/pkg/controller-agent*.apk "$OUT_DIR"/ 2>/dev/null || true
  cp "$REPO_ROOT"/build/pkg/packages.adb "$REPO_ROOT"/build/pkg/signing.crt \
    "$REPO_ROOT"/build/pkg/setup.sh "$REPO_ROOT"/build/pkg/update_repo.sh "$OUT_DIR"/
}

case "$MODE" in
  sync)  sync_repo ;;
  build) build_repo ;;
  *)
    echo "ERROR: unknown mode '$MODE' (expected 'sync' or 'build')" >&2
    exit 1
    ;;
esac

# Publish the repo's CA certificate (ca.crt) alongside the repo files, so
# devices/operators can fetch it from the same HTTPS root when needed.
if [ -f "$REPO_CA_FILE" ]; then
  cp "$REPO_CA_FILE" "$OUT_DIR/ca.crt"
  chmod 644 "$OUT_DIR/ca.crt"
  echo "### Copied repo CA certificate ($REPO_CA_FILE -> ca.crt) ###"
else
  echo "### WARNING: repo CA certificate not found at $REPO_CA_FILE - not publishing ca.crt ###" >&2
fi

echo "### Done - $OUT_DIR now contains: ###"
ls -la "$OUT_DIR"
echo
echo "Serve $OUT_DIR over HTTPS, set OWC_REPO_URL to that base URL"
echo "(and OWC_REPO_SIGNING_PUBKEY when you built your own), then restart"
echo "the controller so onboarding commands use it."
