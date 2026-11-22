package auth

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"controller/internal/db"
)

// HandleUserList serves GET /api/users - every user (admin-only; see
// route.go's AdminOnly wrapper). PasswordHash is never serialized (see
// types.User's doc comment).
func HandleUserList(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		users, err := store.Auth.ListUsers()
		if err != nil {
			slog.Error("failed to list users", "error", err)
			http.Error(w, "Failed to list users", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(users)
	}
}
