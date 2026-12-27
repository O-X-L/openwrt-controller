package auth

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"controller/internal/apiserver/reqctx"
	"controller/internal/db"
)

// HandleTokenList lists the calling user's own APITokens - never the hash
// (see types.APIToken's TokenHash doc comment).
func HandleTokenList(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := reqctx.UserFrom(r)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		tokens, err := store.Auth.ListAPITokens(user.ID)
		if err != nil {
			slog.Error("failed to list api tokens", "user_id", user.ID, "error", err)
			http.Error(w, "Failed to list tokens", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(tokens)
	}
}
