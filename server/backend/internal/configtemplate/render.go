// Package configtemplate renders the OpenWRT config-file templates
// (server/backend/templates/device/{network,system,wireless}/*.go.tmpl -
// network selects one of several per hardware mode) against a device's
// linked hardware model
// (internal/config/openwrt_models) and resolved settings
// (internal/types.EffectiveDevice{Network,System,Wireless}Settings) -
// closing part of Roadmap.md's B6 ("the actual template-loading/merge/
// rendering engine itself"). Nothing calls this package's Render*
// functions from the actual dispatch path yet (that's Roadmap.md's E14);
// today it's exercised by this package's own tests and by
// test/configtemplates/gen (scripts/dev/test_integration_device_config_templates.sh's
// real-OpenWRT-container validation).
package configtemplate

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"text/template"

	"controller/templates"
)

var (
	regexInvalidHostnameChar = regexp.MustCompile(`[^a-zA-Z0-9\-]`)
	regexHyphenRun           = regexp.MustCompile(`\-+`)
)

// renderTemplate parses and executes exactly one
// templates/device/<kind>/<file>.go.tmpl file - text/template, not
// html/template: these are UCI config files, not HTML, and html/template
// would escape quotes/ampersands/etc. in a way that corrupts the output.
func renderTemplate(kind string, file string, data any) (string, error) {
	if !strings.HasSuffix(file, ".go.tmpl") {
		file = file + ".go.tmpl"
	}
	tmpl, err := template.New(file).Funcs(template.FuncMap{
		"uci":              escapeUCI,
		"sanitizeHostname": sanitizeHostname,
	}).ParseFS(templates.FS, "device/"+kind+"/"+file)
	if err != nil {
		return "", fmt.Errorf("configtemplate: failed to parse %s template: %w", kind, err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("configtemplate: failed to render %s template: %w", kind, err)
	}
	return buf.String(), nil
}

// escapeUCI makes a user-supplied text safe inside a single-quoted UCI
// value: a quote is closed, escaped and reopened ('\” - what `uci export`
// itself writes), and line breaks and other control characters, which would
// end the option (or start a new one), become spaces. Without this an SSID
// such as `x'\n\toption ...` would write its own options into a file that
// is applied as root.
func escapeUCI(v any) string {
	s := fmt.Sprint(v)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\'':
			b.WriteString(`'\''`)
		case r < 0x20 || r == 0x7f:
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sanitizeHostname reduces an arbitrary device name to the characters a
// Linux hostname may contain ([a-zA-Z0-9-]): every run of invalid
// characters (spaces, punctuation, control chars, non-ASCII) collapses to a
// single hyphen, leading/trailing hyphens are trimmed, and the result is
// capped at 50 chars - the template prefixes the device kind ("ap-"/"router-"),
// so the full hostname stays well under the 64-char limit. An empty name
// yields an empty result, which the template's {{with}} turns into a bare
// kind prefix (no trailing hyphen).
func sanitizeHostname(s string) string {
	s = regexInvalidHostnameChar.ReplaceAllString(s, "-")
	s = regexHyphenRun.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 50 {
		s = s[:50]
		s = strings.Trim(s, "-") // truncation may have cut on a hyphen
	}
	return s
}
