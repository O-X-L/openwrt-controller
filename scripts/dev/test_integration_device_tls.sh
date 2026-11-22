#!/usr/bin/env bash
# TLS server-authentication conformance of the client agent's MQTT layer, against the REAL
# controller (embedded mochi-mqtt broker) restarted with a crafted server certificate per
# case, on a real OpenWrt userland per release - so each release's own lua-eco is what gets
# tested (CHANGELOG.md v0.0.43). A feed upgrade that silently weakens server authentication must
# fail here instead of shipping.
#
# Why per-version expectations: found while spiking A6 (observed, not assumed) - lua-eco 3.x
# (OpenWrt 25.12.x) does NOT verify the server hostname/IP against the certificate (and
# exposes no peer-cert API to check it ourselves); 4.x does, given `server_name`. Both reject
# expired certs, unknown CAs, and certs without the server-auth key usage. The accepted
# consequence (docs_dev/client/mqtt-module.md, "Trust model"): on 3.x any cert the trusted CA signed for server use is accepted,
# so the PKI invariant is that the root CA handed to devices only ever issues the controller's
# server cert(s). Device certs carry the client-auth key usage only.
#
# Per case the test asserts the connection outcome AND that a rejected server never saw the
# device's credentials (no "mqtt device authenticated" in the controller log) - the MQTT
# username/password are only sent after the TLS handshake, so a wrongly *accepted* server
# receives them.
#
# Cases (expectation on lua-eco 3.x / 4.x):
#   control-dns     dev server cert, server=localhost                     connect / connect
#   control-ip      dev server cert, server=127.0.0.1 (IP SAN)            connect / connect
#   san-mismatch    CA-signed server cert for another hostname            connect* / reject
#   san-mismatch-ip CA-signed cert with only a DNS SAN, server=127.0.0.1  connect* / reject
#   client-eku      device-style (client-auth only) cert as the server,
#                   SAN matching                                          reject  / reject
#   expired         otherwise valid, expired                              reject  / reject
#   unknown-ca      valid server cert signed by an unrelated CA           reject  / reject
#   (* = documented 3.x limitation: reported as WARN, not a failure. Any OTHER deviation from
#      this table - in either direction for strict cases - fails the test.)
#
# Usage: scripts/dev/test_integration_device_tls.sh
# Env:   OPENWRT_RELEASES  space-separated releases to test (default "25.12.6 snapshot")
#        CASES             subset of the cases above (default: all)
#        PARALLEL=0        run the releases one after another instead of at the same time (default:
#                          parallel - each release gets its own controller and ports)
#        API_PORT / MQTT_PORT  (base ports, default 28443 / 28883; +10 per release)
# Needs: podman or docker, go, curl, jq, openssl (>= 1.1.1; an already-expired test cert is minted with
#        `x509 -not_before/-not_after` where available (OpenSSL >= 3.4), else with `openssl ca -startdate/-enddate`).
# Takes roughly 2 minutes per release.

set -euo pipefail

SELF="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"
cd "$(dirname "$0")/../.."
source scripts/dev/util_device_net_lib.sh

RELEASES="${OPENWRT_RELEASES:-25.12.6 snapshot}"
CASES="${CASES:-control-dns control-ip san-mismatch san-mismatch-ip client-eku expired unknown-ca}"

net_dispatch_parallel "$SELF" 1 $RELEASES

net_init go curl jq openssl
net_select_module
net_build_controller
net_start_controller
net_onboard_device

# ---------------------------------------------------------------------------
# Crafted server certificates
# ---------------------------------------------------------------------------
CERTS="${WORK}/certs"
mkdir -p "$CERTS"

# dev/certs/subca.crt is a bundle (root first, then the sub-CA), and openssl only reads the
# first cert in a file - pull out the one that actually matches subca.key.
SUBCA_CRT="${CERTS}/subca-only.crt"
awk -v d="$CERTS" '/BEGIN CERTIFICATE/ { n++ } { print > (d "/bundle-part-" n ".pem") }' "${WORK}/pki/subca.crt"
want="$(openssl pkey -in "${WORK}/pki/subca.key" -pubout)"
for part in "${CERTS}"/bundle-part-*.pem; do
  if [ "$(openssl x509 -in "$part" -noout -pubkey)" = "$want" ]; then cp "$part" "$SUBCA_CRT"; fi
done
[ -s "$SUBCA_CRT" ] || { echo "ERROR: no cert in dev/certs/subca.crt matches subca.key"; exit 1; }

