// Package configtemplate renders the OpenWRT config-file templates
// (server/backend/templates/device/{network,system,wireless}/*.go.tmpl - network
// selects one per hardware mode) against a device's linked model
// (internal/config/openwrt_models) and resolved settings - Roadmap.md B6's template
// rendering engine. Nothing calls Render* from the real dispatch path yet (E14);
// today it's exercised by this package's tests and test/configtemplates/gen.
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

// escapeUCI makes user-supplied text safe inside a single-quoted UCI value: a
// quote is closed, escaped and reopened ('\'' - what `uci export` writes), and
// line breaks and other control characters, which would end the option (or start a
// new one), become spaces. Without this an SSID like `x'\n\toption ...` would write
// its own options into a file that is applied as root.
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

// sanitizeHostname reduces an arbitrary device name to legal hostname chars
// ([a-zA-Z0-9-]): each run of invalid chars collapses to one hyphen, leading/
// trailing hyphens are trimmed, and the result is capped at 50 chars - the template
// prefixes the kind ("ap-"/"router-"), keeping the full hostname under the 64-char
// limit. An empty name yields "" (the template's {{with}} then emits a bare kind
// prefix).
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
