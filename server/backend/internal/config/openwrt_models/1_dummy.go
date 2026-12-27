package openwrt_models

// DUMMY holds test-only model entries, so nothing outside this package
// (configtemplate's fixtures, test/e2e/device's fake `ubus call system board`
// response, this package's tests) depends on a real vendor's model string that
// might get renamed or removed once the product ships. Covers the three hardware
// shapes those tests distinguish: DSA with one NIC, DSA with multiple bridged
// NICs, and swconfig with a switch chip. These are real entries in
// Manufacturers/byModel, but no real device could ever report these exact strings.
//
// DummyMACAddressFile is where the dummy models' MAC address is read from (a
// plaintext file holding one MAC). Test devices create it; a container's
// /sys/class/net/eth0 may not exist (host networking) or be shared with the host,
// which is why the dummy models don't use the default path. To change a dev
// device's MAC, edit this file (or set DEV_DEVICE_MAC for run_dev_device.sh).
const DummyMACAddressFile = "/etc/owrt-controller-test-mac"

var DUMMY = map[string]OpenWRTModel{
	"OWRT-Controller Test AP (default, 1 NIC)": {
		AP:               true,
		ModeDSA:          false,
		ModeSwitch:       false,
		MACAddressFile:   DummyMACAddressFile,
		NICs:             []string{"eth0"},
		Wifi2GDevicePath: "platform/test/wifi2g",
		Wifi5GDevicePath: "platform/test/wifi5g",
	},
	"OWRT-Controller Test AP (DSA, 1 NIC)": {
		AP:               true,
		ModeDSA:          true,
		MACAddressFile:   DummyMACAddressFile,
		NICs:             []string{"eth0"},
		Wifi2GDevicePath: "platform/test/wifi2g",
		Wifi5GDevicePath: "platform/test/wifi5g",
	},
	"OWRT-Controller Test AP (DSA, 2 NIC)": {
		AP:               true,
		ModeDSA:          true,
		MACAddressFile:   DummyMACAddressFile,
		NICs:             []string{"eth0", "eth1"},
		Wifi2GDevicePath: "platform/test/wifi2g",
		Wifi5GDevicePath: "platform/test/wifi5g",
	},
	"OWRT-Controller Test AP (swconfig)": {
		AP:               true,
		ModeSwitch:       true,
		MACAddressFile:   DummyMACAddressFile,
		NICs:             []string{"eth0"},
		SwitchPorts:      []int{0, 1, 2},
		Wifi2GDevicePath: "platform/test/wifi2g",
		Wifi5GDevicePath: "platform/test/wifi5g",
	},
}
