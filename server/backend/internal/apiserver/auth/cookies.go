package auth

import (
	"net/http"
	"time"

	"controller/internal/config"
	"controller/internal/types"
)

// setSessionCookies sets both the HttpOnly "sid" cookie and the
// JS-readable "csrf" one - see types.Session's doc comment. Secure is
// derived from the actual request (r.TLS != nil) rather than a static
// config flag, so it's always correct whether this controller is serving
// plain HTTP (e.g. local `go run ./cmd/controller`) or TLS.
func setSessionCookies(w http.ResponseWriter, r *http.Request, session types.Session) {
	secure := r.TLS != nil
	http.SetCookie(w, &http.Cookie{
		Name: config.COOKIE_SESSION, Value: session.ID, Path: "/", Expires: session.ExpiresAt,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name: config.COOKIE_CSRF, Value: session.CSRFToken, Path: "/", Expires: session.ExpiresAt,
		HttpOnly: false, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

// clearSessionCookies expires both cookies immediately - used by logout.
func clearSessionCookies(w http.ResponseWriter, r *http.Request) {
	secure := r.TLS != nil
	expired := time.Unix(0, 0)
	http.SetCookie(w, &http.Cookie{
		Name: config.COOKIE_SESSION, Value: "", Path: "/", Expires: expired,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name: config.COOKIE_CSRF, Value: "", Path: "/", Expires: expired,
		HttpOnly: false, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}
