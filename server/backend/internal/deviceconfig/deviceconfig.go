// Package deviceconfig renders a device's config files from its group's
// effective settings, and compares them with what was last applied
// successfully (the "config up to date" status).
package deviceconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"controller/internal/config/openwrt_models"
	"controller/internal/configtemplate"
	"controller/internal/db"
	"controller/internal/types"
)

const (
	PathNetwork  = "/etc/config/network"
	PathSystem   = "/etc/config/system"
	PathWireless = "/etc/config/wireless"
	PathUsteer   = "/etc/config/usteer"
	PathSSH      = "/etc/config/dropbear"

	// PathAuthorizedKeys is only part of an update when the group's SSH
	// settings manage it (EffectiveDeviceSSHSettings.AuthorizedKeys non-nil).
	PathAuthorizedKeys = "/etc/dropbear/authorized_keys"
)

// Config status values (types.Device.ConfigStatus).
const (
	StatusUpToDate  = "up_to_date" // what would be rendered now is what was last applied
	StatusOutdated  = "outdated"   // the effective config changed since the last successful apply
	StatusUnknown   = "unknown"    // applied before the hash was recorded, or rendering failed
	StatusUnmanaged = "unmanaged"  // no supported hardware model linked - no config can be rendered
)

// Hash is a stable fingerprint of a set of config files (path and content).
func Hash(files map[string]string) string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write([]byte(files[p]))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Renderer renders device configs, resolving each group's settings only
// once however many of its devices are asked for (a device list).
type Renderer struct {
	store *db.DataStore
	net   map[int]types.EffectiveDeviceNetworkSettings
	sys   map[int]types.EffectiveDeviceSystemSettings
	ssh   map[int]types.EffectiveDeviceSSHSettings
	wl    map[int]types.EffectiveDeviceWirelessSettings
}

func NewRenderer(store *db.DataStore) *Renderer {
	return &Renderer{
		store: store,
		net:   map[int]types.EffectiveDeviceNetworkSettings{},
		sys:   map[int]types.EffectiveDeviceSystemSettings{},
		ssh:   map[int]types.EffectiveDeviceSSHSettings{},
		wl:    map[int]types.EffectiveDeviceWirelessSettings{},
	}
}

func (r *Renderer) network(groupID int) (types.EffectiveDeviceNetworkSettings, error) {
	if v, ok := r.net[groupID]; ok {
		return v, nil
	}
	v, err := r.store.NetworkSettings.ResolveEffectiveNetworkSettings(groupID)
	if err != nil {
		return v, err
	}
	r.net[groupID] = v
	return v, nil
}

func (r *Renderer) wireless(groupID int) (types.EffectiveDeviceWirelessSettings, error) {
	if v, ok := r.wl[groupID]; ok {
		return v, nil
	}
	v, err := r.store.WirelessSettings.ResolveEffectiveWirelessSettings(groupID)
	if err != nil {
		return v, err
	}
	r.wl[groupID] = v
	return v, nil
}

// SSIDs lists the Wi-Fi networks d is configured to broadcast: those of its
// group's effective wireless settings that sit on at least one radio the
// device's model has and that is not switched off. Nothing for a device
// without a supported model. What the config says, not what the device
// reports - an outdated config shows up in the config status.
func (r *Renderer) SSIDs(d types.Device) []types.DeviceSSID {
	if d.Model == nil {
		return nil
	}
	model, ok := openwrt_models.Lookup(*d.Model)
	if !ok {
		return nil
	}
	wl, err := r.wireless(d.GroupID)
	if err != nil {
		return nil
	}
	net, err := r.network(d.GroupID)
	if err != nil {
		return nil
	}
	vids := make(map[string]int, len(net.VLANs))
	for _, v := range net.VLANs {
		vids[v.UID] = v.VID
	}

	radios := []struct {
		band     string
		present  bool
		disabled bool
		on       func(types.DeviceWirelessWIFISettings) *bool
	}{
		{"2g", model.Wifi2GDevicePath != "", wl.Wifi2GDisabled, func(w types.DeviceWirelessWIFISettings) *bool { return w.Wifi2G }},
		{"5g", model.Wifi5GDevicePath != "", wl.Wifi5GDisabled, func(w types.DeviceWirelessWIFISettings) *bool { return w.Wifi5G }},
		{"6g", model.Wifi6GDevicePath != "", wl.Wifi6GDisabled, func(w types.DeviceWirelessWIFISettings) *bool { return w.Wifi6G }},
	}

	var out []types.DeviceSSID
	for _, w := range wl.WIFIs {
		entry := types.DeviceSSID{SSID: w.SSID, Hidden: w.Hidden != nil && *w.Hidden}
		for _, radio := range radios {
			if !radio.present || radio.disabled {
				continue
			}
			if flag := radio.on(w); flag != nil && !*flag { // unset = on, as the template renders it
				continue
			}
			entry.Bands = append(entry.Bands, radio.band)
		}
		if len(entry.Bands) == 0 {
			continue
		}
		if w.NetworkUntagged == nil || !*w.NetworkUntagged {
			if w.NetworkVLANUID != nil {
				if vid, ok := vids[*w.NetworkVLANUID]; ok {
					entry.VLANID = vid
				}
			}
		}
		out = append(out, entry)
	}
	return out
}

