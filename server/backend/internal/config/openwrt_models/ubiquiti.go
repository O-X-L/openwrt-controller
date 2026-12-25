package openwrt_models

var (
	UBIQUITI = map[string]OpenWRTModel{
		"Ubiquiti UniFi AP Pro": {
			AP:               true,
			NICs:             []string{"eth0"},
			ModeSwitch:       true,
			SwitchPorts:      []int{0, 2, 3},
			Wifi2GDevicePath: "platform/ahb/18100000.wmac",
			Wifi5GDevicePath: "pci0000:00/0000:00:00.0",
			MemoryMB:         128,
			FirmwarePlatform: "ath79/generic",
			FirmwareID:       "ubnt_unifi-ap-pro",
		},
		"Ubiquiti UniFi AC Pro": {
			AP:               true,
			NICs:             []string{"eth0"},
			ModeSwitch:       true,
			SwitchPorts:      []int{0, 2, 3},
			Wifi2GDevicePath: "platform/ahb/18100000.wmac",
			Wifi5GDevicePath: "pci0000:00/0000:00:00.0",
			MemoryMB:         128,
			FirmwarePlatform: "ath79/generic",
			FirmwareID:       "ubnt_unifiac-pro",
		},
	}
)
