//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"controller/internal/config"
	"controller/internal/types"
)

// apiRequest issues a raw HTTP request against the real running server -
// unlike createDevice/dispatchGenericTask (which always assert success),
// this lets callers assert on error status codes too (unknown parent,
// max-depth exceeded, protected/non-empty group deletion, ...).
func apiRequest(t *testing.T, method, url string, body []byte) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("failed to build %s %s request: %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := testHTTPClient.Do(req)
	if err != nil {
		t.Fatalf("failed to %s %s: %v", method, url, err)
	}
	return resp
}

func listGroups(t *testing.T, apiURL string) []types.Group {
	t.Helper()
	resp := apiRequest(t, http.MethodGet, apiURL+"/api/groups", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 listing groups, got %d", resp.StatusCode)
	}
	var groups []types.Group
	if err := json.NewDecoder(resp.Body).Decode(&groups); err != nil {
		t.Fatalf("failed to decode groups list: %v", err)
	}
	return groups
}

// globalAndDefaultGroupIDs discovers the seeded root ("global", ParentID
// nil) and default (IsDefault) groups' IDs via the real HTTP API - proving
// InitDB's startup seeding actually ran against the real running stack.
func globalAndDefaultGroupIDs(t *testing.T, apiURL string) (globalID, defaultID int) {
	t.Helper()
	for _, g := range listGroups(t, apiURL) {
		if g.ParentID == nil {
			globalID = g.ID
		}
		if g.IsDefault {
			defaultID = g.ID
		}
	}
	if globalID == 0 || defaultID == 0 {
		t.Fatalf("expected seeded global+default groups, got none")
	}
	return globalID, defaultID
}

func getGroup(t *testing.T, apiURL string, id int) types.Group {
	t.Helper()
	resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/groups/%d", apiURL, id), nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 getting group %d, got %d", id, resp.StatusCode)
	}
	var g types.Group
	if err := json.NewDecoder(resp.Body).Decode(&g); err != nil {
		t.Fatalf("failed to decode group: %v", err)
	}
	return g
}

func createGroupExpectStatus(t *testing.T, apiURL string, parentID int, prettyName string, wantStatus int) types.Group {
	t.Helper()
	body, _ := json.Marshal(struct {
		ParentID   int    `json:"parent_id"`
		PrettyName string `json:"pretty_name"`
	}{parentID, prettyName})
	resp := apiRequest(t, http.MethodPost, apiURL+"/api/groups", body)
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("expected %d creating group under parent %d, got %d", wantStatus, parentID, resp.StatusCode)
	}
	var g types.Group
	if wantStatus == http.StatusCreated {
		if err := json.NewDecoder(resp.Body).Decode(&g); err != nil {
			t.Fatalf("failed to decode created group: %v", err)
		}
	}
	return g
}

// createDeviceExpectStatus mirrors createDevice but lets callers pass an
// explicit (or absent) group_id and assert on non-201 responses too -
// createDevice itself always asserts 201 with no group_id support.
func createDeviceExpectStatus(t *testing.T, apiURL, name string, groupID *int, wantStatus int) types.DeviceOnboarding {
	t.Helper()
	payload := map[string]any{"name": name}
	if groupID != nil {
		payload["group_id"] = *groupID
	}
	body, _ := json.Marshal(payload)
	resp := apiRequest(t, http.MethodPost, apiURL+"/api/devices", body)
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("expected %d creating device %q, got %d", wantStatus, name, resp.StatusCode)
	}
	var onboarding types.DeviceOnboarding
	if wantStatus == http.StatusCreated {
		if err := json.NewDecoder(resp.Body).Decode(&onboarding); err != nil {
			t.Fatalf("failed to decode onboarding response: %v", err)
		}
	}
	return onboarding
}

