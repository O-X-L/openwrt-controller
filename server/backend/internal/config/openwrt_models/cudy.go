package openwrt_models

var (
	CUDY = map[string]OpenWRTModel{
		"Cudy AP3000 Outdoor v1": {
			AP:               true,
			NICs:             []string{"eth0"},
			Wifi2GDevicePath: "platform/soc/18000000.wifi",
			Wifi5GDevicePath: "platform/soc/18000000.wifi+1",
			MemoryMB:         256,
			FirmwarePlatform: "mediatek/filogic",
			FirmwareID:       "cudy_ap3000outdoor-v1",
		},
	}
)
