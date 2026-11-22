//go:build integration

package integration

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const nullSystem = `{"timezone":null,"timezone_name":null,"urandom_seed_file":null,"require_console_login":null,"syslog_forwarding":null,"syslog_protocol":null,"syslog_server_ip":null,"syslog_server_port":null,"syslog_prefix":null,"syslog_tcp_trailer_null":null,"log_level_kernel":null,"log_level_cron":null,"timeservers":null}`

// TestEndToEndSystemAndWirelessPutAsSentByWebUI sends the bodies the group
// System and Wireless pages produce (every inherited setting null, an
// overridden one with its value) against the real API and DB, reads them back
// raw and resolved, and checks that what the pages must reject is rejected.
func TestEndToEndSystemAndWirelessPutAsSentByWebUI(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()
			globalID, gid := globalAndDefaultGroupIDs(t, apiURL)

			do := func(method, path, body string) (int, string) {
				resp := apiRequest(t, method, apiURL+path, []byte(body))
				defer resp.Body.Close()
				out, _ := io.ReadAll(resp.Body)
				return resp.StatusCode, string(out)
			}
			sysPath := fmt.Sprintf("/api/groups/%d/settings/device_system", gid)
			wlPath := fmt.Sprintf("/api/groups/%d/settings/device_wireless", gid)

			// a VLAN for a wifi to sit on
			if code, out := do(http.MethodPut, fmt.Sprintf("/api/groups/%d/settings/device_network", gid),
				`{"untagged_dhcp":null,"vlans":[{"uid":"0a1b2c","vid":20,"ip_dhcp":false}]}`); code != http.StatusOK {
				t.Fatalf("network setup: %d %s", code, out)
			}

			// system
			if code, out := do(http.MethodPut, sysPath, nullSystem); code != http.StatusOK {
				t.Fatalf("all-inherited system: %d %s", code, out)
			}
			filled := `{"timezone":"CET-1CEST,M3.5.0,M10.5.0/3","timezone_name":"Europe/Berlin","urandom_seed_file":null,"require_console_login":null,"syslog_forwarding":true,"syslog_protocol":"tcp","syslog_server_ip":"logs.example.com","syslog_server_port":1514,"syslog_prefix":"ap's","syslog_tcp_trailer_null":null,"log_level_kernel":null,"log_level_cron":null,"timeservers":["ntp.example.com"]}`
			if code, out := do(http.MethodPut, sysPath, filled); code != http.StatusOK {
				t.Fatalf("filled system: %d %s", code, out)
			}
			_, eff := do(http.MethodGet, fmt.Sprintf("/api/settings/system/group/%d", gid), "")
			for _, want := range []string{`"timezone_name":"Europe/Berlin"`, `"syslog_server_port":1514`, `"syslog_protocol":"tcp"`, `"timeservers":["ntp.example.com"]`} {
				if !strings.Contains(eff, want) {
					t.Errorf("resolved system settings lack %s: %s", want, eff)
				}
			}
			if code, _ := do(http.MethodPut, sysPath, strings.Replace(nullSystem, `"syslog_prefix":null`, `"syslog_prefix":"a\nb"`, 1)); code != http.StatusBadRequest {
				t.Errorf("a line break in the prefix must be rejected, got %d", code)
			}

			// wireless
			wl := func(wifis string) string {
				return `{"country_code":"DE","log_level":null,"wifi_2g_disabled":null,"wifi_2g_ht_mode":"HT20","wifi_2g_channels":null,"wifi_5g_disabled":null,"wifi_5g_ht_mode":null,"wifi_5g_channels":[36,40],"wifi_6g_disabled":null,"wifi_6g_ht_mode":null,"wifi_6g_channels":null,"wifis":` + wifis + `}`
			}
			okWifis := `[{"uid":"a1b2c3","wifi_2g":true,"wifi_5g":true,"wifi_6g":false,"network_untagged":true,"network_vlan_uid":null,"isolate":true,"ssid":"Bob's WiFi","hidden":false,"encryption":"sae-mixed","key":"it's-a-secret","mac_filter_type":"disable","mac_filter_list":null},` +
				`{"uid":"d4e5f6","wifi_2g":true,"wifi_5g":true,"wifi_6g":true,"network_untagged":false,"network_vlan_uid":"0a1b2c","isolate":true,"ssid":"Guest","hidden":true,"encryption":"none","key":"","mac_filter_type":"deny","mac_filter_list":["aa:bb:cc:dd:ee:ff"]}]`
			if code, out := do(http.MethodPut, wlPath, wl(okWifis)); code != http.StatusOK {
				t.Fatalf("filled wireless: %d %s", code, out)
			}
			_, raw := do(http.MethodGet, wlPath, "")
			for _, want := range []string{`"country_code":"DE"`, `"ssid":"Bob's WiFi"`, `"wifi_5g_channels":[36,40]`, `"encryption":"none"`} {
				if !strings.Contains(raw, want) {
					t.Errorf("stored wireless settings lack %s: %s", want, raw)
				}
			}
			if code, out := do(http.MethodPut, wlPath, wl(`null`)); code != http.StatusOK {
				t.Fatalf("inherited wifi list: %d %s", code, out)
			}
			if code, out := do(http.MethodPut, wlPath, wl(`[]`)); code != http.StatusOK {
				t.Fatalf("empty wifi list: %d %s", code, out)
			}

			// the global group cannot be left without a country code
			globalPath := fmt.Sprintf("/api/groups/%d/settings/device_wireless", globalID)
			if code, _ := do(http.MethodPut, globalPath, `{"country_code":null,"wifis":null}`); code != http.StatusBadRequest {
				t.Errorf("global group without a country code: expected 400, got %d", code)
			}
			if code, _ := do(http.MethodDelete, globalPath, ""); code != http.StatusBadRequest {
				t.Errorf("clearing the global group's wireless settings: expected 400, got %d", code)
			}
			if code, out := do(http.MethodPut, globalPath, `{"country_code":"DE","wifis":null}`); code != http.StatusOK {
				t.Errorf("global group with a country code: %d %s", code, out)
			}

			// usteer: stored, resolved with its defaults, per-network flag round-trips
			usteerBody := `{"country_code":"DE","usteer_enabled":true,"usteer_roam_scan_snr":-60,"wifis":[` +
				`{"uid":"a1b2c3","network_untagged":true,"ssid":"office","encryption":"none","usteer":true},` +
				`{"uid":"d4e5f6","network_untagged":true,"ssid":"guest","encryption":"none","usteer":false}]}`
			if code, out := do(http.MethodPut, wlPath, usteerBody); code != http.StatusOK {
				t.Fatalf("usteer settings: %d %s", code, out)
			}
			_, wlEff := do(http.MethodGet, fmt.Sprintf("/api/settings/wireless/group/%d", gid), "")
			for _, want := range []string{`"usteer_enabled":true`, `"usteer_roam_scan_snr":-60`, `"usteer_roam_trigger_snr":-75`, `"usteer_load_balancing_threshold":10`, `"usteer":false`} {
				if !strings.Contains(wlEff, want) {
					t.Errorf("resolved wireless settings lack %s: %s", want, wlEff)
				}
			}
			if code, _ := do(http.MethodPut, wlPath, `{"country_code":"DE","usteer_roam_trigger_snr":-500}`); code != http.StatusBadRequest {
				t.Errorf("an out-of-range usteer value must be rejected, got %d", code)
			}

			for name, wifis := range map[string]string{
				"no password":       `[{"uid":"a1b2c3","network_untagged":true,"ssid":"x","encryption":"sae-mixed","key":""}]`,
				"psk3":              `[{"uid":"a1b2c3","network_untagged":true,"ssid":"x","encryption":"psk3","key":"12345678"}]`,
				"unknown vlan":      `[{"uid":"a1b2c3","network_untagged":false,"network_vlan_uid":"ffffff","ssid":"x","encryption":"none"}]`,
				"line break in key": `[{"uid":"a1b2c3","network_untagged":true,"ssid":"x","key":"12345678\nabc"}]`,
			} {
				if code, _ := do(http.MethodPut, wlPath, wl(wifis)); code != http.StatusBadRequest {
					t.Errorf("%s: expected 400, got %d", name, code)
				}
			}
		})
	}
}
