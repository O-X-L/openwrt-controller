package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/apiserver/reqctx"
	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

// HandleTokenDelete revokes an APIToken. A user may only revoke their own
// tokens; an admin may revoke any (caller's user/role are in the request
// context).
func HandleTokenDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		caller, ok := reqctx.UserFrom(r)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid token id", http.StatusBadRequest)
			return
		}

		tok, err := store.Auth.GetAPIToken(id)
		switch {
		case errors.Is(err, db.ErrNotFound):
			http.Error(w, "Token not found", http.StatusNotFound)
			return
		case err != nil:
			slog.Error("failed to get api token", "token_id", id, "error", err)
			http.Error(w, "Failed to revoke token", http.StatusInternalServerError)
			return
		}

		if caller.Role != types.RoleAdmin && tok.UserID != caller.ID {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		if err := store.Auth.RevokeAPIToken(id); err != nil {
			slog.Error("failed to revoke api token", "token_id", id, "error", err)
			http.Error(w, "Failed to revoke token", http.StatusInternalServerError)
			return
		}
		slog.Info("api token revoked", "token_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Token revoked"})
	}
}
