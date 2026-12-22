#!/bin/sh
# Documentation: docs_dev/client/setup.md
# Minimal repo updater: refreshes the apk repo's trust (CA cert, signing key,
# URL) on an already-onboarded device - e.g. after the repo's cert/key rotates
# or the repo moves. Unlike setup.sh it never touches the agent's identity,
# certs or config, and reads no onboarding blob.
#
# Generic - no baked values. Supply via the environment (all non-secret):
#   REPO_APK        base URL of the apk repository
#   REPO_PUBKEY_B64 base64 PEM of the repo-signing public key
#   REPO_CERT_B64   optional base64 CA cert to (re)trust for the repo
set -e

REPO_BASE="${REPO_APK%/}"

TRANSIENT_PKGS="coreutils-base64"

cleanup() {
  echo "Running cleanup.."
  apk del $TRANSIENT_PKGS >/dev/null 2>&1 || true
  apk cache clean >/dev/null 2>&1 || true
}
trap cleanup EXIT

apk update >/dev/null 2>&1 || true
apk add $TRANSIENT_PKGS >/dev/null

if [ -n "${REPO_CERT_B64:-}" ]; then
	echo "Updating repo CA certificate.."
	printf '\n' >> /etc/ssl/certs/ca-certificates.crt
	printf '%s' "$REPO_CERT_B64" | base64 -d >> /etc/ssl/certs/ca-certificates.crt
fi

echo "Updating apk-repository.."
if [ -z "${REPO_BASE:-}" ]; then
  echo "ERROR: REPO_APK is not set" >&2
  exit 1
fi
if [ -z "${REPO_PUBKEY_B64:-}" ]; then
  echo "ERROR: REPO_PUBKEY_B64 is not set" >&2
  exit 1
fi
printf '%s' "$REPO_PUBKEY_B64" | base64 -d > /etc/apk/keys/controller-agent.pem
echo "${REPO_BASE}/packages.adb" > /etc/apk/repositories.d/controller-agent.list

apk update
