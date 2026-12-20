#!/usr/bin/env bash
# The onboarding blob decryption on the device (client/setup.sh's decrypt_config; CHANGELOG.md v0.0.43),
# on a real OpenWrt userland per release, against a blob produced by the REAL controller.
#
# Why this exists: setup.sh used to decrypt with `openssl enc`, which pulls libopenssl3 (~6.3 MiB) onto the
# device - even if only transiently during onboarding. It now derives the key with PBKDF2 in lua-eco and runs the
# AES step in uencrypt (mbedTLS). That has to reproduce the OpenSSL container format the backend's
# internal/util.EncryptAES256OpenSSL writes, byte for byte, on every release - and OpenSSL must never reach
# the device. This test fetches an onboarding command from the real controller (POST /api/devices), extracts
# the exact decrypt_config function from client/setup.sh (what ships, not a copy), installs the same
# transient packages setup.sh does into the release's rootfs and checks:
#   - the real blob decrypts, and every field matches what the API returned (ids, key, all three PEMs)
#   - a wrong passphrase, an empty one, a non-base64 blob, a base64 blob that is not an encrypted blob, and
#     a truncated blob each fail with a clear message and print nothing on stdout
#   - no OpenSSL package is installed at any point (libopenssl3 / libcrypto / openssl-util)
# and reports how long the key derivation takes and how much disk the tool chain needs.
#
# The full onboarding flow (apk trust, package install, transient-package removal, failing onboarding
# leaving nothing behind) is covered by scripts/dev/test_integration_device_setup.sh, which needs the SDK-built package.
#
# Usage: scripts/dev/test_integration_device_decrypt.sh
# Env:   OPENWRT_RELEASES  space-separated releases to test (default "25.12.6 snapshot")
#        PARALLEL=0        run the releases one after another instead of at the same time
# Needs: podman or docker, go, curl, jq. Takes about a minute.

set -euo pipefail

SELF="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"
cd "$(dirname "$0")/../.."
source scripts/dev/util_device_net_lib.sh

RELEASES="${OPENWRT_RELEASES:-25.12.6 snapshot}"
net_dispatch_parallel "$SELF" 1 $RELEASES

net_init go curl jq
net_build_controller
net_start_controller
net_onboard_device

# ---------------------------------------------------------------------------
# The real onboarding command, and the exact function that ships
# ---------------------------------------------------------------------------
ONBOARDING_JSON="${WORK}/dev/onboarding.json"
# The API returns the encrypted blob directly (onboarding_blob), the same
# value the chunked onboarding command reassembles on the device - no need to
# parse it back out of the (now printf-chunked) command.
BLOB="$(jq -r .onboarding_blob "$ONBOARDING_JSON")"
{ [ -n "$BLOB" ] && [ "$BLOB" != "null" ]; } || { fail "the API response has no onboarding_blob"; exit 1; }

SETUP_SH="${SETUP_SH:-client/setup.sh}"   # (override: point the test at a modified copy, to check it can fail)
awk '/^decrypt_config\(\) \{/,/^\}$/' "$SETUP_SH" > "${WORK}/decrypt_config.sh"
[ "$(wc -l < "${WORK}/decrypt_config.sh")" -gt 20 ] || { fail "could not extract decrypt_config from ${SETUP_SH}"; exit 1; }

