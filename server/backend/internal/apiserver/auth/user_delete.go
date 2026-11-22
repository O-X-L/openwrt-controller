package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

// HandleUserDelete serves DELETE /api/users/{id} (admin-only) - removes a
// user (their API tokens and sessions go with them via the ON DELETE CASCADE
// constraints). The built-in admin user can never be deleted - it is the one
// guaranteed way back in.
func HandleUserDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid user id", http.StatusBadRequest)
			return
		}

		target, err := store.Auth.GetUser(id)
		switch {
		case errors.Is(err, db.ErrNotFound):
			http.Error(w, "User not found", http.StatusNotFound)
			return
		case err != nil:
			slog.Error("failed to get user", "user_id", id, "error", err)
			http.Error(w, "Failed to delete user", http.StatusInternalServerError)
			return
		}

		if target.Username == db.AdminUsername {
			http.Error(w, "Cannot delete the admin user", http.StatusForbidden)
			return
		}

		if err := store.Auth.DeleteUser(id); err != nil {
			slog.Error("failed to delete user", "user_id", id, "error", err)
			http.Error(w, "Failed to delete user", http.StatusInternalServerError)
			return
		}
		slog.Info("user deleted", "user_id", id, "username", target.Username)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "User deleted"})
	}
}
