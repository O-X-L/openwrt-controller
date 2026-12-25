package openwrt_models

var (
	ZYXEL = map[string]OpenWRTModel{
		"Zyxel NWA50AX Pro": {
			AP:               true,
			ModeDSA:          true,
			NICs:             []string{"eth0"},
			Wifi2GDevicePath: "platform/soc/18000000.wifi",
			Wifi5GDevicePath: "platform/soc/18000000.wifi+1",
			MemoryMB:         512,
			FirmwarePlatform: "mediatek/filogic",
			FirmwareID:       "zyxel_nwa50ax-pro",
		},
		"Zyxel NWA50AX": {
			AP:               true,
			ModeDSA:          true,
			NICs:             []string{"lan"},
			Wifi2GDevicePath: "1e140000.pcie/pci0000:00/0000:00:01.0/0000:02:00.0",
			Wifi5GDevicePath: "1e140000.pcie/pci0000:00/0000:00:01.0/0000:02:00.0+1",
			MemoryMB:         256,
			FirmwarePlatform: "ramips/mt7621",
			FirmwareID:       "zyxel_nwa50ax",
		},
	}
)
