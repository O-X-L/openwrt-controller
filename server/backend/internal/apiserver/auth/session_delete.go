package auth

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

// HandleSessionDelete logs out - idempotent, always clears cookies and
// returns 200 even with no/invalid session cookie to begin with.
func HandleSessionDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(config.COOKIE_SESSION); err == nil {
			if err := store.Auth.DeleteSession(cookie.Value); err != nil {
				slog.Error("failed to delete session", "error", err)
			}
		}
		clearSessionCookies(w, r)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Logged out"})
	}
}
