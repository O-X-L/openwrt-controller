// Command devcerts generates the dev PKI (root CA, sub-CA, server cert) into a directory - the
// replacement for dev/certs/easyrsa/build.sh, reusing internal/pki.Bootstrap (OWC_PKI_AUTO_INIT).
// Idempotent: existing files are left untouched, so re-running doesn't invalidate onboarded dev
// devices (unlike the old script). To force a fresh PKI, delete the files first.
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

	// Names/IPs the dev server cert must be valid for: the compose service name, default device
	// endpoint, and loopback names.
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