# sign_leaf <name> <ca_crt> <ca_key> <valid|expired> - signs ${CERTS}/<name>.csr (extensions from <name>.ext)
# into ${CERTS}/<name>.leaf. "expired" means a validity window that ended in 2020. OpenSSL >= 3.4 can
# set that with `x509 -req -not_before/-not_after`; older versions cannot, but `openssl ca
# -startdate/-enddate` has existed for ages - hence the fallback. TLS_TEST_FORCE_OPENSSL_CA=1 forces
# the fallback (to test it on a new OpenSSL).
sign_leaf() {
  local name="$1" ca_crt="$2" ca_key="$3" validity="$4"
  if [ "$validity" != "expired" ]; then
    openssl x509 -req -in "${CERTS}/${name}.csr" -CA "$ca_crt" -CAkey "$ca_key" -CAcreateserial -sha256 -days 30 \
      -extfile "${CERTS}/${name}.ext" -out "${CERTS}/${name}.leaf"
  elif [ -z "${TLS_TEST_FORCE_OPENSSL_CA:-}" ] && openssl x509 -help 2>&1 | grep -q -- -not_before; then
    openssl x509 -req -in "${CERTS}/${name}.csr" -CA "$ca_crt" -CAkey "$ca_key" -CAcreateserial -sha256 \
      -not_before 20200101000000Z -not_after 20200102000000Z \
      -extfile "${CERTS}/${name}.ext" -out "${CERTS}/${name}.leaf"
  else
    local db="${CERTS}/ca-db-${name}"
    mkdir -p "$db"; : >"$db/index.txt"; echo 01 >"$db/serial"
    cat >"$db/ca.cnf" <<EOF
[ ca ]
default_ca = CA_default
[ CA_default ]
database = $db/index.txt
new_certs_dir = $db
serial = $db/serial
default_md = sha256
unique_subject = no
policy = policy_any
[ policy_any ]
commonName = supplied
EOF
    openssl ca -config "$db/ca.cnf" -batch -notext -in "${CERTS}/${name}.csr" -cert "$ca_crt" -keyfile "$ca_key" \
      -startdate 20200101000000Z -enddate 20200102000000Z \
      -extfile "${CERTS}/${name}.ext" -out "${CERTS}/${name}.leaf"
  fi
}

# gen_cert <name> <san> <eku> <valid|expired> <subca|rogue>
# Leaf signed by the device sub-CA (dev/certs/subca.*, the chain real device certs use; the
# broker presents leaf+subca so the device can build the path up to the root it trusts) or by an
# unrelated rogue CA. Writes ${CERTS}/<name>.crt (chain) and ${CERTS}/<name>.key.
gen_cert() {
  local name="$1" san="$2" eku="$3" validity="$4" signer="$5" ca_crt ca_key
  if [ "$signer" = "subca" ]; then ca_crt="$SUBCA_CRT"; ca_key="${WORK}/pki/subca.key"
  else ca_crt="${CERTS}/rogue-ca.crt"; ca_key="${CERTS}/rogue-ca.key"; fi
  openssl ecparam -name prime256v1 -genkey -noout -out "${CERTS}/${name}.key" 2>/dev/null
  openssl req -new -key "${CERTS}/${name}.key" -subj "/CN=${name}" -out "${CERTS}/${name}.csr" 2>/dev/null
  printf 'subjectAltName=%s\nextendedKeyUsage=%s\nkeyUsage=digitalSignature\nbasicConstraints=CA:FALSE\n' "$san" "$eku" >"${CERTS}/${name}.ext"
  sign_leaf "$name" "$ca_crt" "$ca_key" "$validity" 2>/dev/null \
    || { echo "ERROR: could not sign test cert ${name} (openssl $(openssl version | cut -d' ' -f2))"; sign_leaf "$name" "$ca_crt" "$ca_key" "$validity"; exit 1; }
  if [ "$signer" = "subca" ]; then cat "${CERTS}/${name}.leaf" "$ca_crt" >"${CERTS}/${name}.crt"
  else cp "${CERTS}/${name}.leaf" "${CERTS}/${name}.crt"; fi
}

openssl ecparam -name prime256v1 -genkey -noout -out "${CERTS}/rogue-ca.key" 2>/dev/null
openssl req -x509 -new -key "${CERTS}/rogue-ca.key" -sha256 -days 30 -subj "/CN=rogue-ca" \
  -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=keyCertSign" -out "${CERTS}/rogue-ca.crt" 2>/dev/null

