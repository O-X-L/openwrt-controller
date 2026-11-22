package group

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

// HandleDelete removes a group. Blocked (never cascades) if the group is
// "global"/"default" (permanently protected, see db.DefaultGroupStore.
// DeleteGroup), still has child groups, or still has member devices.
func HandleDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		err = store.Group.DeleteGroup(id)
		switch {
		case errors.Is(err, db.ErrNotFound):
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		case errors.Is(err, db.ErrGroupProtected):
			http.Error(w, "Group is protected and cannot be deleted", http.StatusBadRequest)
			return
		case errors.Is(err, db.ErrGroupHasChildren):
			http.Error(w, "Group still has child groups", http.StatusBadRequest)
			return
		case errors.Is(err, db.ErrGroupHasDevices):
			http.Error(w, "Group still has member devices", http.StatusBadRequest)
			return
		case err != nil:
			slog.Error("failed to delete group", "group_id", id, "error", err)
			http.Error(w, "Failed to delete group", http.StatusInternalServerError)
			return
		}
		slog.Info("group deleted", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Group deleted"})
	}
}
