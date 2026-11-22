//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
)

// TestEndToEndNetworkSettingsPutAsSentByWebUI sends the exact bodies the
// group network page produces (untagged_dhcp null = inherit, vlans null =
// inherit, or a VLAN list) against the real HTTP API and DB.
func TestEndToEndNetworkSettingsPutAsSentByWebUI(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
			url := fmt.Sprintf("%s/api/groups/%d/settings/device_network", apiURL, defaultGroupID)

			for name, body := range map[string]string{
				"add a VLAN":                   `{"untagged_dhcp":null,"vlans":[{"uid":"a1b2c3","vid":10,"ip_dhcp":false}]}`,
				"add a DHCP VLAN":              `{"untagged_dhcp":true,"vlans":[{"uid":"a1b2c3","vid":10,"ip_dhcp":true},{"uid":"d4e5f6","vid":20,"ip_dhcp":false}]}`,
				"untagged only, VLANs inherit": `{"untagged_dhcp":false,"vlans":null}`,
				"empty VLAN list":              `{"untagged_dhcp":null,"vlans":[]}`,
				"everything inherited":         `{"untagged_dhcp":null,"vlans":null}`,
			} {
				resp := apiRequest(t, http.MethodPut, url, []byte(body))
				out, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Errorf("%s: expected 200, got %d: %s", name, resp.StatusCode, out)
				}
				if !json.Valid(out) {
					t.Errorf("%s: response is not valid JSON: %q", name, out)
				}
				for _, u := range []string{url, fmt.Sprintf("%s/api/settings/network/group/%d", apiURL, defaultGroupID)} {
					g := apiRequest(t, http.MethodGet, u, nil)
					gb, _ := io.ReadAll(g.Body)
					g.Body.Close()
					if g.StatusCode != http.StatusOK || !json.Valid(gb) {
						t.Errorf("%s: GET %s -> %d %q", name, u, g.StatusCode, gb)
					}
				}
			}
		})
	}
}
