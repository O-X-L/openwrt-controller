package auth

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/apiserver/reqctx"
	"controller/internal/db"
	"controller/internal/types"
)

type TokenCreateRequest struct {
	Label string `json:"label" validate:"required,max=255"`
}

// TokenCreateResponse embeds the created row's own fields plus the raw
// token - returned once, here, and never again (see types.APIToken's
// TokenHash doc comment).
type TokenCreateResponse struct {
	types.APIToken
	Token string `json:"token"`
}

// HandleTokenCreate creates a new APIToken for the calling user (see
// reqctx - set by apiserver.AuthMiddleware, guaranteed present here since
// this route sits behind that middleware).
func HandleTokenCreate(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := reqctx.UserFrom(r)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		var req TokenCreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		raw, tok, err := store.Auth.CreateAPIToken(user.ID, req.Label)
		if err != nil {
			slog.Error("failed to create api token", "user_id", user.ID, "error", err)
			http.Error(w, "Failed to create token", http.StatusInternalServerError)
			return
		}
		slog.Info("api token created", "user_id", user.ID, "token_id", tok.ID)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(TokenCreateResponse{APIToken: tok, Token: raw})
	}
}
