package group

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
)

type CreateRequest struct {
	ParentID   int    `json:"parent_id" validate:"required,min=1"`
	PrettyName string `json:"pretty_name" validate:"required,max=255"`
}

// HandleCreate creates a new group under an existing parent. There is no
// path here to create a root group - "global" and "default" are seeded
// once at startup (see db.seedDefaultGroups) and are the only groups
// without this constraint.
func HandleCreate(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		g, err := store.Group.AddGroup(req.ParentID, req.PrettyName)
		switch {
		case errors.Is(err, db.ErrNotFound):
			http.Error(w, "Parent group not found", http.StatusBadRequest)
			return
		case errors.Is(err, db.ErrMaxDepthExceeded):
			http.Error(w, "Max group nesting depth exceeded", http.StatusBadRequest)
			return
		case err != nil:
			slog.Error("failed to add group", "parent_id", req.ParentID, "error", err)
			http.Error(w, "Failed to create group", http.StatusInternalServerError)
			return
		}
		slog.Info("group created", "group_id", g.ID, "parent_id", req.ParentID)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(g)
	}
}
