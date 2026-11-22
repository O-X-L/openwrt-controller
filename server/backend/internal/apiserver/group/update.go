package group

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

type UpdateRequest struct {
	PrettyName string `json:"pretty_name" validate:"required,max=255"`
}

// HandleUpdate renames a group. There is deliberately no way to change
// parent_id here - reparenting is out of scope for now (would need cycle
// detection and re-validating the whole moved subtree's depth).
func HandleUpdate(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		var req UpdateRequest
		if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err = v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		err = store.Group.RenameGroup(id, req.PrettyName)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to rename group", "group_id", id, "error", err)
			http.Error(w, "Failed to update group", http.StatusInternalServerError)
			return
		}
		slog.Info("group renamed", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Group updated"})
	}
}
