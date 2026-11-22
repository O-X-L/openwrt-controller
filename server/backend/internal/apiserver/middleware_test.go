package apiserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"controller/internal/apiserver/reqctx"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

func TestAuthMiddlewareAcceptsValidBearerToken(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		ValidateAPITokenFunc: func(rawToken string) (types.User, types.APIToken, error) {
			if rawToken != "valid-token" {
				return types.User{}, types.APIToken{}, db.ErrNotFound
			}
			return types.User{ID: 1}, types.APIToken{ID: 1}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}

	called := false
	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) { called = true })

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	req.Header.Set(config.HEADER_AUTHORIZATION, "Bearer valid-token")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if !called {
		t.Fatalf("expected next handler to be called with a valid bearer token")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestAuthMiddlewareRejectsInvalidBearerToken(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		ValidateAPITokenFunc: func(rawToken string) (types.User, types.APIToken, error) {
			return types.User{}, types.APIToken{}, db.ErrNotFound
		},
	}
	store := &db.DataStore{Auth: mockAuth}

	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) {})

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	req.Header.Set(config.HEADER_AUTHORIZATION, "Bearer wrong")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestAuthMiddlewareRejectsMissingCredentials(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("next handler should not be called with no credentials at all")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestAuthMiddlewareAcceptsValidSessionCookieForGet(t *testing.T) {
	session := types.Session{ID: "sess-1", UserID: 2, CSRFToken: "csrf-1", ExpiresAt: time.Now().Add(time.Hour)}
	mockAuth := &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) {
			if id != session.ID {
				return types.Session{}, db.ErrNotFound
			}
			return session, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}

	called := false
	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) { called = true })

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: session.ID})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if !called {
		t.Fatalf("expected next handler to be called for a GET with a valid session cookie, no CSRF header needed")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestAuthMiddlewareRejectsMutatingSessionRequestWithoutCSRF(t *testing.T) {
	session := types.Session{ID: "sess-1", UserID: 2, CSRFToken: "csrf-1", ExpiresAt: time.Now().Add(time.Hour)}
	mockAuth := &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) { return session, nil },
	}
	store := &db.DataStore{Auth: mockAuth}

	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("next handler should not be called without a matching CSRF header")
	})

	req := httptest.NewRequest(http.MethodPost, "/api/devices", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: session.ID})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rec.Code)
	}
}

func TestAuthMiddlewareAcceptsMutatingSessionRequestWithValidCSRF(t *testing.T) {
	session := types.Session{ID: "sess-1", UserID: 2, CSRFToken: "csrf-1", ExpiresAt: time.Now().Add(time.Hour)}
	mockAuth := &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) { return session, nil },
		GetUserFunc:    func(id int) (types.User, error) { return types.User{ID: id, Role: types.RoleAdmin}, nil },
	}
	store := &db.DataStore{Auth: mockAuth}

	called := false
	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) { called = true })

	req := httptest.NewRequest(http.MethodPost, "/api/devices", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: session.ID})
	req.Header.Set(config.HEADER_CSRF_TOKEN, session.CSRFToken)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if !called {
		t.Fatalf("expected next handler to be called with a matching CSRF header")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestAuthMiddlewareRejectsReadOnlyMutation(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) {
			return types.Session{ID: id, UserID: 2, CSRFToken: "csrf-1", ExpiresAt: time.Now().Add(time.Hour)}, nil
		},
		GetUserFunc: func(id int) (types.User, error) {
			return types.User{ID: id, Role: types.RoleReadOnly}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}

	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("next handler should not be called for a read-only user's mutation")
	})

	req := httptest.NewRequest(http.MethodPost, "/api/devices", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "sess-1"})
	req.Header.Set(config.HEADER_CSRF_TOKEN, "csrf-1")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rec.Code)
	}
}

func TestAuthMiddlewareAllowsReadOnlyLogout(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) {
			return types.Session{ID: id, UserID: 2, CSRFToken: "csrf-1", ExpiresAt: time.Now().Add(time.Hour)}, nil
		},
		GetUserFunc: func(id int) (types.User, error) {
			return types.User{ID: id, Role: types.RoleReadOnly}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}

	called := false
	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) { called = true })

	req := httptest.NewRequest(http.MethodDelete, "/a/session", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "sess-1"})
	req.Header.Set(config.HEADER_CSRF_TOKEN, "csrf-1")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if !called {
		t.Fatalf("expected a read-only user to be able to log out")
	}
}

func TestAuthMiddlewareAllowsReadOnlyOwnTokenCreate(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) {
			return types.Session{ID: id, UserID: 2, CSRFToken: "csrf-1", ExpiresAt: time.Now().Add(time.Hour)}, nil
		},
		GetUserFunc: func(id int) (types.User, error) {
			return types.User{ID: id, Role: types.RoleReadOnly}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}

	called := false
	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) { called = true })

	req := httptest.NewRequest(http.MethodPost, "/a/token", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "sess-1"})
	req.Header.Set(config.HEADER_CSRF_TOKEN, "csrf-1")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if !called {
		t.Fatalf("expected a read-only user to be able to create their own API token")
	}
}

func TestAuthMiddlewareAllowsReadOnlyOwnTokenDelete(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) {
			return types.Session{ID: id, UserID: 2, CSRFToken: "csrf-1", ExpiresAt: time.Now().Add(time.Hour)}, nil
		},
		GetUserFunc: func(id int) (types.User, error) {
			return types.User{ID: id, Role: types.RoleReadOnly}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}

	called := false
	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) { called = true })

	req := httptest.NewRequest(http.MethodDelete, "/a/token/5", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "sess-1"})
	req.Header.Set(config.HEADER_CSRF_TOKEN, "csrf-1")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if !called {
		t.Fatalf("expected a read-only user to be able to delete their own API token")
	}
}

