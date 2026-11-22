package settings

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/httputil"
)

type PutRequest struct {
	MonitorIntervalSeconds *int `json:"monitor_interval_seconds" validate:"omitempty,min=1"`
	StatsRetentionHours    *int `json:"stats_retention_hours" validate:"omitempty,min=1"`
}

// HandleGeneralPut is a full-replace, not a partial patch: an omitted/null field
// means "inherit," not "leave whatever was there before" - matching
// db.GeneralSettingsStore.UpsertGeneralSettings.
func HandleGeneralPut(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		var req PutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		if _, err := store.Group.GetGroupByID(id); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}

		gs, err := store.GeneralSettings.UpsertGeneralSettings(id, req.MonitorIntervalSeconds, req.StatsRetentionHours)
		if err != nil {
			slog.Error("failed to upsert general settings", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group settings updated", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(gs)
	}
}
