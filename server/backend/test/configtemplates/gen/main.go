// gen renders internal/configtemplate.Cases' network/system/wireless/usteer/dropbear
// config files to disk, one subdirectory per case - dev/test tooling for
// scripts/dev/test_integration_device_config_templates.sh, which feeds each case's
// files into a real OpenWRT container for `uci`-level validation. Not part
// of the production binary (see cmd/controller).
//
// Usage: go run ./test/configtemplates/gen <output-dir>
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"controller/internal/configtemplate"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gen <output-dir>")
		os.Exit(1)
	}
	outDir := os.Args[1]

	for _, c := range configtemplate.Cases {
		caseDir := filepath.Join(outDir, c.Name)
		if err := os.MkdirAll(caseDir, 0o755); err != nil {
			fatal(err)
		}

		writeRendered(caseDir, "network", func() (string, error) {
			return configtemplate.RenderNetwork(c.Model, c.NetworkSettings, "")
		})
		writeRendered(caseDir, "system", func() (string, error) {
			kind := "router"
			if c.Model.AP {
				kind = "ap"
			}
			return configtemplate.RenderSystem(7, c.Name, kind, c.SystemSettings)
		})
		writeRendered(caseDir, "wireless", func() (string, error) {
			return configtemplate.RenderWireless(c.Model, c.WirelessSettings)
		})

		writeRendered(caseDir, "usteer", func() (string, error) {
			return configtemplate.RenderUsteer(c.Model, c.WirelessSettings, "untagged")
		})

		writeRendered(caseDir, "dropbear", func() (string, error) {
			return configtemplate.RenderSSH(c.SSHSettings)
		})

		fmt.Println("generated", c.Name)
	}
}

func writeRendered(caseDir, kind string, render func() (string, error)) {
	content, err := render()
	if err != nil {
		fatal(fmt.Errorf("%s: %s: %w", caseDir, kind, err))
	}
	if err := os.WriteFile(filepath.Join(caseDir, kind), []byte(content), 0o644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "ERROR:", err)
	os.Exit(1)
}
