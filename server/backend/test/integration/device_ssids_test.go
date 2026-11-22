//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"controller/internal/types"
)

// The device list and the device carry the Wi-Fi networks the device is
// configured to broadcast: from its group's wireless settings, on the radios
// its model has, with the VLAN's ID.
func TestEndToEndDeviceSSIDs(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, store, _, cleanup := setupStack(t, driver)
			defer cleanup()
			_, gid := globalAndDefaultGroupIDs(t, apiURL)

			deviceID, _, _ := createDevice(t, apiURL, "it-ssids")
			if got := getDevice(t, apiURL, deviceID); len(got.SSIDs) != 0 {
				t.Fatalf("an unmanaged device has no SSIDs, got %+v", got.SSIDs)
			}
			if err := store.Device.UpdateDeviceModel(deviceID, "OWRT-Controller Test AP (DSA, 1 NIC)"); err != nil {
				t.Fatal(err)
			}

			put := func(path, body string) {
				resp := apiRequest(t, http.MethodPut, apiURL+path, []byte(body))
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("PUT %s: %d", path, resp.StatusCode)
				}
			}
			put(fmt.Sprintf("/api/groups/%d/settings/device_network", gid), `{"untagged_dhcp":null,"vlans":[{"uid":"0a1b2c","vid":20,"ip_dhcp":false}]}`)
			put(fmt.Sprintf("/api/groups/%d/settings/device_wireless", gid), `{"country_code":"DE","wifis":[`+
				`{"uid":"a1b2c3","network_untagged":true,"ssid":"office","encryption":"none","wifi_6g":false},`+
				`{"uid":"d4e5f6","network_untagged":false,"network_vlan_uid":"0a1b2c","ssid":"guest","encryption":"none","wifi_5g":false}]}`)

			ssids := getDevice(t, apiURL, deviceID).SSIDs
			if len(ssids) != 2 || ssids[0].SSID != "office" || ssids[0].VLANID != 0 || len(ssids[0].Bands) != 2 ||
				ssids[1].SSID != "guest" || ssids[1].VLANID != 20 || len(ssids[1].Bands) != 1 || ssids[1].Bands[0] != "2g" {
				t.Fatalf("unexpected SSIDs: %+v", ssids)
			}

			resp := apiRequest(t, http.MethodGet, apiURL+"/api/devices", nil)
			defer resp.Body.Close()
			var list []types.Device
			if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, d := range list {
				if d.ID == deviceID {
					found = true
					if len(d.SSIDs) != 2 {
						t.Errorf("the device list must carry them too, got %+v", d.SSIDs)
					}
				}
			}
			if !found {
				t.Errorf("device missing from the list")
			}
		})
	}
}
