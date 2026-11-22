package device

import (
	"log/slog"

	"controller/internal/db"
	"controller/internal/types"
)

// attachWifiClientCounts fills WifiClientCount (the number of clients in the
// device's most recent wifi-clients sample) of the given devices - one batch
// query for all of them, read from the raw wifi_clients table. A device with
// no recent sample (or a read failure) leaves the field nil (unknown), never
// 0: "no data yet" and "no clients" are different (a zero-client sample is a
// presence row and reads as 0).
func attachWifiClientCounts(store *db.DataStore, devices []types.Device) {
	if store.WifiClient == nil || len(devices) == 0 {
		return
	}
	ids := make([]int, len(devices))
	for i, d := range devices {
		ids[i] = d.ID
	}
	counts, err := store.WifiClient.GetWifiClientCountsForDevices(ids)
	if err != nil {
		slog.Error("failed to list wifi-client counts for the device response", "error", err)
		return
	}
	for i := range devices {
		if c, ok := counts[devices[i].ID]; ok {
			devices[i].WifiClientCount = &c
		}
	}
}
