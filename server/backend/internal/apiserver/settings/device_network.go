package settings

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

type VLANRequest struct {
	// UID gets spliced directly into a UCI section name in the network
	// config template (e.g. "vlan_device_{{.UID}}") - UCI section names
	// may only contain digits, letters, and underscores, so this is
	// restricted to hex (matching its documented "unique-ID hex" purpose)
	// rather than an arbitrary string. Caught by
	// scripts/dev/test_integration_device_config_templates.sh's real-`uci`
	// validation: a hyphen here previously produced a config `uci` itself
	// rejects with "invalid character in name field."
	UID string `json:"uid" validate:"required,hexadecimal"`
	// VID: 1 is reserved - the network config template hardcodes
	// switch-VLAN-ID 1 for the native/untagged VLAN on swconfig-style
	// hardware (internal/config/openwrt_models.OpenWRTModel's ModeSwitch
	// field), so a user-created VLAN claiming VID 1 would collide with
	// it. 2-4096 is the resulting real range.
	VID int `json:"vid" validate:"required,min=2,max=4096"`
	// IPDHCP: devices get a DHCP address on this VLAN by default - false
	// leaves it a dumb bridge. A device's own static IP overrides either.
	IPDHCP bool `json:"ip_dhcp"`
	// Name/Description are optional controller-side labels (see
	// types.DeviceVLANSettings) - never rendered into UCI.
	Name        string `json:"name"`
	Description string `json:"description"`
}

type NetworkPutRequest struct {
	// VLANs nil (the JSON key omitted) means "inherit from the nearest
	// ancestor group that sets this" - a present-but-empty "vlans": []
	// means "no VLANs here, don't inherit any either." See
	// db.DeviceNetworkSettingsStore.UpsertNetworkSettings.
	VLANs []VLANRequest `json:"vlans" validate:"omitempty,dive"`
	// UntaggedDHCP nil = inherit; see types.DeviceNetworkSettings.
	UntaggedDHCP *bool `json:"untagged_dhcp"`
}

// HandleDeviceNetworkGet returns a group's own raw network-settings overrides -
// see settings.HandleGeneralGet's doc comment for why a group with none yet gets
// a synthesized all-nil object instead of a 404.
func HandleDeviceNetworkGet(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		if _, err := store.Group.GetGroupByID(id); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		ns, err := store.NetworkSettings.GetNetworkSettingsByGroup(id)
		if errors.Is(err, db.ErrNotFound) {
			ns = types.DeviceNetworkSettings{GroupID: id}
		} else if err != nil {
			slog.Error("failed to get network settings", "group_id", id, "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ns)
	}
}

// HandleDeviceNetworkPut is a full-replace, not a partial patch - see
// settings.HandleGeneralPut's doc comment for the convention this follows.
func HandleDeviceNetworkPut(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		var req NetworkPutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		if _, err := store.Group.GetGroupByID(id); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}

		// A nil req.VLANs must stay nil through this conversion (make()
		// with a zero length would otherwise silently turn it into a
		// non-nil empty slice, losing the "inherit" signal).
		var vlans []types.DeviceVLANSettings
		if req.VLANs != nil {
			vlans = make([]types.DeviceVLANSettings, len(req.VLANs))
			for i, vl := range req.VLANs {
				vlans[i] = types.DeviceVLANSettings{UID: vl.UID, VID: vl.VID, IPDHCP: vl.IPDHCP, Name: vl.Name, Description: vl.Description}
			}
		}

		ns, err := store.NetworkSettings.UpsertNetworkSettings(id, vlans, req.UntaggedDHCP)
		if err != nil {
			slog.Error("failed to upsert network settings", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group network settings updated", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ns)
	}
}

// HandleDeviceNetworkDelete clears every network-settings override for a group -
// idempotent, see settings.HandleGeneralDelete's doc comment for why.
func HandleDeviceNetworkDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		if _, err := store.Group.GetGroupByID(id); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}

		if err := store.NetworkSettings.DeleteNetworkSettings(id); err != nil {
			slog.Error("failed to delete network settings", "group_id", id, "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group network settings cleared", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Settings cleared"})
	}
}
