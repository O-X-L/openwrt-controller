//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"testing"
)

func TestEndToEndDeviceComment(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			id, _, _ := createDevice(t, apiURL, "it-comment")
			url := fmt.Sprintf("%s/api/devices/%d/comment", apiURL, id)

			resp := apiRequest(t, http.MethodPut, url, []byte(`{"comment":"Office 2\nsecond floor"}`))
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200, got %d", resp.StatusCode)
			}
			if got := getDevice(t, apiURL, id).Comment; got != "Office 2\nsecond floor" {
				t.Fatalf("comment not persisted: %q", got)
			}

			resp = apiRequest(t, http.MethodPut, url, []byte(`{"comment":""}`))
			resp.Body.Close()
			if got := getDevice(t, apiURL, id).Comment; got != "" {
				t.Fatalf("comment not cleared: %q", got)
			}

			resp = apiRequest(t, http.MethodPut, fmt.Sprintf("%s/api/devices/99999/comment", apiURL), []byte(`{"comment":"x"}`))
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("expected 404 for an unknown device, got %d", resp.StatusCode)
			}
		})
	}
}
