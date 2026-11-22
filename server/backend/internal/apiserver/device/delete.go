package device

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
	"controller/internal/util"
)

// HandleDelete removes an device and permanently revokes its
// client-certificate (see db.DeviceStore.DeleteDevice) - a revoked device
// is rejected at the TLS handshake itself the next time it tries to
// connect (see internal/mqttservice's VerifyPeerCertificate hook), before
// it ever gets to speak MQTT.
func HandleDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		clientIP := util.HostOnly(r.RemoteAddr)

		err = store.Device.DeleteDevice(id)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to delete device", "device_id", id, "ip", clientIP, "error", err)
			http.Error(w, "Failed to delete device", http.StatusInternalServerError)
			return
		}
		// Worth an Info line on its own (not just failures): this is what
		// permanently revokes the device's client-certificate (see
		// db.DeviceStore.DeleteDevice), so recording who triggered it
		// (ip - the admin caller, not the device itself) matters
		// for later auditing.
		slog.Info("device deleted, certificate revoked", "device_id", id, "ip", clientIP)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Device deleted"})
	}
}
