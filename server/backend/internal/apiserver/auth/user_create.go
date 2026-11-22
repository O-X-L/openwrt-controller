package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/util"
)

type UserCreateRequest struct {
	Username string `json:"username" validate:"required,max=255"`
	Password string `json:"password" validate:"required,min=8"`
	Role     string `json:"role" validate:"required,oneof=admin read-write read-only"`
}

// HandleUserCreate serves POST /api/users (admin-only) - creates a user with
// the given role. The plaintext password is hashed here (util.Argon2HashSecret)
// and only the hash is ever persisted; this is the one place a plaintext
// password legitimately enters the system (OWC_INITIAL_ADMIN_PWD_HASH comes
// in pre-hashed instead).
func HandleUserCreate(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req UserCreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		if _, err := store.Auth.GetUserByUsername(req.Username); err == nil {
			http.Error(w, "Username already exists", http.StatusConflict)
			return
		} else if !errors.Is(err, db.ErrNotFound) {
			slog.Error("failed to check username", "username", req.Username, "error", err)
			http.Error(w, "Failed to create user", http.StatusInternalServerError)
			return
		}

		hash, err := util.Argon2HashSecret(req.Password)
		if err != nil {
			slog.Error("failed to hash password", "error", err)
			http.Error(w, "Failed to create user", http.StatusInternalServerError)
			return
		}

		user, err := store.Auth.CreateUser(req.Username, hash, req.Role)
		if err != nil {
			slog.Error("failed to create user", "username", req.Username, "error", err)
			http.Error(w, "Failed to create user", http.StatusInternalServerError)
			return
		}
		slog.Info("user created", "user_id", user.ID, "username", user.Username, "role", user.Role)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(user)
	}
}
