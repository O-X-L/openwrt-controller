package device

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/db"
	"controller/internal/httputil"
)

type groupRequest struct {
	GroupID int `json:"group_id"`
}

// HandleSetGroup serves PUT /api/devices/{id}/group: moves the device into
// another group and answers with the device. Only the server-side record
// changes - the device gets the new group's settings with its next apply
// (its config status turns "outdated" if they differ).
func HandleSetGroup(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		var req groupRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.GroupID < 1 {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		if _, err := store.Group.GetGroupByID(req.GroupID); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Invalid group_id", http.StatusBadRequest)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", req.GroupID, "error", err)
			http.Error(w, "Failed to change the group", http.StatusInternalServerError)
			return
		}

		if err := store.Device.UpdateDeviceGroup(id, req.GroupID); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to update device group", "device_id", id, "error", err)
			http.Error(w, "Failed to change the group", http.StatusInternalServerError)
			return
		}
		slog.Info("device moved to another group", "device_id", id, "group_id", req.GroupID)

		HandleGet(store)(w, r)
	}
}
