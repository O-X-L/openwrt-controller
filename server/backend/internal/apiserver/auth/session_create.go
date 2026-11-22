package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/types"
)

type SessionCreateRequest struct {
	Username string `json:"username" validate:"required,max=255"`
	Password string `json:"password" validate:"required"`
}

// HandleSessionCreate logs a user in with a username + password, exchanging
// them for a browser session - the credential exchange itself, so unlike
// every other route in this package it is deliberately left outside
// apiserver.AuthMiddleware (see route.go).
func HandleSessionCreate(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req SessionCreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		user, err := store.Auth.ValidatePassword(req.Username, req.Password)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Invalid username or password", http.StatusUnauthorized)
			return
		}
		if err != nil {
			slog.Error("failed to validate password", "error", err)
			http.Error(w, "Failed to create session", http.StatusInternalServerError)
			return
		}

		session, err := store.Auth.CreateSession(user.ID)
		if err != nil {
			slog.Error("failed to create session", "user_id", user.ID, "error", err)
			http.Error(w, "Failed to create session", http.StatusInternalServerError)
			return
		}

		setSessionCookies(w, r, session)
		slog.Info("session created", "user_id", user.ID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Session created"})
	}
}
