package apiserver

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"controller/internal/apiserver/reqctx"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
	"controller/internal/util"
)

// AuthMiddleware accepts either credential a caller might present:
//   - "Authorization: Bearer <token>" - a raw db.AuthStore.APIToken value,
//     validated directly against its hash. No CSRF check: a header only a
//     script/JS explicitly sets can't be forged by a third-party page the
//     way an automatically-sent cookie can.
//   - the "sid" session cookie (set by POST /a/session) - a mutating
//     request additionally needs a matching HEADER_CSRF_TOKEN header
//     (config.COOKIE_CSRF's value), same CSRF scheme server/example uses.
//
// On success, the resolved user (with their role) is attached to the request
// context (see reqctx), and the role is enforced: a read-only user may only
// view (GET/HEAD), with the sole exception of logging out. Unlike the old
// single-static-token AuthMiddleware this replaces, there is no "auth
// disabled" passthrough anymore: db.InitDB's seeding step
// (cmd/controller/main.go) guarantees at least the "admin" User exists
// before the server ever accepts a connection - either seeded once from
// OWC_INITIAL_ADMIN_PWD_HASH, or the process refuses to start at all.
func AuthMiddleware(store *db.DataStore) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var user types.User

			header := r.Header.Get(config.HEADER_AUTHORIZATION)
			if strings.HasPrefix(header, "Bearer ") {
				token := strings.TrimPrefix(header, "Bearer ")
				u, _, err := store.Auth.ValidateAPIToken(token)
				if err != nil {
					if !errors.Is(err, db.ErrNotFound) {
						slog.Error("failed to validate api token", "error", err)
					}
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
					return
				}
				user = u
			} else if cookie, cerr := r.Cookie(config.COOKIE_SESSION); cerr == nil {
				session, err := store.Auth.GetSession(cookie.Value)
				if err != nil {
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
					return
				}

				if r.Method != http.MethodGet && r.Method != http.MethodHead {
					reqCSRF := r.Header.Get(config.HEADER_CSRF_TOKEN)
					if reqCSRF == "" || subtle.ConstantTimeCompare([]byte(reqCSRF), []byte(session.CSRFToken)) != 1 {
						http.Error(w, "Invalid CSRF token", http.StatusForbidden)
						return
					}
				}

				u, err := store.Auth.GetUser(session.UserID)
				if err != nil {
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
					return
				}
				user = u
			} else {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			// Read-only users (and the pre-migration empty role, treated as
			// least-privilege) may only view, plus a couple of self-service
			// mutations that can't escalate privilege (see
			// isAllowedReadOnlyMutation).
			if user.Role == "" || user.Role == types.RoleReadOnly {
				if r.Method != http.MethodGet && r.Method != http.MethodHead && !isAllowedReadOnlyMutation(r) {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return
				}
			}

			next.ServeHTTP(w, reqctx.WithUser(r, user))
		}
	}
}

// isAllowedReadOnlyMutation reports whether a read-only user may perform this
// non-GET/HEAD request. Two carve-outs, both of which can't escalate
// privilege:
//
//   - DELETE /a/session - logging out.
//   - POST /a/token and DELETE /a/token/{id} - managing their own API keys
//     (a key inherits the user's own role, so a read-only user can only ever
//     mint another read-only key - e.g. a "monitoring" user creating a key for
//     their metrics scraper).
func isAllowedReadOnlyMutation(r *http.Request) bool {
	if r.Method == http.MethodDelete && r.URL.Path == "/a/session" {
		return true
	}
	if r.Method == http.MethodPost && r.URL.Path == "/a/token" {
		return true
	}
	if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/a/token/") {
		return true
	}
	return false
}

// RequireRole gates a handler behind a specific role, on top of
// AuthMiddleware (which must have run first so the user is in the request
// context). Used for admin-only routes - user management and global settings.
func RequireRole(role string) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			user, ok := reqctx.UserFrom(r)
			if !ok || user.Role != role {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			next(w, r)
		}
	}
}

// AdminOnly is RequireRole(types.RoleAdmin) - see its doc comment.
func AdminOnly(next http.HandlerFunc) http.HandlerFunc {
	return RequireRole(types.RoleAdmin)(next)
}

// IsAuthenticatedRequest reports whether r carries a valid credential -
// either accepted by AuthMiddleware (a bearer token or a live session
// cookie), minus the CSRF check (this is used to gate a plain page GET -
// the embedded WebUI's own route guard, web.NewHandler via route.go - not
// a mutating API call, so there's no CSRF token to check in the first
// place). Used instead of AuthMiddleware itself since that writes a 401
// response body on failure; this just returns a bool so the caller can
// decide what to do instead (redirect to /login, rather than an API-style
// error response).
func IsAuthenticatedRequest(r *http.Request, store *db.DataStore) bool {
	header := r.Header.Get(config.HEADER_AUTHORIZATION)
	if strings.HasPrefix(header, "Bearer ") {
		token := strings.TrimPrefix(header, "Bearer ")
		_, _, err := store.Auth.ValidateAPIToken(token)
		return err == nil
	}

	if cookie, err := r.Cookie(config.COOKIE_SESSION); err == nil {
		_, err := store.Auth.GetSession(cookie.Value)
		return err == nil
	}

	return false
}

// statusRecorder captures the status code a handler actually wrote, since
// http.ResponseWriter itself has no getter for it - AccessLogMiddleware
// needs it after next.ServeHTTP returns, not just what was written to the
// client directly.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// AccessLogMiddleware logs one structured line per HTTP request, including
// the client's IP (r.RemoteAddr, port stripped via util.HostOnly - see its
// doc comment) - trustworthy here since this server terminates TLS directly
// with no reverse-proxy in front (see Design.md/CHANGELOG's haproxy
// removal), so it's never a proxy's own address. Wraps the whole mux (see
// Server.Serve), so it sees every request, including ones
// AuthMiddleware/CORSMiddleware go on to reject.
func AccessLogMiddleware(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("http request",
			"ip", util.HostOnly(r.RemoteAddr),
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	}
}

// CORSMiddleware adds CORS headers for the WebUI. The embedded-production
// frontend is served same-origin (see cmd/controller's go:embed) and never
// triggers CORS at all; this only matters for local frontend development
// (`vite dev` on its own origin against a live backend). Credentialed
// requests (the "sid"/"csrf" cookies) can't be combined with a wildcard
// Access-Control-Allow-Origin per the CORS spec - browsers reject that
// outright - so credentials are only ever allowed for the one origin
// config.GetDevFrontendOrigin names; every other origin still gets the
// permissive `*` (fine, since nothing credentialed can use it anyway).
func CORSMiddleware(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		devOrigin := config.GetDevFrontendOrigin()
		if devOrigin != "" && r.Header.Get("Origin") == devOrigin {
			w.Header().Set("Access-Control-Allow-Origin", devOrigin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, "+config.HEADER_CSRF_TOKEN)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	}
}
