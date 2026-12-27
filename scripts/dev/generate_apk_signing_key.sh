#!/usr/bin/env bash
# Generates the apk repo-signing keypair used to sign the client apk package/index
# (scripts/build_device_package.sh) and let onboarded devices trust that repo
# (internal/onboarding.BuildOnboardingCommand embeds the public half; see
# dev/docker-compose.yml's OWC_APK_TRUST_PUBKEY_FILE). Unrelated to the x509 PKI
# cmd/devcerts sets up - a raw EC keypair for apk's own adbsign/mkndx, not a
# certificate. Curve is NIST P-384 (secp384r1): ~192-bit classical security
# (P-256 is ~128-bit) at negligible size/cost for the embedded pubkey. No EC curve
# is post-quantum - Shor's algorithm breaks ECDLP regardless of size.
#
# Idempotent: does nothing if the keypair exists, so re-running
# scripts/dev/init_dev.sh doesn't rotate it out from under a running dev stack.

set -euo pipefail

cd "$(dirname "$0")/../.."

mkdir -p dev/certs
OUT=dev/certs/apk-repo-signing

if [ -f "${OUT}.key" ] && [ -f "${OUT}.pub" ]; then
  echo "apk repo-signing keypair already exists, skipping."
  exit 0
fi

openssl ecparam -name secp384r1 -genkey -noout -out "${OUT}.key"
openssl ec -in "${OUT}.key" -pubout -out "${OUT}.pub"

chmod 644 "${OUT}.key" "${OUT}.pub"
