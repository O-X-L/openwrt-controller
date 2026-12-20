#!/bin/sh
# Documentation: https://github.com/O-X-L/openwrt-controller/blob/latest/docs_dev/client/setup.md
# Onboarding script. The controller's onboarding command fetches this script
# and pipes the encrypted config blob into it. Nothing is baked into this
# script - the blob (decrypted on-device with the onboarding passphrase)
# carries the agent's identity + certificates AND the repo URL, repo-signing
# pubkey and agent compatibility line needed to install the package. Keeping
# those values in the (encrypted) blob keeps the onboarding command short and
# hides them from casual tampering in transit.
#
# Run it with an optional argument to install from a local .apk instead of the
# repo (offline onboarding): `sh setup.sh local` (glob /tmp/controller-agent-*.apk)
# or `sh setup.sh /path/to/controller-agent.apk`.
set -e

# Packages needed only during onboarding and removed again by cleanup() on exit.
# The lua-eco hash modules are only for decrypt_config's PBKDF2 - the agent's own
# runtime deps (lua-eco, lua-eco-mqtt, ...) come from the package's Makefile
# DEPENDS and are deliberately NOT listed here. curl is installed by the
# onboarding command itself (to fetch this script), not here, but is transient too.
TRANSIENT_PKGS="curl coreutils-base64 coreutils-stty uencrypt-mbedtls lua-eco-hmac lua-eco-sha256"

cleanup() {
  echo "Running cleanup.."
  apk del $TRANSIENT_PKGS >/dev/null 2>&1 || true
  apk cache clean >/dev/null 2>&1 || true
}
trap cleanup EXIT

decrypt_config() {
  dc_work=$(mktemp -d) || { echo "ERROR: cannot create a temporary directory" >&2; return 1; }

  if ! echo "$1" | base64 -d > "$dc_work/blob" 2>/dev/null || [ ! -s "$dc_work/blob" ]; then
    echo "ERROR: the onboarding config is not valid base64 - was the command copied completely?" >&2
    rm -rf "$dc_work"; return 1
  fi

  cat > "$dc_work/kdf.lua" <<'KDF_EOF'
local hmac = require("eco.hash.hmac")
local sha256 = require("eco.hash.sha256")
local hex = require("eco.encoding.hex")

local pass = os.getenv("PBKDF2_PASSPHRASE")
if not pass or pass == "" then
    io.stderr:write("no passphrase given\n")
    os.exit(2)
end

local f = io.open(arg[1], "rb")
local raw = f and f:read("a")
if f then f:close() end
if not raw or #raw < 32 or raw:sub(1, 8) ~= "Salted__" then
    io.stderr:write("not an OpenSSL-encrypted config blob\n")
    os.exit(3)
end
local salt, ciphertext = raw:sub(9, 16), raw:sub(17)

local function block(i)
    local u = hmac.sum(sha256, pass, salt .. string.pack(">I4", i))
    local t = { u:byte(1, -1) }
    for _ = 2, 10000 do
        u = hmac.sum(sha256, pass, u)
        for k = 1, 32 do t[k] = t[k] ~ u:byte(k) end
    end
    return string.char(table.unpack(t))
end

local derived = block(1) .. block(2)
local out = io.open(arg[2], "wb")
out:write(ciphertext)
out:close()
io.write(hex.encode(derived:sub(1, 32)), " ", hex.encode(derived:sub(33, 48)))
KDF_EOF

  dc_rc=0
  dc_keyiv=$(PBKDF2_PASSPHRASE="$2" eco "$dc_work/kdf.lua" "$dc_work/blob" "$dc_work/ct" 2>"$dc_work/err") || dc_rc=$?
  if [ "$dc_rc" -eq 3 ]; then
    echo "ERROR: the onboarding config is not an encrypted blob - was the command copied completely?" >&2
    rm -rf "$dc_work"; return 1
  elif [ "$dc_rc" -ne 0 ]; then
    echo "ERROR: could not derive the decryption key ($(cat "$dc_work/err" 2>/dev/null))" >&2
    rm -rf "$dc_work"; return 1
  fi

  dc_out=$(uencrypt -d -c aes-256-cbc -k "${dc_keyiv% *}" -i "${dc_keyiv#* }" < "$dc_work/ct" 2>/dev/null | zcat 2>/dev/null) || dc_out=""
  rm -rf "$dc_work"
  if [ -z "$dc_out" ]; then
    echo "ERROR: could not decrypt the onboarding config - wrong passphrase?" >&2
    return 1
  fi
  printf '%s\n' "$dc_out"
}

