package openwrt_models

var (
	TPLINK = map[string]OpenWRTModel{
		"TP-Link EAP225 v3": {
			AP:               true,
			NICs:             []string{"eth0"},
			Wifi2GDevicePath: "platform/ahb/18100000.wmac",
			Wifi5GDevicePath: "pci0000:00/0000:00:00.0",
			MemoryMB:         128,
			FirmwarePlatform: "ath79/generic",
			FirmwareID:       "tplink_eap225-v3",
		},
		"TP-Link EAP225-Outdoor v1": {
			AP:               true,
			NICs:             []string{"eth0"},
			Wifi2GDevicePath: "platform/soc/18000000.wifi",
			Wifi5GDevicePath: "platform/soc/18000000.wifi+1",
			MemoryMB:         128,
			FirmwarePlatform: "ath79/generic",
			FirmwareID:       "tplink_eap225-outdoor-v1",
		},
		"TP-Link EAP225-Outdoor v3": {
			AP:               true,
			NICs:             []string{"eth0"},
			Wifi2GDevicePath: "platform/ahb/18100000.wmac",
			Wifi5GDevicePath: "pci0000:00/0000:00:00.0",
			MemoryMB:         128,
			FirmwarePlatform: "ath79/generic",
			FirmwareID:       "tplink_eap225-outdoor-v3",
		},
	}
)
