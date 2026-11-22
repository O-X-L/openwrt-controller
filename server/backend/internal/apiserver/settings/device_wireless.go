package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/go-playground/validator/v10"

	"controller/internal/configtemplate"
	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

type WifiRequest struct {
	// UID gets spliced directly into a UCI section name in the wireless
	// config template (e.g. "wifi_{{.UID}}_2g") - see VLANRequest.UID's
	// doc comment for why this is restricted to hex rather than an
	// arbitrary string.
	UID string `json:"uid" validate:"required,hexadecimal"`

	Wifi2G *bool `json:"wifi_2g"`
	Wifi5G *bool `json:"wifi_5g"`
	Wifi6G *bool `json:"wifi_6g"`

	NetworkUntagged *bool `json:"network_untagged"`
	// NetworkVLANUID: see types.DeviceWirelessWIFISettings' doc comment -
	// required unless NetworkUntagged is true, and validated (in
	// HandleDeviceWirelessPut, not here - it needs the group's resolved VLAN
	// list) against Vision.md's "network-vlan required if referenced/used
	// in wireless-config" constraint. Hex like every uid (it ends up in a
	// UCI section name).
	NetworkVLANUID *string `json:"network_vlan_uid" validate:"omitempty,hexadecimal"`
	Isolate        *bool   `json:"isolate"`
	Usteer         *bool   `json:"usteer"`

	SSID       string  `json:"ssid" validate:"required"`
	Hidden     *bool   `json:"hidden"`
	Encryption *string `json:"encryption" validate:"omitempty,oneof=none psk psk2 psk-mixed sae sae-mixed"`
	Key        string  `json:"key"`

	MACFilterType *string  `json:"mac_filter_type" validate:"omitempty,oneof=disable allow deny"`
	MACFilterList []string `json:"mac_filter_list" validate:"omitempty,dive,mac"`
}

type WirelessPutRequest struct {
	CountryCode *string `json:"country_code" validate:"omitempty,len=2,uppercase"`
	LogLevel    *int    `json:"log_level" validate:"omitempty,min=0,max=4"`

	Wifi2GDisabled *bool   `json:"wifi_2g_disabled"`
	Wifi2GHTMode   *string `json:"wifi_2g_ht_mode" validate:"omitempty,oneof=NOHT HT20 HT40 HT40+ HT40- VHT20 VHT40 VHT80 VHT160 HE20 HE40 HE80 HE160 EHT20 EHT40 EHT80 EHT160"`
	Wifi2GChannels []int   `json:"wifi_2g_channels" validate:"omitempty,dive,min=1,max=14"`

	Wifi5GDisabled *bool   `json:"wifi_5g_disabled"`
	Wifi5GHTMode   *string `json:"wifi_5g_ht_mode" validate:"omitempty,oneof=NOHT HT20 HT40 HT40+ HT40- VHT20 VHT40 VHT80 VHT160 HE20 HE40 HE80 HE160 EHT20 EHT40 EHT80 EHT160"`
	Wifi5GChannels []int   `json:"wifi_5g_channels" validate:"omitempty,dive,min=32,max=177"`

	Wifi6GDisabled *bool   `json:"wifi_6g_disabled"`
	Wifi6GHTMode   *string `json:"wifi_6g_ht_mode" validate:"omitempty,oneof=NOHT HT20 HT40 HT40+ HT40- VHT20 VHT40 VHT80 VHT160 HE20 HE40 HE80 HE160 EHT20 EHT40 EHT80 EHT160"`
	Wifi6GChannels []int   `json:"wifi_6g_channels" validate:"omitempty,dive,min=1,max=233"`

	// Usteer (see types/device_usteer_settings.go): nil = inherit.
	UsteerEnabled                *bool `json:"usteer_enabled"`
	UsteerLoadBalancingThreshold *int  `json:"usteer_load_balancing_threshold" validate:"omitempty,min=0,max=100"`
	UsteerBandSteeringThreshold  *int  `json:"usteer_band_steering_threshold" validate:"omitempty,min=0,max=100"`
	UsteerRoamScanSNR            *int  `json:"usteer_roam_scan_snr" validate:"omitempty,min=-120,max=100"`
	UsteerRoamTriggerSNR         *int  `json:"usteer_roam_trigger_snr" validate:"omitempty,min=-120,max=100"`
	UsteerSignalDiffThreshold    *int  `json:"usteer_signal_diff_threshold" validate:"omitempty,min=0,max=100"`

	// WIFIs nil (the JSON key omitted) means "inherit"; a present-but-empty
	// "wifis": [] means "none here, don't inherit any either." See
	// db.DeviceWirelessSettingsStore.UpsertWirelessSettings.
	WIFIs []WifiRequest `json:"wifis" validate:"omitempty,dive"`
}

