package auth

import (
	"encoding/json"
	"net/http"

	"controller/internal/apiserver/reqctx"
)

// SessionInfo is GET /a/session's response: who the caller is, so the WebUI
// can render role-aware UI (hide admin-only sections, disable writes for
// read-only users).
type SessionInfo struct {
	Username string `json:"username"`
	Role     string `json:"role"`
}

// HandleSessionGet serves GET /a/session - the current session's user and
// role (see reqctx - set by apiserver.AuthMiddleware, guaranteed present here
// since this route sits behind that middleware).
func HandleSessionGet() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := reqctx.UserFrom(r)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(SessionInfo{Username: user.Username, Role: user.Role})
	}
}
