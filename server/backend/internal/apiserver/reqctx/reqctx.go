// Package reqctx carries the authenticated user (resolved by
// apiserver.AuthMiddleware, either from a bearer APIToken or a session
// cookie) through the request context to handlers that need it - the
// token-management and user-management endpoints in internal/apiserver/auth,
// and any handler that needs to know the caller's role. Kept as its own tiny
// package (rather than living in apiserver or apiserver/auth directly) purely
// to avoid an import cycle: apiserver imports auth to register its routes, so
// auth can't import apiserver back.
package reqctx

import (
	"context"
	"net/http"

	"controller/internal/types"
)

type userKey struct{}

// WithUser returns a copy of r with the authenticated user attached to its
// context.
func WithUser(r *http.Request, user types.User) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), userKey{}, user))
}

// UserFrom returns the user apiserver.AuthMiddleware resolved for this
// request, if any.
func UserFrom(r *http.Request) (types.User, bool) {
	user, ok := r.Context().Value(userKey{}).(types.User)
	return user, ok
}