// HandleDeviceWirelessGet returns a group's own raw wireless-settings overrides -
// see settings.HandleGeneralGet's doc comment for why a group with none yet gets
// a synthesized all-nil object instead of a 404.
func HandleDeviceWirelessGet(store *db.DataStore) http.HandlerFunc {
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

		ws, err := store.WirelessSettings.GetWirelessSettingsByGroup(id)
		if errors.Is(err, db.ErrNotFound) {
			ws = types.DeviceWirelessSettings{GroupID: id}
		} else if err != nil {
			slog.Error("failed to get wireless settings", "group_id", id, "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ws)
	}
}

// errGlobalNeedsCountry: the global group is the root every other group
// inherits from, so a country code set there is what makes it resolvable
// everywhere - it can be changed, not left out or cleared.
const errGlobalNeedsCountry = "The global group needs a country code"

// hasControlChars reports a line break or other control character - never
// valid in a value that ends up in a config file.
func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// validateWifis checks what the struct tags cannot: unique uids, an SSID of 1
// to 32 bytes, and a passphrase of 8 to 63 characters for every encryption
// that uses one (the one chosen, or the default when none is).
func validateWifis(wifis []WifiRequest) error {
	seen := make(map[string]bool, len(wifis))
	for _, wifi := range wifis {
		if seen[wifi.UID] {
			return fmt.Errorf("wifi uid %q is used twice", wifi.UID)
		}
		seen[wifi.UID] = true

		if n := len(wifi.SSID); n < 1 || n > 32 {
			return fmt.Errorf("wifi %q: the SSID must be 1 to 32 bytes long", wifi.UID)
		}
		if hasControlChars(wifi.SSID) || hasControlChars(wifi.Key) {
			return fmt.Errorf("wifi %q: the SSID and key must not contain control characters", wifi.UID)
		}

		encryption := configtemplate.DefaultEncryption
		if wifi.Encryption != nil {
			encryption = *wifi.Encryption
		}
		if encryption == "none" {
			continue
		}
		if n := utf8.RuneCountInString(wifi.Key); n < 8 || n > 63 {
			return fmt.Errorf("wifi %q: the key must be 8 to 63 characters long (encryption %s)", wifi.UID, encryption)
		}
	}
	return nil
}

// validateWifiVLANReferences enforces Vision.md's "network-vlan required
// if referenced/used in wireless-config": every WIFI entry that isn't
// untagged must reference a VLAN (by uid) that actually exists somewhere in this
// group's own resolved (inheritance-aware) network settings. Returns a
// human-readable error naming the first offending entry, or nil.
func validateWifiVLANReferences(store *db.DataStore, groupID int, wifis []WifiRequest) error {
	// First pass needs no network-settings lookup at all: a tagged entry
	// (NetworkUntagged not true) missing a NetworkVLANUID is invalid
	// regardless of what VLANs exist.
	needsExistenceCheck := false
	for _, wifi := range wifis {
		untagged := wifi.NetworkUntagged != nil && *wifi.NetworkUntagged
		if untagged {
			continue
		}
		if wifi.NetworkVLANUID == nil {
			return fmt.Errorf("wifi %q: network_vlan_uid is required unless network_untagged is true", wifi.UID)
		}
		needsExistenceCheck = true
	}
	if !needsExistenceCheck {
		return nil
	}

	netSettings, err := store.NetworkSettings.ResolveEffectiveNetworkSettings(groupID)
	if err != nil {
		return err
	}
	validUIDs := make(map[string]bool, len(netSettings.VLANs))
	for _, vlan := range netSettings.VLANs {
		validUIDs[vlan.UID] = true
	}

	for _, wifi := range wifis {
		untagged := wifi.NetworkUntagged != nil && *wifi.NetworkUntagged
		if untagged || wifi.NetworkVLANUID == nil {
			continue
		}
		if !validUIDs[*wifi.NetworkVLANUID] {
			return fmt.Errorf("wifi %q: network_vlan_uid %q does not exist in this group's network settings", wifi.UID, *wifi.NetworkVLANUID)
		}
	}
	return nil
}

// HandleDeviceWirelessPut is a full-replace, not a partial patch - see
// settings.HandleGeneralPut's doc comment for the convention this follows.
func HandleDeviceWirelessPut(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		var req WirelessPutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		group, err := store.Group.GetGroupByID(id)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}
		if group.ParentID == nil && (req.CountryCode == nil || *req.CountryCode == "") {
			http.Error(w, errGlobalNeedsCountry, http.StatusBadRequest)
			return
		}

		if req.WIFIs != nil {
			if err := validateWifis(req.WIFIs); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if err := validateWifiVLANReferences(store, id, req.WIFIs); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}

		// A nil req.WIFIs must stay nil through this conversion (make()
		// with a zero length would otherwise silently turn it into a
		// non-nil empty slice, losing the "inherit" signal) - same care as
		// HandleDeviceNetworkPut's VLANs conversion.
		var wifis []types.DeviceWirelessWIFISettings
		if req.WIFIs != nil {
			wifis = make([]types.DeviceWirelessWIFISettings, len(req.WIFIs))
			for i, wf := range req.WIFIs {
				wifis[i] = types.DeviceWirelessWIFISettings{
					UID:             wf.UID,
					Wifi2G:          wf.Wifi2G,
					Wifi5G:          wf.Wifi5G,
					Wifi6G:          wf.Wifi6G,
					NetworkUntagged: wf.NetworkUntagged,
					NetworkVLANUID:  wf.NetworkVLANUID,
					Isolate:         wf.Isolate,
					Usteer:          wf.Usteer,
					SSID:            wf.SSID,
					Hidden:          wf.Hidden,
					Encryption:      wf.Encryption,
					Key:             wf.Key,
					MACFilterType:   wf.MACFilterType,
					MACFilterList:   wf.MACFilterList,
				}
			}
		}

		fields := types.DeviceWirelessSettings{
			CountryCode:    req.CountryCode,
			LogLevel:       req.LogLevel,
			Wifi2GDisabled: req.Wifi2GDisabled,
			Wifi2GHTMode:   req.Wifi2GHTMode,
			Wifi2GChannels: req.Wifi2GChannels,
			Wifi5GDisabled: req.Wifi5GDisabled,
			Wifi5GHTMode:   req.Wifi5GHTMode,
			Wifi5GChannels: req.Wifi5GChannels,
			Wifi6GDisabled: req.Wifi6GDisabled,
			Wifi6GHTMode:   req.Wifi6GHTMode,
			Wifi6GChannels: req.Wifi6GChannels,
			WIFIs:          wifis,
			UsteerSettings: types.UsteerSettings{
				UsteerEnabled:                req.UsteerEnabled,
				UsteerLoadBalancingThreshold: req.UsteerLoadBalancingThreshold,
				UsteerBandSteeringThreshold:  req.UsteerBandSteeringThreshold,
				UsteerRoamScanSNR:            req.UsteerRoamScanSNR,
				UsteerRoamTriggerSNR:         req.UsteerRoamTriggerSNR,
				UsteerSignalDiffThreshold:    req.UsteerSignalDiffThreshold,
			},
		}

		ws, err := store.WirelessSettings.UpsertWirelessSettings(id, fields)
		if err != nil {
			slog.Error("failed to upsert wireless settings", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group wireless settings updated", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ws)
	}
}

// HandleDeviceWirelessDelete clears every wireless-settings override for a group
// - idempotent, see settings.HandleGeneralDelete's doc comment for why.
func HandleDeviceWirelessDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		group, err := store.Group.GetGroupByID(id)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}
		if group.ParentID == nil {
			http.Error(w, errGlobalNeedsCountry, http.StatusBadRequest)
			return
		}

		if err := store.WirelessSettings.DeleteWirelessSettings(id); err != nil {
			slog.Error("failed to delete wireless settings", "group_id", id, "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group wireless settings cleared", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Settings cleared"})
	}
}
