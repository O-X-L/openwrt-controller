package settings

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

type NetworkMACRequest struct {
	// VLANUID is types.UntaggedVLANUID or the uid of one of the device's
	// VLANs (hex, like every uid).
	VLANUID string `json:"vlan_uid"`
	MAC     string `json:"mac"` // colon-separated, e.g. 2c:c8:1b:ac:3f:c2
}

type NetworkMACsPutRequest struct {
	MACs []NetworkMACRequest `json:"macs"`
}

var validMAC = regexp.MustCompile(`^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$`)

// validate checks every value that ends up spliced into the network config
// template, so nothing but well-formed MAC literals can reach it.
func (r NetworkMACsPutRequest) validate() error {
	seen := map[string]bool{}
	for _, e := range r.MACs {
		if e.VLANUID != types.UntaggedVLANUID && !validUID.MatchString(e.VLANUID) {
			return fmt.Errorf("invalid vlan_uid %q", e.VLANUID)
		}
		if seen[e.VLANUID] {
			return fmt.Errorf("duplicate vlan_uid %q", e.VLANUID)
		}
		seen[e.VLANUID] = true

		if !validMAC.MatchString(e.MAC) {
			return fmt.Errorf("mac %q is not a MAC address (e.g. 2c:c8:1b:ac:3f:c2)", e.MAC)
		}
	}
	return nil
}

// HandleDeviceNetworkMACsGet returns the device's own per-network MAC
// overrides (never inherited - they are device-specific).
func HandleDeviceNetworkMACsGet(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		if !deviceExists(store, w, id, "network MACs") {
			return
		}
		macs, err := store.NetworkMACs.ListNetworkMACs(id)
		if err != nil {
			slog.Error("failed to list network MACs", "device_id", id, "error", err)
			http.Error(w, "Failed to get network MACs", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(NetworkMACsPutRequest{MACs: toMACRequests(macs)})
	}
}

// HandleDeviceNetworkMACsPut is a full-replace; an empty list clears them.
func HandleDeviceNetworkMACsPut(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		var req NetworkMACsPutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := req.validate(); err != nil {
			http.Error(w, "Invalid request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if !deviceExists(store, w, id, "network MACs") {
			return
		}

		macs := make([]types.DeviceNetworkMAC, len(req.MACs))
		for i, e := range req.MACs {
			macs[i] = types.DeviceNetworkMAC{VLANUID: e.VLANUID, MAC: strings.ToLower(e.MAC)}
		}
		saved, err := store.NetworkMACs.ReplaceNetworkMACs(id, macs)
		if err != nil {
			slog.Error("failed to replace network MACs", "device_id", id, "error", err)
			http.Error(w, "Failed to update network MACs", http.StatusInternalServerError)
			return
		}
		slog.Info("device network MACs updated", "device_id", id)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(NetworkMACsPutRequest{MACs: toMACRequests(saved)})
	}
}

func toMACRequests(macs []types.DeviceNetworkMAC) []NetworkMACRequest {
	out := make([]NetworkMACRequest, len(macs))
	for i, e := range macs {
		out[i] = NetworkMACRequest{VLANUID: e.VLANUID, MAC: e.MAC}
	}
	return out
}