// Files renders network, system, wireless, usteer and dropbear (plus the
// authorized_keys file when the SSH settings manage it) for d, whose hardware
// model must be linked and supported.
func (r *Renderer) Files(d types.Device, model openwrt_models.OpenWRTModel) (map[string]string, error) {
	netS, ok := r.net[d.GroupID]
	if !ok {
		var err error
		if netS, err = r.store.NetworkSettings.ResolveEffectiveNetworkSettings(d.GroupID); err != nil {
			return nil, err
		}
		r.net[d.GroupID] = netS
	}
	// Static IPs are device-specific - never part of the cached group value.
	ips, err := r.store.StaticIPs.ListStaticIPs(d.ID)
	if err != nil {
		return nil, err
	}
	netS.StaticIPs = ips

	// Per-network MAC overrides are device-specific too.
	macs, err := r.store.NetworkMACs.ListNetworkMACs(d.ID)
	if err != nil {
		return nil, err
	}
	netS.NetworkMACs = macs

	sysS, ok := r.sys[d.GroupID]
	if !ok {
		if sysS, err = r.store.SystemSettings.ResolveEffectiveSystemSettings(d.GroupID); err != nil {
			return nil, err
		}
		r.sys[d.GroupID] = sysS
	}
	sshS, ok := r.ssh[d.GroupID]
	if !ok {
		if sshS, err = r.store.SSHSettings.ResolveEffectiveSSHSettings(d.GroupID); err != nil {
			return nil, err
		}
		r.ssh[d.GroupID] = sshS
	}
	wlS, ok := r.wl[d.GroupID]
	if !ok {
		if wlS, err = r.store.WirelessSettings.ResolveEffectiveWirelessSettings(d.GroupID); err != nil {
			return nil, err
		}
		r.wl[d.GroupID] = wlS
	}

	if err := checkWifiVLANReferences(netS, wlS); err != nil {
		return nil, err
	}

	if err := checkSystemSettings(sysS); err != nil {
		return nil, err
	}
	if err := checkWirelessSettings(wlS); err != nil {
		return nil, err
	}
	if err := checkSSHSettings(sshS); err != nil {
		return nil, err
	}

	netF, err := configtemplate.RenderNetwork(model, netS, d.MACAddress)
	if err != nil {
		return nil, err
	}
	kind := "router"
	if model.AP {
		kind = "ap"
	}
	sysF, err := configtemplate.RenderSystem(d.ID, d.Name, kind, sysS)
	if err != nil {
		return nil, err
	}
	wlF, err := configtemplate.RenderWireless(model, wlS)
	if err != nil {
		return nil, err
	}
	usteerF, err := configtemplate.RenderUsteer(model, wlS, usteerNetwork(netS))
	if err != nil {
		return nil, err
	}
	sshF, err := configtemplate.RenderSSH(sshS)
	if err != nil {
		return nil, err
	}
	files := map[string]string{PathNetwork: netF, PathSystem: sysF, PathWireless: wlF, PathUsteer: usteerF, PathSSH: sshF}
	if sshS.AuthorizedKeys != nil {
		files[PathAuthorizedKeys] = configtemplate.RenderAuthorizedKeys(sshS.AuthorizedKeys)
	}
	return files, nil
}

// usteerNetwork is the interface the access points talk to each other on: the
// first network the device itself has an address in - the untagged one, then
// each VLAN in order - going by DHCP or a static IP; the untagged network if
// none has one (there is nothing better to pick).
func usteerNetwork(n types.EffectiveDeviceNetworkSettings) string {
	static := make(map[string]bool, len(n.StaticIPs))
	for _, s := range n.StaticIPs {
		static[s.VLANUID] = true
	}
	if n.UntaggedDHCP || static[types.UntaggedVLANUID] {
		return "untagged"
	}
	for _, v := range n.VLANs {
		if v.IPDHCP || static[v.UID] {
			return "vlan_" + v.UID
		}
	}
	return "untagged"
}

// applyChangeWindowMinutes is how recently a config file must have been
// (re)written for its apply command to run. The agent deploys only the files
// that changed - `cp` stamps each target with "now" - right before running the
// apply list, and restores the backups the same way right before re-running it
// on a rollback. The mtime is therefore the per-file "did this change" signal,
// and each apply command is a self-contained shell guard that no-ops when its
// file is older than this window. This is what makes a wireless-only update
// apply just the Wi-Fi, without the agent having to know which file changed.
const applyChangeWindowMinutes = 3

// changedRecently is a POSIX sh condition that is true when path was
// (re)written within applyChangeWindowMinutes.
func changedRecently(path string) string {
	return fmt.Sprintf("find %s -mmin -%d 2>/dev/null | grep -q .", path, applyChangeWindowMinutes)
}

