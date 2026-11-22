package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

type StaticIPRequest struct {
	// VLANUID is types.UntaggedVLANUID or the uid of one of the device's
	// VLANs (hex, like every uid).
	VLANUID string   `json:"vlan_uid"`
	Address string   `json:"address"` // IPv4 CIDR
	Gateway string   `json:"gateway"`
	DNS     []string `json:"dns"`
}

type StaticIPsPutRequest struct {
	StaticIPs []StaticIPRequest `json:"static_ips"`
}

// validate checks every value that ends up spliced into the network config
// template, so nothing but well-formed IPv4 literals can reach it.
func (r StaticIPsPutRequest) validate() error {
	seen := map[string]bool{}
	for _, e := range r.StaticIPs {
		if e.VLANUID != types.UntaggedVLANUID && !validUID.MatchString(e.VLANUID) {
			return fmt.Errorf("invalid vlan_uid %q", e.VLANUID)
		}
		if seen[e.VLANUID] {
			return fmt.Errorf("duplicate vlan_uid %q", e.VLANUID)
		}
		seen[e.VLANUID] = true

		ip, _, err := net.ParseCIDR(e.Address)
		if err != nil || ip.To4() == nil {
			return fmt.Errorf("address %q is not an IPv4 CIDR (e.g. 192.168.1.5/24)", e.Address)
		}
		if e.Gateway != "" {
			if gw := net.ParseIP(e.Gateway); gw == nil || gw.To4() == nil {
				return fmt.Errorf("gateway %q is not an IPv4 address", e.Gateway)
			}
		}
		for _, d := range e.DNS {
			if dns := net.ParseIP(d); dns == nil || dns.To4() == nil {
				return fmt.Errorf("dns %q is not an IPv4 address", d)
			}
		}
	}
	return nil
}

var validUID = regexp.MustCompile(`^[0-9a-fA-F]+$`)

func deviceExists(store *db.DataStore, w http.ResponseWriter, id int, what string) bool {
	if _, err := store.Device.GetDeviceByID(id); errors.Is(err, db.ErrNotFound) {
		http.Error(w, "Device not found", http.StatusNotFound)
		return false
	} else if err != nil {
		slog.Error("failed to get device", "device_id", id, "error", err)
		http.Error(w, "Failed to get "+what, http.StatusInternalServerError)
		return false
	}
	return true
}

// HandleDeviceStaticIPsGet returns the device's own static IPs (never
// inherited - they are device-specific).
func HandleDeviceStaticIPsGet(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		if !deviceExists(store, w, id, "static IPs") {
			return
		}
		ips, err := store.StaticIPs.ListStaticIPs(id)
		if err != nil {
			slog.Error("failed to list static IPs", "device_id", id, "error", err)
			http.Error(w, "Failed to get static IPs", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(StaticIPsPutRequest{StaticIPs: toRequests(ips)})
	}
}

// HandleDeviceStaticIPsPut is a full-replace; an empty list clears them.
func HandleDeviceStaticIPsPut(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		var req StaticIPsPutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := req.validate(); err != nil {
			http.Error(w, "Invalid request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if !deviceExists(store, w, id, "static IPs") {
			return
		}

		ips := make([]types.DeviceStaticIP, len(req.StaticIPs))
		for i, e := range req.StaticIPs {
			ips[i] = types.DeviceStaticIP{VLANUID: e.VLANUID, Address: e.Address, Gateway: e.Gateway, DNS: e.DNS}
		}
		saved, err := store.StaticIPs.ReplaceStaticIPs(id, ips)
		if err != nil {
			slog.Error("failed to replace static IPs", "device_id", id, "error", err)
			http.Error(w, "Failed to update static IPs", http.StatusInternalServerError)
			return
		}
		slog.Info("device static IPs updated", "device_id", id)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(StaticIPsPutRequest{StaticIPs: toRequests(saved)})
	}
}

func toRequests(ips []types.DeviceStaticIP) []StaticIPRequest {
	out := make([]StaticIPRequest, len(ips))
	for i, e := range ips {
		out[i] = StaticIPRequest{VLANUID: e.VLANUID, Address: e.Address, Gateway: e.Gateway, DNS: e.DNS}
	}
	return out
}
