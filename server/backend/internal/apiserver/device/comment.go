package device

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"controller/internal/db"
	"controller/internal/httputil"
)

// MaxCommentLength is the longest device comment accepted, in characters.
const MaxCommentLength = 4000

type commentRequest struct {
	Comment string `json:"comment"`
}

// HandleSetComment serves PUT /api/devices/{id}/comment: replaces the
// device's free-text comment (empty clears it) and answers with the device.
func HandleSetComment(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		var req commentRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if utf8.RuneCountInString(req.Comment) > MaxCommentLength {
			http.Error(w, "Comment is too long", http.StatusBadRequest)
			return
		}

		if err := store.Device.UpdateDeviceComment(id, req.Comment); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to update device comment", "device_id", id, "error", err)
			http.Error(w, "Failed to update comment", http.StatusInternalServerError)
			return
		}

		HandleGet(store)(w, r)
	}
}
