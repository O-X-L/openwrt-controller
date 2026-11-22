package settings

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

// HandleGeneralDelete clears every override for a group - idempotent (see
// db.GeneralSettingsStore.DeleteGeneralSettings), so this always succeeds
// once the group itself is confirmed to exist.
func HandleGeneralDelete(store *db.DataStore) http.HandlerFunc {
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
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}

		if err := store.GeneralSettings.DeleteGeneralSettings(id); err != nil {
			slog.Error("failed to delete general settings", "group_id", id, "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group settings cleared", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Settings cleared"})
	}
}
