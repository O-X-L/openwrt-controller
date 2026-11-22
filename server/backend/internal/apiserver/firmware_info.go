package apiserver

import (
	"encoding/json"
	"net/http"

	firmwareinfo "controller/internal/firmware"
)

// handleFirmwareInfo serves GET /api/firmware: the latest stable OpenWrt
// release the backend currently knows about - the "should-be" version the
// WebUI shows when describing a device's firmware status. Empty ("") when no
// release has been fetched yet (e.g. the controller has no internet access).
func handleFirmwareInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"latest_stable": firmwareinfo.LatestStable(),
	})
}
