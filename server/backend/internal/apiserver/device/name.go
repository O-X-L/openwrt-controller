package device

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"controller/internal/db"
	"controller/internal/httputil"
)

// MaxNameLength is the longest device name accepted, in characters - matching
// CreateRequest's name validation (validate:"required,max=255").
const MaxNameLength = 255

type nameRequest struct {
	Name string `json:"name"`
}

// HandleSetName serves PUT /api/devices/{id}/name: replaces the device's
// user-facing name and answers with the device. Only the server-side record
// changes - the name also derives the device's hostname, so its config status
// turns "outdated" until the next apply.
func HandleSetName(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		var req nameRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		// Trimmed before validation, like HandleCreate, so a whitespace-only name
		// is rejected and a padded one is stored clean.
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || utf8.RuneCountInString(req.Name) > MaxNameLength {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		if err := store.Device.UpdateDeviceName(id, req.Name); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to update device name", "device_id", id, "error", err)
			http.Error(w, "Failed to update name", http.StatusInternalServerError)
			return
		}

		HandleGet(store)(w, r)
	}
}
