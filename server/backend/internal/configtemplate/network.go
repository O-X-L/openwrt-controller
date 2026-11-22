package configtemplate

import (
	"controller/internal/config/openwrt_models"
	"controller/internal/types"
)

// NetworkData is templates/device/network/*.go.tmpl's expected data
// root.
type NetworkData struct {
	Model    openwrt_models.OpenWRTModel
	Settings types.EffectiveDeviceNetworkSettings
	// Static is Settings.StaticIPs by VLAN uid (types.UntaggedVLANUID for
	// the untagged network); a missing uid yields the zero value (empty
	// Address), which the template treats as "no static IP".
	Static map[string]types.DeviceStaticIP
	// MACs maps each network (types.UntaggedVLANUID or a VLAN uid) to the
	// MAC address to pin on its interface: the device's own
	// types.DeviceNetworkMAC override for that network if set, else the
	// device's base MAC (types.Device.MACAddress). The pin happens on every
	// interface that has an address (static or DHCP) so the DHCP client uses
	// a stable, reservation-friendly MAC instead of the locally-administered
	// one Linux otherwise assigns to a bridge-VLAN sub-interface. A MAC is
	// only scoped to one L2 domain, so the same base MAC is valid on the
	// management interface and every VLAN; an override only has to differ
	// when two networks share one L2 domain (or a reservation demands it).
	MACs map[string]string
}

// RenderNetwork renders the network config file for a device linked to
// model, given its group's resolved network settings and the device's base
// MAC (pinned on each addressed interface unless the network has its own
// types.DeviceNetworkMAC override in settings.NetworkMACs).
func RenderNetwork(model openwrt_models.OpenWRTModel, settings types.EffectiveDeviceNetworkSettings, mac string) (string, error) {
	static := make(map[string]types.DeviceStaticIP, len(settings.StaticIPs))
	for _, ip := range settings.StaticIPs {
		static[ip.VLANUID] = ip
	}
	// Base MAC on every network first, then the per-network overrides win.
	macs := map[string]string{types.UntaggedVLANUID: mac}
	for _, v := range settings.VLANs {
		macs[v.UID] = mac
	}
	for _, m := range settings.NetworkMACs {
		macs[m.VLANUID] = m.MAC
	}
	file := "default"
	if model.ModeSwitch {
		file = "mode-swconfig"
	} else if model.ModeDSA {
		file = "mode-dsa"
	}

	return renderTemplate("network", file, NetworkData{Model: model, Settings: settings, Static: static, MACs: macs})
}
