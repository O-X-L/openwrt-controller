package openwrt_models

var (
	MIKROTIK = map[string]OpenWRTModel{
		"MikroTik RouterBOARD wAP G-5HacT2HnD": {  // NOT RECOMMENDED
			AP:               true,
			NICs:             []string{"eth0"},
			MACAddressFile:   "/sys/firmware/mikrotik/hard_config/mac_base",
			Wifi2GDevicePath: "platform/ahb/18100000.wmac",
			Wifi5GDevicePath: "pci0000:00/0000:00:00.0",
			MemoryMB:         64,
			FirmwarePlatform: "ath79/mikrotik",
			FirmwareID:       "mikrotik_routerboard-wap-g-5hact2hnd",
		},
		"MikroTik wAP ac": {
			AP:               true,
			ModeDSA:          true,
			NICs:             []string{"sw-eth1", "sw-eth2"},
			MACAddressFile:   "/sys/firmware/mikrotik/hard_config/mac_base",
			Wifi2GDevicePath: "platform/soc/a000000.wifi",
			Wifi5GDevicePath: "platform/soc/a800000.wifi",
			MemoryMB:         128,
			FirmwarePlatform: "ipq40xx/mikrotik",
			FirmwareID:       "mikrotik_wap-ac",
			CompatVersion:    "1.1",
		},
	}
)
