package openwrt_models

// DUMMY holds test-only model entries - never a real manufacturer's data,
// so nothing outside this package (internal/configtemplate's fixtures,
// test/e2e/device's fake `ubus call system board` response,
// this package's own tests) depends on a real vendor's model string that
// might get renamed or discontinued - and therefore removed from
// mikrotik.go/tplink.go/ubiquiti.go/zyxel.go - once the product actually
// ships. Covers the three hardware shapes those tests need to
// distinguish: DSA-style with one NIC, DSA-style with multiple bridged
// NICs, and swconfig-style with a switch chip.
//
// These are real entries in Manufacturers/byModel like any other - a
// device could in principle report one of these exact strings and be
// treated as "supported" - but that's a non-issue in practice: none of
// these model strings could ever be a real `ubus call system board`
// output on real hardware.
// DummyMACAddressFile is where the dummy models' MAC address is read from
// (a plaintext file holding one MAC). Test devices - run_dev_device.sh's
// container, test/e2e/device - create it; a container's /sys/class/net/eth0
// may not exist (host networking) or be shared with the host, which is why
// the dummy models don't use the default path. To change a dev device's
// MAC, edit this file in the container (or set DEV_DEVICE_MAC for
// run_dev_device.sh).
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
