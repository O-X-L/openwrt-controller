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

// HandleGeneralGet returns a group's own raw settings overrides - never a 404 for
// "no overrides set" (that's an expected steady state, not a missing
// resource): a group that exists but has no GeneralSettings row gets a
// synthesized all-nil object back instead.
func HandleGeneralGet(store *db.DataStore) http.HandlerFunc {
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
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		gs, err := store.GeneralSettings.GetGeneralSettingsByGroup(id)
		if errors.Is(err, db.ErrNotFound) {
			gs = types.GeneralSettings{GroupID: id}
		} else if err != nil {
			slog.Error("failed to get general settings", "group_id", id, "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(gs)
	}
}
