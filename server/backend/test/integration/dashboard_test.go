//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// TestEndToEndDashboardEndpoint checks GET /api/stats_group/{id}/dashboard
// against the real stack: every chart series, per-SSID Wi-Fi data and the
// per-device overview in one response - the single-request replacement for the
// six per-metric calls the dashboard used to make.
func TestEndToEndDashboardEndpoint(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
			_, _, _ = createDevice(t, apiURL, "it-dashboard-device")

			resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/stats_group/%d/dashboard?granularity=5m", apiURL, defaultGroupID), nil)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 from the dashboard endpoint, got %d", resp.StatusCode)
			}

			var dash struct {
				GroupID int `json:"group_id"`
				Series  map[string]struct {
					Points []interface{} `json:"points"`
				} `json:"series"`
				WifiSSID struct {
					Points []interface{} `json:"points"`
				} `json:"wifi_ssid"`
				Devices []struct {
					Name string `json:"name"`
				} `json:"devices"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&dash); err != nil {
				t.Fatalf("failed to decode the dashboard response: %v", err)
			}
			if dash.GroupID != defaultGroupID {
				t.Errorf("expected group_id %d, got %d", defaultGroupID, dash.GroupID)
			}
			for _, task := range []string{"cpu-load", "ram-usage", "agent-memory", "diskspace-usage-main", "diskspace-usage-tmp"} {
				if _, ok := dash.Series[task]; !ok {
					t.Errorf("missing %q series in the dashboard response", task)
				}
			}
			if len(dash.Devices) != 1 || dash.Devices[0].Name != "it-dashboard-device" {
				t.Errorf("expected the one device in the overview, got %+v", dash.Devices)
			}
		})
	}
}

// TestEndToEndAgentInfo checks GET /api/agent returns the compatibility line
// and the (possibly empty) discovered latest version.
func TestEndToEndAgentInfo(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			resp := apiRequest(t, http.MethodGet, apiURL+"/api/agent", nil)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 from /api/agent, got %d", resp.StatusCode)
			}

			var info struct {
				ExpectedVersion       string `json:"expected_version"`
				LatestVersion         string `json:"latest_version"`
				LatestBootstrapVersion string `json:"latest_bootstrap_version"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
				t.Fatalf("failed to decode the agent info: %v", err)
			}
			if info.ExpectedVersion == "" {
				t.Errorf("expected_version must never be empty, got %+v", info)
			}
		})
	}
}
