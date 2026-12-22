#!/bin/sh
# Documentation: docs_dev/client/setup.md ("update_repo.sh")
set -e

GITHUB_URL="https://raw.githubusercontent.com/O-X-L/openwrt-controller/refs/heads/latest/apk"
CODEBERG_URL="https://codeberg.org/OXL/openwrt-controller/raw/branch/latest/apk"
OXLAPP_URL="https://openwrt-controller.oxl.app/apk"

PUBLIC_PUBKEY_PEM='-----BEGIN PUBLIC KEY-----
MHYwEAYHKoZIzj0CAQYFK4EEACIDYgAEcvukPNLX5IIWPyKM1bhonyjjITBGw57W
saP+jXHsqbynD+m3Rqk+MBSMeU26XePiqwvmf3W02Rkixh37nsEEbKCKDfr2b7k0
+rAFQZr1JJXsCuGOregXYroLJsylVZUG
-----END PUBLIC KEY-----'

KIND="${1:-}"
TARGET="${2:-}"
PUBKEY_B64="${3:-}"

usage() {
  echo "Usage: sh update_repo.sh <public|internal> <github|codeberg|oxl.app|<url>> [<repo-pubkey-b64>]" >&2
  exit 1
}
[ -n "$KIND" ] && [ -n "$TARGET" ] || usage
case "$KIND" in public|internal) ;; *) usage ;; esac

case "$TARGET" in
  github)   REPO_BASE="$GITHUB_URL" ;;
  codeberg) REPO_BASE="$CODEBERG_URL" ;;
  oxl.app)  REPO_BASE="$OXLAPP_URL" ;;
  *)
    if [ "$KIND" = "public" ]; then
      echo "ERROR: a custom <url> is always 'internal' - run: sh update_repo.sh internal $TARGET" >&2
      exit 1
    fi
    REPO_BASE="${TARGET%/}"
    ;;
esac

need_base64=0
[ -n "$PUBKEY_B64" ] && need_base64=1
[ -n "${REPO_CERT_B64:-}" ] && need_base64=1

cleanup() {
  echo "Running cleanup.."
  apk del coreutils-base64 >/dev/null 2>&1 || true
  apk cache clean >/dev/null 2>&1 || true
}
if [ "$need_base64" = "1" ]; then
  apk update >/dev/null 2>&1 || true
  apk add coreutils-base64 >/dev/null
  trap cleanup EXIT
fi

if [ "$KIND" = "internal" ] && [ -n "${REPO_CERT_B64:-}" ]; then
  echo "Updating repo CA certificate.."
  mkdir -p /etc/controller-agent/certs
  chmod 700 /etc/controller-agent/certs
  printf '%s' "$REPO_CERT_B64" | base64 -d > /etc/controller-agent/certs/repo.ca.crt
  chmod 600 /etc/controller-agent/certs/repo.ca.crt
  printf '\n' >> /etc/ssl/certs/ca-certificates.crt
  cat /etc/controller-agent/certs/repo.ca.crt >> /etc/ssl/certs/ca-certificates.crt
fi

echo "Updating apk-repository.."
if [ -n "$PUBKEY_B64" ]; then
  printf '%s' "$PUBKEY_B64" | base64 -d > /etc/apk/keys/controller-agent.pem
else
  if [ "$KIND" = "internal" ]; then
    echo "No repo-pubkey supplied - keeping the project's public signing key (repo must be a synced mirror)."
  fi
  printf '%s\n' "$PUBLIC_PUBKEY_PEM" > /etc/apk/keys/controller-agent.pem
fi
echo "${REPO_BASE}/packages.adb" > /etc/apk/repositories.d/controller-agent.list

apk update && apk list controller-agent
