package group

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"controller/internal/db"
)

// HandleList returns every group as a flat list (parent_id ties them into a
// tree client-side) - no pagination, matching device.HandleList. Each group
// also carries which settings categories it overrides (see
// types.Group.Overrides), so the WebUI's group tree can mark non-inheriting
// groups.
func HandleList(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		groups, err := store.Group.ListGroups()
		if err != nil {
			slog.Error("failed to list groups", "error", err)
			http.Error(w, "Failed to list groups", http.StatusInternalServerError)
			return
		}

		for i := range groups {
			groups[i].Overrides = overrideCategories(store, groups[i].ID)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(groups)
	}
}

// overrideCategories returns the settings kinds this group has its own row
// for (i.e. it overrides something of that kind, rather than inheriting it
// wholesale). A settings store is only consulted if it is present - the
// zero-value db.DataStore a test may build does not wire every store.
func overrideCategories(store *db.DataStore, groupID int) []string {
	var categories []string
	if store.GeneralSettings != nil {
		if _, err := store.GeneralSettings.GetGeneralSettingsByGroup(groupID); err == nil {
			categories = append(categories, "general")
		}
	}
	if store.NetworkSettings != nil {
		if _, err := store.NetworkSettings.GetNetworkSettingsByGroup(groupID); err == nil {
			categories = append(categories, "network")
		}
	}
	if store.SystemSettings != nil {
		if _, err := store.SystemSettings.GetSystemSettingsByGroup(groupID); err == nil {
			categories = append(categories, "system")
		}
	}
	if store.SSHSettings != nil {
		if _, err := store.SSHSettings.GetSSHSettingsByGroup(groupID); err == nil {
			categories = append(categories, "ssh")
		}
	}
	if store.WirelessSettings != nil {
		if _, err := store.WirelessSettings.GetWirelessSettingsByGroup(groupID); err == nil {
			categories = append(categories, "wireless")
		}
	}
	return categories
}
