package device

import (
	"log/slog"
	"net"

	"controller/internal/db"
	"controller/internal/types"
)

// attachStaticIPs fills StaticIPs (the configured addresses, without prefix
// length) of the given devices - one query for all of them. A failure only
// leaves the field empty: the device itself is still worth returning.
func attachStaticIPs(store *db.DataStore, devices []types.Device) {
	if store.StaticIPs == nil || len(devices) == 0 {
		return
	}
	all, err := store.StaticIPs.ListAllStaticIPs()
	if err != nil {
		slog.Error("failed to list static IPs for the device response", "error", err)
		return
	}
	byDevice := map[int][]string{}
	for _, s := range all {
		addr := s.Address
		if ip, _, err := net.ParseCIDR(s.Address); err == nil {
			addr = ip.String()
		}
		byDevice[s.DeviceID] = append(byDevice[s.DeviceID], addr)
	}
	for i := range devices {
		devices[i].StaticIPs = byDevice[devices[i].ID]
	}
}
