// Package templates embeds the OpenWRT config-file templates
// (device/{network,system,wireless,usteer,dropbear}/*.go.tmpl - network
// splits into one file per hardware mode) so internal/configtemplate can
// parse them regardless of the process's working directory - see
// Roadmap.md's B6.
package templates

import "embed"

//go:embed device/*/*.go.tmpl
var FS embed.FS