SAN_OK='DNS:localhost,IP:127.0.0.1'
gen_cert san-mismatch    'DNS:other.test'  serverAuth valid   subca
gen_cert san-mismatch-ip 'DNS:localhost'   serverAuth valid   subca
gen_cert client-eku      "$SAN_OK"         clientAuth valid   subca
gen_cert expired         "$SAN_OK"         serverAuth expired subca
gen_cert unknown-ca      "$SAN_OK"         serverAuth valid   rogue

# ---------------------------------------------------------------------------
# Case table: <server host the agent is configured with>, <cert to present>, <3.x>, <4.x>
# expectation: connect | reject | connect* (documented limitation: connect = WARN)
# ---------------------------------------------------------------------------
case_host()   { case "$1" in control-ip|san-mismatch-ip) echo 127.0.0.1 ;; *) echo localhost ;; esac; }
case_cert()   { case "$1" in control-*) echo "default" ;; *) echo "${CERTS}/$1" ;; esac; }
case_expect() { # <case> <eco-major>
  local major="$2"
  case "$1" in
    control-dns|control-ip)          echo connect ;;
    san-mismatch|san-mismatch-ip)    [ "$major" -ge 4 ] && echo reject || echo "connect*" ;;
    client-eku|expired|unknown-ca)   echo reject ;;
    *) echo "unknown" ;;
  esac
}

run_case() {
  local c="$1" host cert expect
  host="$(case_host "$c")"; cert="$(case_cert "$c")"; expect="$(case_expect "$c" "$ECO_MAJOR")"
  heading "[$REL] ${c}: server=${host}, expectation on eco ${ECO_MAJOR}.x: ${expect}"
  if [ "$cert" = "default" ]; then net_start_controller; else net_start_controller "${cert}.crt" "${cert}.key"; fi

  # Guard against a vacuous test: the broker must really be presenting the intended certificate.
  local want_cn="$c"; [ "$cert" = "default" ] && want_cn="openwrt-api"
  local got_cn; got_cn="$(net_presented_cn)"
  if [ "$got_cn" != "$want_cn" ]; then
    fail "test setup: broker presents CN='${got_cn}', expected '${want_cn}' - controller did not pick up the crafted cert"
    return
  fi

  local auth_before; auth_before="$(net_auth_count)"
  net_start_sim "$IMAGE" "$host" "$MQTT_PORT" 20

  # decide as soon as there is evidence: connected, or a first TLS error (then give a few
  # more seconds so a reject is not just the first of several attempts that would succeed)
  local deadline=$((SECONDS + 16)) saw_error=0
  while [ "$SECONDS" -lt "$deadline" ]; do
    net_sim_has 'connected to ' && break
    if [ "$saw_error" = 0 ] && net_sim_has 'mqtt error'; then saw_error=1; deadline=$((SECONDS + 5)); fi
    sleep 1
  done
  local connected=0 delta
  net_sim_has 'connected to ' && connected=1
  delta=$(( $(net_auth_count) - auth_before ))
  # (|| true: no error line at all is the normal case when connected - must not trip set -e/pipefail)
  local why; why="$(net_sim_log | grep 'mqtt error' | grep -v ': closed' | head -1 | sed 's/^\[[^]]*\] //' || true)"

  case "$expect" in
    connect)
      if [ "$connected" = 1 ] && [ "$delta" -ge 1 ]; then pass "connected and authenticated"
      else fail "expected to connect but did not (connected=${connected}, controller auth delta=${delta}, ${why:-no error logged})"; net_sim_log | tail -6; fi ;;
    reject)
      if [ "$connected" = 0 ] && [ "$delta" -eq 0 ]; then pass "rejected the server, credentials never sent (${why})"
      elif [ "$connected" = 1 ]; then fail "SECURITY: server was accepted - credentials were sent to it"
      else fail "not connected, but the controller saw $delta authentication(s)"; fi ;;
    'connect*')
      if [ "$connected" = 1 ]; then warn "accepted on eco ${ECO_MAJOR}.x - documented limitation (no hostname check); safe only while the PKI invariant holds (docs_dev/client/mqtt-module.md, Trust model)"
      else pass "rejected (${why}) - eco now verifies the hostname here: update the Trust model section in docs_dev/client/mqtt-module.md"; fi ;;
    *) fail "no expectation defined for case $c" ;;
  esac
  net_stop_sim
}

for REL in $RELEASES; do
  net_prepare_release_image "$REL"
  for c in $CASES; do run_case "$c"; done
done

net_summary