// TestEndToEndDeviceOnboardingGroupAssignment proves the actual point of
// B5's optional group_id against the real HTTP API + real DB: an omitted
// group_id lands on the real seeded "default" group, an explicit valid one
// is honored, and an unknown one is rejected rather than silently ignored.
func TestEndToEndDeviceOnboardingGroupAssignment(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			_, defaultID := globalAndDefaultGroupIDs(t, apiURL)

			defaulted := createDeviceExpectStatus(t, apiURL, "it-router-default", nil, http.StatusCreated)
			if defaulted.Device.GroupID != defaultID {
				t.Fatalf("expected device to default onto group %d, got %d", defaultID, defaulted.Device.GroupID)
			}

			g := createGroupExpectStatus(t, apiURL, defaultID, "Building A", http.StatusCreated)
			explicit := createDeviceExpectStatus(t, apiURL, "it-router-explicit", &g.ID, http.StatusCreated)
			if explicit.Device.GroupID != g.ID {
				t.Fatalf("expected device to land in requested group %d, got %d", g.ID, explicit.Device.GroupID)
			}

			unknownGroupID := g.ID + 100000
			createDeviceExpectStatus(t, apiURL, "it-router-bad-group", &unknownGroupID, http.StatusBadRequest)
		})
	}
}

// TestEndToEndGroupDeletionProtectionAndLifecycle proves, against the real
// HTTP API + real DB, every DeleteGroup rule from the plan: global/default
// are undeletable even empty; a group with child groups or member devices
// is blocked; renaming is unaffected by any of that; and an empty,
// non-protected leaf really can be deleted.
func TestEndToEndGroupDeletionProtectionAndLifecycle(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			globalID, defaultID := globalAndDefaultGroupIDs(t, apiURL)

			if resp := apiRequest(t, http.MethodDelete, fmt.Sprintf("%s/api/groups/%d", apiURL, globalID), nil); resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400 deleting global group, got %d", resp.StatusCode)
			} else {
				resp.Body.Close()
			}
			if resp := apiRequest(t, http.MethodDelete, fmt.Sprintf("%s/api/groups/%d", apiURL, defaultID), nil); resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400 deleting default group (even while empty), got %d", resp.StatusCode)
			} else {
				resp.Body.Close()
			}

			parent := createGroupExpectStatus(t, apiURL, defaultID, "Parent", http.StatusCreated)
			child := createGroupExpectStatus(t, apiURL, parent.ID, "Child", http.StatusCreated)

			if resp := apiRequest(t, http.MethodDelete, fmt.Sprintf("%s/api/groups/%d", apiURL, parent.ID), nil); resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400 deleting group with a child group, got %d", resp.StatusCode)
			} else {
				resp.Body.Close()
			}

			createDeviceExpectStatus(t, apiURL, "it-router-in-child", &child.ID, http.StatusCreated)
			if resp := apiRequest(t, http.MethodDelete, fmt.Sprintf("%s/api/groups/%d", apiURL, child.ID), nil); resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400 deleting group with a member device, got %d", resp.StatusCode)
			} else {
				resp.Body.Close()
			}

			renameBody, _ := json.Marshal(struct {
				PrettyName string `json:"pretty_name"`
			}{"Renamed Parent"})
			resp := apiRequest(t, http.MethodPatch, fmt.Sprintf("%s/api/groups/%d", apiURL, parent.ID), renameBody)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 renaming group, got %d", resp.StatusCode)
			}
			resp.Body.Close()
			if got := getGroup(t, apiURL, parent.ID); got.PrettyName != "Renamed Parent" {
				t.Fatalf("expected renamed group, got %+v", got)
			}

			leaf := createGroupExpectStatus(t, apiURL, defaultID, "Leaf", http.StatusCreated)
			resp = apiRequest(t, http.MethodDelete, fmt.Sprintf("%s/api/groups/%d", apiURL, leaf.ID), nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 deleting an empty, non-protected leaf group, got %d", resp.StatusCode)
			}
			resp.Body.Close()

			resp = apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/groups/%d", apiURL, leaf.ID), nil)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("expected 404 for a deleted group, got %d", resp.StatusCode)
			}
		})
	}
}

// TestEndToEndGroupMaxDepthEnforcement proves config.MaxGroupDepth against
// the real HTTP API + real DB: global=1, default=2, so exactly 3 more
// levels below default succeed before a 4th is rejected.
func TestEndToEndGroupMaxDepthEnforcement(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			_, defaultID := globalAndDefaultGroupIDs(t, apiURL)

			parentID := defaultID
			for i := 0; i < config.MaxGroupDepth-2; i++ {
				g := createGroupExpectStatus(t, apiURL, parentID, fmt.Sprintf("Level %d", i), http.StatusCreated)
				parentID = g.ID
			}

			createGroupExpectStatus(t, apiURL, parentID, "Too Deep", http.StatusBadRequest)
			createGroupExpectStatus(t, apiURL, parentID+100000, "Orphan", http.StatusBadRequest)
		})
	}
}
