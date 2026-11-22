//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"controller/internal/cleanup"
	"controller/internal/monitor"
	"controller/internal/types"
)

func intPtr(v int) *int { return &v }

// putGeneralSettings PUTs a full-replace override set for one group via
// the real HTTP API - nil fields mean "inherit" (see settings.PutRequest).
func putGeneralSettings(t *testing.T, apiURL string, groupID int, monitorIntervalSeconds, statsRetentionHours *int) types.GeneralSettings {
	t.Helper()
	body, _ := json.Marshal(struct {
		MonitorIntervalSeconds *int `json:"monitor_interval_seconds,omitempty"`
		StatsRetentionHours    *int `json:"stats_retention_hours,omitempty"`
	}{monitorIntervalSeconds, statsRetentionHours})
	resp := apiRequest(t, http.MethodPut, fmt.Sprintf("%s/api/groups/%d/settings/general", apiURL, groupID), body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 PUTting settings for group %d, got %d", groupID, resp.StatusCode)
	}
	var gs types.GeneralSettings
	if err := json.NewDecoder(resp.Body).Decode(&gs); err != nil {
		t.Fatalf("failed to decode settings response: %v", err)
	}
	return gs
}

func getResolvedSettings(t *testing.T, apiURL, kind, target string, id int) (types.EffectiveGeneralSettings, int) {
	t.Helper()
	resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/settings/%s/%s/%d", apiURL, kind, target, id), nil)
	defer resp.Body.Close()
	var effective types.EffectiveGeneralSettings
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&effective); err != nil {
			t.Fatalf("failed to decode resolved settings response: %v", err)
		}
	}
	return effective, resp.StatusCode
}

// TestEndToEndGeneralSettingsInheritanceAndOverride proves the actual
// point of the feature against the real HTTP API + real DB: a descendant
// group with no override of its own inherits an ancestor's, an override on
// the descendant itself wins, and clearing that override reverts to
// inheriting again.
func TestEndToEndGeneralSettingsInheritanceAndOverride(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
			parent := createGroupExpectStatus(t, apiURL, defaultGroupID, "Parent", http.StatusCreated)
			child := createGroupExpectStatus(t, apiURL, parent.ID, "Child", http.StatusCreated)

			putGeneralSettings(t, apiURL, parent.ID, intPtr(45), nil)

			effective, status := getResolvedSettings(t, apiURL, "general", "group", child.ID)
			if status != http.StatusOK {
				t.Fatalf("expected 200, got %d", status)
			}
			if effective.MonitorIntervalSeconds != 45 {
				t.Fatalf("expected the child to inherit the parent's override (45), got %d", effective.MonitorIntervalSeconds)
			}

			putGeneralSettings(t, apiURL, child.ID, intPtr(10), nil)
			effective, _ = getResolvedSettings(t, apiURL, "general", "group", child.ID)
			if effective.MonitorIntervalSeconds != 10 {
				t.Fatalf("expected the child's own override (10) to win, got %d", effective.MonitorIntervalSeconds)
			}

			if resp := apiRequest(t, http.MethodDelete, fmt.Sprintf("%s/api/groups/%d/settings/general", apiURL, child.ID), nil); resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 clearing the child's override, got %d", resp.StatusCode)
			} else {
				resp.Body.Close()
			}
			effective, _ = getResolvedSettings(t, apiURL, "general", "group", child.ID)
			if effective.MonitorIntervalSeconds != 45 {
				t.Fatalf("expected reverting to the parent's override (45) after clearing, got %d", effective.MonitorIntervalSeconds)
			}
		})
	}
}

// TestEndToEndGeneralSettingsResolvedForDevice proves the merged-settings
// endpoint's "device" target resolves via the device's own group.
func TestEndToEndGeneralSettingsResolvedForDevice(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, _, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
			group := createGroupExpectStatus(t, apiURL, defaultGroupID, "Building A", http.StatusCreated)
			putGeneralSettings(t, apiURL, group.ID, intPtr(20), nil)

			onboarding := createDeviceExpectStatus(t, apiURL, "it-router-settings", &group.ID, http.StatusCreated)

			effective, status := getResolvedSettings(t, apiURL, "general", "device", onboarding.Device.ID)
			if status != http.StatusOK {
				t.Fatalf("expected 200, got %d", status)
			}
			if effective.MonitorIntervalSeconds != 20 {
				t.Fatalf("expected the device to resolve its group's override (20), got %d", effective.MonitorIntervalSeconds)
			}
		})
	}
}

func TestEndToEndGeneralSettingsResolvedUnknownKindAndTarget(t *testing.T) {
	apiURL, _, _, _, _, _, cleanupStack := setupStack(t, "sqlite")
	defer cleanupStack()

	_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)

	if _, status := getResolvedSettings(t, apiURL, "bogus", "group", defaultGroupID); status != http.StatusBadRequest {
		t.Fatalf("expected 400 for an unknown kind, got %d", status)
	}
	if _, status := getResolvedSettings(t, apiURL, "general", "site", defaultGroupID); status != http.StatusBadRequest {
		t.Fatalf("expected 400 for an unknown target, got %d", status)
	}
	if _, status := getResolvedSettings(t, apiURL, "general", "group", 999999); status != http.StatusNotFound {
		t.Fatalf("expected 404 for an unknown group, got %d", status)
	}
}

// TestEndToEndGroupScopedStatsRetention proves internal/cleanup's
// stats-retention job purges each group independently, using that group's
// own resolved retention - not one shared cutoff for the whole fleet.
func TestEndToEndGroupScopedStatsRetention(t *testing.T) {
	apiURL, _, _, _, store, _, cleanupStack := setupStack(t, "sqlite")
	defer cleanupStack()

	_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
	shortRetentionGroup := createGroupExpectStatus(t, apiURL, defaultGroupID, "Short Retention", http.StatusCreated)
	longRetentionGroup := createGroupExpectStatus(t, apiURL, defaultGroupID, "Long Retention", http.StatusCreated)
	putGeneralSettings(t, apiURL, shortRetentionGroup.ID, nil, intPtr(1))
	putGeneralSettings(t, apiURL, longRetentionGroup.ID, nil, intPtr(720))

	shortDevice := createDeviceExpectStatus(t, apiURL, "it-router-short", &shortRetentionGroup.ID, http.StatusCreated)
	longDevice := createDeviceExpectStatus(t, apiURL, "it-router-long", &longRetentionGroup.ID, http.StatusCreated)

	old := time.Now().Add(-48 * time.Hour)
	if err := store.Stat.AddStat(shortDevice.Device.ID, monitor.TypeCPULoad, `{"load1":0.1}`, old); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.Stat.AddStat(longDevice.Device.ID, monitor.TypeCPULoad, `{"load1":0.2}`, old); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := cleanup.NewStatsRetentionJob(store).Run(); err != nil {
		t.Fatalf("unexpected error running the retention job: %v", err)
	}

	if stats, err := store.Stat.GetLastStats(shortDevice.Device.ID, monitor.TypeCPULoad, 10); err != nil || len(stats) != 0 {
		t.Errorf("expected the short-retention group's old stat to be purged, got stats=%+v err=%v", stats, err)
	}
	if stats, err := store.Stat.GetLastStats(longDevice.Device.ID, monitor.TypeCPULoad, 10); err != nil || len(stats) != 1 {
		t.Errorf("expected the long-retention group's stat to survive, got stats=%+v err=%v", stats, err)
	}
}
