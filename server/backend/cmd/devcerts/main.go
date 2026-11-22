// Command devcerts generates the development PKI (root CA, sub-CA and server
// certificate) into a directory - the replacement for the old easyrsa-based
// dev/certs/easyrsa/build.sh, reusing the exact same internal/pki.Bootstrap the
// controller runs at startup (OWC_PKI_AUTO_INIT). It produces the files
// dev/docker-compose.yml and the test scripts expect under dev/certs/: ca.crt,
// subca.crt, subca.key, api.crt, api.key (plus the clients/ directory the
// controller writes issued device certs into).
//
// Idempotent: existing files are left untouched, so re-running it does not
// invalidate already-onboarded dev devices (unlike the old easyrsa script, which
// wiped and regenerated everything). To force a fresh PKI, delete the files first.
//
// Usage: go run ./cmd/devcerts [-dir dev/certs]
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"controller/internal/pki"
)

func main() {
	dir := flag.String("dir", "../../dev/certs", "directory to write the PKI into")
	flag.Parse()

	// The names/IPs the dev server certificate must be valid for: the
	// docker-compose service name (api), the default device endpoint, and the
	// loopback names the browser/dev-server reach the API by.
	hosts := []string{"api", "openwrt.internal", "localhost", "127.0.0.1"}
	paths := pki.BootstrapPathsFor(
		filepath.Join(*dir, "ca.crt"),
		filepath.Join(*dir, "subca.crt"),
		filepath.Join(*dir, "subca.key"),
		filepath.Join(*dir, "api.crt"),
		filepath.Join(*dir, "api.key"),
	)

	if err := os.MkdirAll(*dir, 0o755); err != nil {
		log.Fatalf("devcerts: %v", err)
	}
	created, err := pki.Bootstrap(paths, hosts)
	if err != nil {
		log.Fatalf("devcerts: %v", err)
	}
	if len(created) > 0 {
		log.Printf("devcerts: created %v", created)
	} else {
		log.Printf("devcerts: PKI already present in %s", *dir)
	}

	clients := filepath.Join(*dir, "clients")
	if err := os.MkdirAll(clients, 0o755); err != nil {
		log.Fatalf("devcerts: %v", err)
	}
	if err := os.Chmod(clients, 0o777); err != nil {
		log.Fatalf("devcerts: %v", err)
	}
}