echo "Installing dependencies.."
apk update >/dev/null
apk add $TRANSIENT_PKGS >/dev/null

CONFIG_BLOB_ENC=$(cat)

if [ -n "${ONBOARDING_PASSPHRASE:-}" ]; then
  CONFIG_ENC_PASSPHRASE="$ONBOARDING_PASSPHRASE"
else
  printf "Enter onboarding passphrase: "
  stty -echo < /dev/tty
  read CONFIG_ENC_PASSPHRASE < /dev/tty
  stty echo < /dev/tty
  printf "\n"
fi

echo "Decrypting onboarding config.."
if ! CONFIG_BLOB=$(decrypt_config "$CONFIG_BLOB_ENC" "$CONFIG_ENC_PASSPHRASE"); then
  echo "ERROR: onboarding aborted - nothing was configured; run the onboarding command again." >&2
  exit 1
fi

get_field() {
  echo "$CONFIG_BLOB" | sed -n "s/^$1=//p"
}

SERVER=$(get_field server)
SERVER_PORT=$(get_field server_port)
CONNECT_ID=$(get_field connect_id)
CONNECT_KEY=$(get_field connect_key)
REPO_URL=$(get_field repo_url)
REPO_PUBKEY_B64=$(get_field repo_pubkey_b64)
AGENT_COMPAT=$(get_field agent_compat)

if [ -z "$SERVER" ] || [ -z "$CONNECT_ID" ] || [ -z "$CONNECT_KEY" ]; then
  echo "ERROR: the decrypted onboarding config is incomplete (server/connect_id/connect_key) - nothing was configured." >&2
  exit 1
fi

# --- Package install: from the repo (default) or a local .apk (offline) ---
install_from_repo() {
  echo "Adding apk-repository & installing controller-agent.."
  if [ -z "$REPO_URL" ]; then
    echo "ERROR: the onboarding config has no repo_url - nothing was installed." >&2
    exit 1
  fi
  if [ -z "$REPO_PUBKEY_B64" ]; then
    echo "ERROR: the onboarding config has no repo_pubkey_b64 - nothing was installed." >&2
    exit 1
  fi
  echo "$REPO_PUBKEY_B64" | base64 -d > /etc/apk/keys/controller-agent.pem
  echo "${REPO_URL%/}/packages.adb" > /etc/apk/repositories.d/controller-agent.list

  apk update >/dev/null
  if [ -n "$AGENT_COMPAT" ]; then
    apk add "controller-agent~${AGENT_COMPAT}"
  else
    apk add controller-agent
  fi
}

install_from_local() {
  # $1 = the .apk to install (a path or a glob); defaults to /tmp/controller-agent-*.apk.
  LOCAL_APK="${1:-/tmp/controller-agent-*.apk}"
  echo "Installing controller-agent (offline, from a local .apk).."
  if ! ls $LOCAL_APK >/dev/null 2>&1; then
    echo "ERROR: no controller-agent .apk found at $LOCAL_APK - copy the package there first (e.g. scp build/pkg/controller-agent-*.apk root@<device>:/tmp/)" >&2
    exit 1
  fi
  if [ -n "$REPO_PUBKEY_B64" ]; then
    echo "$REPO_PUBKEY_B64" | base64 -d > /etc/apk/keys/controller-agent.pem
  fi
  apk update >/dev/null
  apk add --allow-untrusted $LOCAL_APK
}

# Arg 1 selects how the agent package is installed:
#   (no arg)     from the configured apk repository (online onboarding)
#   "local"      from /tmp/controller-agent-*.apk (offline)
#   "<path>.apk" from that exact local .apk file
case "${1:-}" in
  local) install_from_local "/tmp/controller-agent-*.apk" ;;
  *.apk) install_from_local "$1" ;;
  *)     install_from_repo ;;
esac

mkdir -p /etc/controller-agent/certs
get_field ca_cert | base64 -d > /etc/controller-agent/certs/ca.crt
get_field client_cert | base64 -d > /etc/controller-agent/certs/client.crt
get_field client_key | base64 -d > /etc/controller-agent/certs/client.key
chmod 600 /etc/controller-agent/certs/client.key

cat > /etc/config/controller-agent << EOF
config agent 'main'
	option server '$SERVER'
	option server_port '$SERVER_PORT'
	option connect_id '$CONNECT_ID'
	option connect_key '$CONNECT_KEY'
EOF
chmod 600 /etc/config/controller-agent

echo "Enabling & starting service.."
/etc/init.d/controller-agent enable
/etc/init.d/controller-agent start
echo "Agent successfully installed and running!"

date > /etc/controller-agent/.timestamp-onboarding.txt