# a snippet that measures persistent storage like scripts/dev/test_integration_device_setup.sh does
cat > "${WORK}/measure.sh" <<'MEASURE'
total=0
for d in /*; do
  case "$d" in /tmp|/proc|/sys|/dev) continue ;; esac
  [ -e "$d" ] || continue
  sz=$(du -sk "$d" 2>/dev/null | cut -f1)
  total=$((total + sz))
done
echo "$total"
MEASURE

# ---------------------------------------------------------------------------
# One release
# ---------------------------------------------------------------------------
for REL in $RELEASES; do
  ROOTFS="$(OPENWRT_RELEASE="$REL" bash client/test/build_openwrt_rootfs_image.sh 2>/dev/null)"
  release_label="$(OPENWRT_RELEASE="$REL" "$CONTAINER_ENGINE" run --rm "$ROOTFS" sh -c '. /etc/openwrt_release; echo "$DISTRIB_RELEASE"')"
  echo
  heading "=== OpenWrt ${REL} (rootfs reports ${release_label}) ==="

  OUT="${WORK}/out-${REL}"; mkdir -p "$OUT"; chmod 777 "$OUT"

  # --- the NEW tool chain, exactly the packages setup.sh installs for the decrypt ---
  "$CONTAINER_ENGINE" run --rm --network=host \
    -e BLOB="$BLOB" -e PASS="$NET_ONBOARDING_PASSPHRASE" \
    -v "${WORK}/decrypt_config.sh":/t/fn.sh:ro -v "${WORK}/measure.sh":/t/measure.sh:ro -v "$OUT":/out \
    "$ROOTFS" sh -c '
      apk update >/dev/null 2>&1
      before=$(sh /t/measure.sh)
      apk add coreutils-base64 uencrypt-mbedtls lua-eco-hmac lua-eco-sha256 >/dev/null 2>&1 || { echo "RESULT install fail"; exit 0; }
      echo "INFO new tool chain disk: $(( $(sh /t/measure.sh) - before )) KB"
      . /t/fn.sh

      s=$(date +%s)
      if decrypt_config "$BLOB" "$PASS" > /out/blob.txt 2>/tmp/e; then echo "RESULT correct pass"; else echo "RESULT correct fail"; cat /tmp/e; fi
      echo "INFO key derivation + decrypt took $(( $(date +%s) - s )) s"

      expect_failure() {  # <name> <message-pattern> <blob> <passphrase>
        if o=$(decrypt_config "$3" "$4" 2>/tmp/e); then echo "RESULT $1 fail succeeded-unexpectedly"; return; fi
        if [ -n "$o" ]; then echo "RESULT $1 fail printed-output-on-failure"; return; fi
        if grep -qi "$2" /tmp/e; then echo "RESULT $1 pass"; else echo "RESULT $1 fail unclear-message: $(cat /tmp/e)"; fi
      }
      expect_failure wrong-passphrase   "wrong passphrase"  "$BLOB" "definitely-not-the-passphrase"
      expect_failure empty-passphrase   "derive the decryption key" "$BLOB" ""
      expect_failure not-base64         "not valid base64"  "!!! this is not base64 !!!" "$PASS"
      expect_failure not-an-encrypted-blob "not an encrypted blob" "$(echo "plain text, not encrypted at all, just long enough" | base64 | tr -d "\n")" "$PASS"
      expect_failure truncated-blob     "wrong passphrase"  "$(printf "%s" "$BLOB" | head -c 60)" "$PASS"

      if apk info -e libopenssl3 libcrypto3 openssl-util 2>/dev/null | grep -q .; then
        echo "RESULT no-openssl fail $(apk info -e libopenssl3 libcrypto3 openssl-util | tr "\n" " ")"
      else
        echo "RESULT no-openssl pass"
      fi
    ' | tee "${OUT}/report.txt"

  # --- verdicts ---
  for case_name in correct wrong-passphrase empty-passphrase not-base64 not-an-encrypted-blob truncated-blob no-openssl; do
    line="$(grep "^RESULT ${case_name} " "${OUT}/report.txt" || true)"
    case "$line" in
      *" pass"*) pass "$case_name" ;;
      "")        fail "$case_name: no result reported (install failed?)" ;;
      *)         fail "${line#RESULT }" ;;
    esac
  done

  # --- the decrypted content must equal what the real API returned ---
  if [ -s "${OUT}/blob.txt" ]; then
    field() { sed -n "s/^$1=//p" "${OUT}/blob.txt" | head -1; }
    check_field() {  # <name> <got> <want>
      if [ "$2" = "$3" ]; then pass "decrypted $1 matches the API response"; else fail "decrypted $1 differs from the API response"; fi
    }
    check_field connect_id  "$(field connect_id)"  "$(jq -r .connect_id "$ONBOARDING_JSON")"
    check_field connect_key "$(field connect_key)" "$(jq -r .connect_key "$ONBOARDING_JSON")"
    check_field server      "$(field server)"      "localhost"
    check_field server_port "$(field server_port)" "$MQTT_PORT"
    check_field ca_cert     "$(field ca_cert | base64 -d)"     "$(jq -r .ca_cert_pem "$ONBOARDING_JSON")"
    check_field client_cert "$(field client_cert | base64 -d)" "$(jq -r .client_cert_pem "$ONBOARDING_JSON")"
    check_field client_key  "$(field client_key | base64 -d)"  "$(jq -r .client_key_pem "$ONBOARDING_JSON")"
  else
    fail "nothing was decrypted, no field checks possible"
  fi
done

net_summary
