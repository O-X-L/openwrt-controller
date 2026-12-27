//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"testing"
)

func TestEndToEndDeviceName(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			id, _, _ := createDevice(t, apiURL, "it-name")
			url := fmt.Sprintf("%s/api/devices/%d/name", apiURL, id)

			resp := apiRequest(t, http.MethodPut, url, []byte(`{"name":"  ap-office-2  "}`))
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200, got %d", resp.StatusCode)
			}
			if got := getDevice(t, apiURL, id).Name; got != "ap-office-2" {
				t.Fatalf("name not persisted (or not trimmed): %q", got)
			}

			resp = apiRequest(t, http.MethodPut, url, []byte(`{"name":"   "}`))
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400 for a blank name, got %d", resp.StatusCode)
			}

			resp = apiRequest(t, http.MethodPut, fmt.Sprintf("%s/api/devices/99999/name", apiURL), []byte(`{"name":"x"}`))
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("expected 404 for an unknown device, got %d", resp.StatusCode)
			}
		})
	}
}
