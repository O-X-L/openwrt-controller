package configtemplate

import (
	"strings"

	"controller/internal/types"
)

// SSHData is templates/device/dropbear/default.go.tmpl's expected data root.
type SSHData struct {
	Settings types.EffectiveDeviceSSHSettings
}

// RenderSSH renders /etc/config/dropbear from a group's resolved SSH settings.
func RenderSSH(settings types.EffectiveDeviceSSHSettings) (string, error) {
	return renderTemplate("dropbear", "default", SSHData{Settings: settings})
}

// RenderAuthorizedKeys renders /etc/dropbear/authorized_keys: one key per line,
// nothing else (no header comment - the file is read by dropbear itself, not
// by UCI). The keys are validated by the settings API; a line break inside
// one is still dropped here, as it would add a key of its own.
func RenderAuthorizedKeys(keys []string) string {
	var b strings.Builder
	for _, k := range keys {
		k = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(k))
		if k == "" {
			continue
		}
		b.WriteString(k)
		b.WriteByte('\n')
	}
	return b.String()
}