func TestAdminOnlyRejectsNonAdmin(t *testing.T) {
	handler := AdminOnly(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("next handler should not be called for a non-admin")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	req = reqctx.WithUser(req, types.User{ID: 2, Role: types.RoleReadWrite})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rec.Code)
	}
}

func TestAdminOnlyAcceptsAdmin(t *testing.T) {
	called := false
	handler := AdminOnly(func(w http.ResponseWriter, r *http.Request) { called = true })

	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	req = reqctx.WithUser(req, types.User{ID: 1, Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if !called {
		t.Errorf("expected next handler to be called for an admin")
	}
}

func TestAuthMiddlewareRejectsExpiredSession(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) { return types.Session{}, db.ErrNotFound },
	}
	store := &db.DataStore{Auth: mockAuth}

	handler := AuthMiddleware(store)(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("next handler should not be called for an expired/unknown session")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "expired"})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestIsAuthenticatedRequestAcceptsValidBearerToken(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{
		ValidateAPITokenFunc: func(rawToken string) (types.User, types.APIToken, error) {
			if rawToken != "valid-token" {
				return types.User{}, types.APIToken{}, db.ErrNotFound
			}
			return types.User{ID: 1}, types.APIToken{ID: 1}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.Header.Set(config.HEADER_AUTHORIZATION, "Bearer valid-token")

	if !IsAuthenticatedRequest(req, store) {
		t.Error("expected true for a valid bearer token")
	}
}

func TestIsAuthenticatedRequestAcceptsValidSessionCookie(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) {
			return types.Session{ID: id, UserID: 1}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "sess-1"})

	if !IsAuthenticatedRequest(req, store) {
		t.Error("expected true for a valid session cookie")
	}
}

// TestIsAuthenticatedRequestNeedsNoCSRFForGet guards the one deliberate
// difference from AuthMiddleware: this is used to gate a plain page GET
// (the WebUI's own route guard), which never carries a CSRF header at all -
// requiring one here would lock every page load out.
func TestIsAuthenticatedRequestNeedsNoCSRFForGet(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) {
			return types.Session{ID: id, UserID: 1, CSRFToken: "csrf-1"}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "sess-1"})
	// deliberately no X-CSRF-Token header set

	if !IsAuthenticatedRequest(req, store) {
		t.Error("expected true even without a CSRF header for a plain page GET")
	}
}

func TestIsAuthenticatedRequestRejectsMissingCredentials(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)

	if IsAuthenticatedRequest(req, store) {
		t.Error("expected false with no credentials at all")
	}
}

func TestIsAuthenticatedRequestRejectsExpiredSession(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{
		GetSessionFunc: func(id string) (types.Session, error) { return types.Session{}, db.ErrNotFound },
	}}

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "expired"})

	if IsAuthenticatedRequest(req, store) {
		t.Error("expected false for an expired/unknown session")
	}
}

func TestIsAuthenticatedRequestRejectsInvalidBearerToken(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{
		ValidateAPITokenFunc: func(rawToken string) (types.User, types.APIToken, error) {
			return types.User{}, types.APIToken{}, db.ErrNotFound
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.Header.Set(config.HEADER_AUTHORIZATION, "Bearer wrong")

	if IsAuthenticatedRequest(req, store) {
		t.Error("expected false for an invalid bearer token")
	}
}

func TestCORSMiddlewareDefaultsToWildcard(t *testing.T) {
	os.Unsetenv(config.ENV_DEV_FRONTEND_ORIGIN)

	called := false
	handler := CORSMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if !called {
		t.Errorf("expected next handler to be called for a non-OPTIONS request")
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("expected wildcard origin when no dev origin is configured, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("expected no credentials header alongside the wildcard origin")
	}
}

func TestCORSMiddlewareReflectsConfiguredDevOrigin(t *testing.T) {
	os.Setenv(config.ENV_DEV_FRONTEND_ORIGIN, "http://localhost:5173")
	defer os.Unsetenv(config.ENV_DEV_FRONTEND_ORIGIN)

	handler := CORSMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Errorf("expected the configured dev origin to be reflected, got %q", got)
	}
	if rec.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("expected credentials to be allowed for the matching dev origin")
	}
}

func TestCORSMiddlewareHandlesPreflight(t *testing.T) {
	called := false
	handler := CORSMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))

	req := httptest.NewRequest(http.MethodOptions, "/api/devices", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if called {
		t.Errorf("expected OPTIONS preflight to short-circuit before reaching next handler")
	}
	if rec.Code != http.StatusNoContent {
		t.Errorf("expected 204, got %d", rec.Code)
	}
	// Every method the WebUI actually uses (apiFetch's get/post/put/patch/
	// delete): a method missing here makes the browser block the request
	// at the preflight when the dev frontend runs on its own origin - the
	// page then only sees an opaque network error.
	got := rec.Header().Get("Access-Control-Allow-Methods")
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		if !strings.Contains(got, m) {
			t.Errorf("expected %s in Access-Control-Allow-Methods, got %q", m, got)
		}
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, config.HEADER_CSRF_TOKEN) {
		t.Errorf("expected %s in Access-Control-Allow-Headers, got %q", config.HEADER_CSRF_TOKEN, got)
	}
}
