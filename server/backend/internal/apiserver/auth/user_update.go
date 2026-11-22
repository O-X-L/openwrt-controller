package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
	"controller/internal/util"
)

// UserUpdateRequest allows updating a user's role and/or password - both
// optional, but at least one should be set (the handler still succeeds as a
// no-op otherwise).
type UserUpdateRequest struct {
	Role     *string `json:"role" validate:"omitempty,oneof=admin read-write read-only"`
	Password *string `json:"password" validate:"omitempty,min=8"`
}

// HandleUserUpdate serves PATCH /api/users/{id} (admin-only) - change a
// user's role and/or reset their password. The built-in admin user can never
// be demoted (that would risk locking out the last admin).
func HandleUserUpdate(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid user id", http.StatusBadRequest)
			return
		}

		var req UserUpdateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		target, err := store.Auth.GetUser(id)
		switch {
		case errors.Is(err, db.ErrNotFound):
			http.Error(w, "User not found", http.StatusNotFound)
			return
		case err != nil:
			slog.Error("failed to get user", "user_id", id, "error", err)
			http.Error(w, "Failed to update user", http.StatusInternalServerError)
			return
		}

		if req.Role != nil && *req.Role != types.RoleAdmin && target.Username == db.AdminUsername {
			http.Error(w, "Cannot change the admin user's role", http.StatusForbidden)
			return
		}

		if req.Role != nil {
			if err := store.Auth.UpdateUserRole(id, *req.Role); err != nil {
				slog.Error("failed to update user role", "user_id", id, "error", err)
				http.Error(w, "Failed to update user", http.StatusInternalServerError)
				return
			}
		}
		if req.Password != nil {
			hash, err := util.Argon2HashSecret(*req.Password)
			if err != nil {
				slog.Error("failed to hash password", "error", err)
				http.Error(w, "Failed to update user", http.StatusInternalServerError)
				return
			}
			if err := store.Auth.SetUserPassword(id, hash); err != nil {
				slog.Error("failed to set user password", "user_id", id, "error", err)
				http.Error(w, "Failed to update user", http.StatusInternalServerError)
				return
			}
		}
		slog.Info("user updated", "user_id", id)

		updated, err := store.Auth.GetUser(id)
		if err != nil {
			slog.Error("failed to reload user", "user_id", id, "error", err)
			http.Error(w, "Failed to update user", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(updated)
	}
}