// unchangedRecently is the negation of changedRecently - used by the wireless
// step, whose reload is redundant when the network is being restarted anyway
// (a `network restart` already re-reads /etc/config/wireless).
func unchangedRecently(path string) string {
	return fmt.Sprintf(`[ -z "$(find %s -mmin -%d 2>/dev/null)" ]`, path, applyChangeWindowMinutes)
}

// guardIfChanged wraps body so it only runs when path changed recently. body
// may span several lines; each is indented for readability, matching the
// style of types.APPLY_COMMANDS_USTEER.
func guardIfChanged(path, body string) string {
	return "if " + changedRecently(path) + "; then\n" + indent(body) + "\nfi"
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}

// wifiReloadIfNeeded reloads the Wi-Fi only when the wireless config changed
// and the network did not: when both changed, `network restart` already
// re-reads /etc/config/wireless, so a `wifi reload` on top would only race it.
func wifiReloadIfNeeded() string {
	return "if " + changedRecently(PathWireless) + " && " + unchangedRecently(PathNetwork) + "; then\n" +
		"  " + types.APPLY_COMMANDS_WIRELESS[0] + "\n" +
		"fi"
}

// ApplyCommands are the commands that make the rendered files take effect,
// in order: system, network, wireless, dropbear, then usteer (last, as it may
// have to install its package first). Each one is guarded by the
// mtime of the file it follows (see applyChangeWindowMinutes): the agent still
// runs the whole flat list, but only the steps whose file actually changed do
// anything. `network restart` is the only step that touches the wired network,
// and the firewall stop/disable travels with it - it only matters while the
// network is being reconfigured (a firewall rule must not lock the management
// interface out), and a wireless-only change never restarts the network.
func ApplyCommands() []string {
	return []string{
		guardIfChanged(PathSystem, types.APPLY_COMMANDS_SYSTEM[0]),
		guardIfChanged(PathNetwork, strings.Join([]string{
			types.APPLY_COMMANDS_NETWORK[0],
			// until we manage the firewall-config it could lock us out
			"/etc/init.d/firewall stop 2>/dev/null || true",
			"/etc/init.d/firewall disable || true",
		}, "\n")),
		wifiReloadIfNeeded(),
		guardIfChanged(PathSSH, types.APPLY_COMMANDS_SSH[0]),
		guardIfChanged(PathUsteer, types.APPLY_COMMANDS_USTEER[0]),
	}
}

// checkSystemSettings rejects what would render into a broken system file.
func checkSystemSettings(s types.EffectiveDeviceSystemSettings) error {
	if s.SyslogForwarding && s.SyslogServerIP == "" {
		return fmt.Errorf("syslog forwarding is enabled but no syslog server is set")
	}
	return nil
}

// checkSSHSettings rejects an SSH server nobody could log in to: password
// logins off and the authorized_keys file managed with no keys in it. With
// the file not managed, keys added by hand may still be there, so that is
// allowed.
func checkSSHSettings(s types.EffectiveDeviceSSHSettings) error {
	if s.Enabled && !s.PasswordAuth && s.AuthorizedKeys != nil && len(s.AuthorizedKeys) == 0 {
		return fmt.Errorf("ssh password logins are disabled and no authorized keys are set - nobody could log in")
	}
	return nil
}

// checkWirelessSettings rejects an SSID without a regulatory country: the
// radios would come up with an empty country code.
func checkWirelessSettings(s types.EffectiveDeviceWirelessSettings) error {
	if len(s.WIFIs) > 0 && s.CountryCode == "" {
		return fmt.Errorf("wifi networks are configured but no country code is set")
	}
	return nil
}

// checkWifiVLANReferences fails when a tagged wifi entry points at a VLAN
// (by uid) that is not in the network settings - e.g. one deleted after the
// wifi was saved (the wireless PUT only checks at write time). Rendering it
// anyway would produce a wifi on a non-existent interface.
func checkWifiVLANReferences(netS types.EffectiveDeviceNetworkSettings, wlS types.EffectiveDeviceWirelessSettings) error {
	known := make(map[string]bool, len(netS.VLANs))
	for _, v := range netS.VLANs {
		known[v.UID] = true
	}
	for _, w := range wlS.WIFIs {
		if w.NetworkUntagged != nil && *w.NetworkUntagged {
			continue
		}
		if w.NetworkVLANUID == nil || !known[*w.NetworkVLANUID] {
			return fmt.Errorf("wifi %q (%s) references a VLAN that does not exist in the network settings", w.UID, w.SSID)
		}
	}
	return nil
}

// Status compares what would be rendered for d now with the files of its
// last successful config update (types.Device.LastConfigHash).
func (r *Renderer) Status(d types.Device) string {
	if d.Model == nil {
		return StatusUnmanaged
	}
	if d.LastConfigHash == "" {
		return StatusUnknown
	}
	model, ok := openwrt_models.Lookup(*d.Model)
	if !ok {
		return StatusUnknown
	}
	files, err := r.Files(d, model)
	if err != nil {
		return StatusUnknown
	}
	if Hash(files) == d.LastConfigHash {
		return StatusUpToDate
	}
	return StatusOutdated
}
