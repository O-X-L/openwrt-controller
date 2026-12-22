package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func alwaysAuthenticated(*http.Request) bool { return true }
func neverAuthenticated(*http.Request) bool  { return false }

// fixtureFS is the embedded dist content the SPA tests need (a real
// index.html and a real static asset) without depending on a full frontend
// build having been run into web/dist/ - which is a gitignored artifact,
// so a fresh checkout (CI) has only the _keep.txt placeholder.
func fixtureFS() fs.FS {
	return fstest.MapFS{
		"dist/index.html": &fstest.MapFile{
			Data: []byte("<!DOCTYPE html><html><head><title>test</title></head><body>app shell</body></html>"),
		},
		"dist/_app/version.json": &fstest.MapFile{
			Data: []byte(`{"version":"test"}`),
		},
	}
}

func newTestHandler(auth func(*http.Request) bool) http.Handler {
	return newHandler(fixtureFS(), auth)
}

func TestNewHandlerServesRealStaticAssetsRegardlessOfAuth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/_app/version.json", nil)
	rec := httptest.NewRecorder()
	newTestHandler(neverAuthenticated).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for a real static asset even when unauthenticated, got %d", rec.Code)
	}
}

func TestNewHandlerUnknownAssetPath404s(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/_app/does-not-exist.js", nil)
	rec := httptest.NewRecorder()
	newTestHandler(alwaysAuthenticated).ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected 404 for an unknown asset path, got %d", rec.Code)
	}
}

func TestNewHandlerServesLoginPageWhenUnauthenticated(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	rec := httptest.NewRecorder()
	newTestHandler(neverAuthenticated).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /login even when unauthenticated, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<html") {
		t.Errorf("expected index.html's content, got: %s", rec.Body.String())
	}
}

// TestNewHandlerRedirectsUnauthenticatedNonLoginRoutes guards the actual
// bug report this exists for: a direct/bookmarked GET to a protected route
// (e.g. /settings) while logged out must redirect to /login server-side,
// not silently serve the SPA shell.
func TestNewHandlerRedirectsUnauthenticatedNonLoginRoutes(t *testing.T) {
	for _, path := range []string{"/", "/settings", "/devices", "/devices/42", "/groups/3/settings"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			newTestHandler(neverAuthenticated).ServeHTTP(rec, req)

			if rec.Code != http.StatusFound {
				t.Fatalf("expected 302, got %d", rec.Code)
			}
			if loc := rec.Header().Get("Location"); loc != loginPath {
				t.Errorf("expected redirect to %q, got %q", loginPath, loc)
			}
		})
	}
}

// TestNewHandlerServesIndexHTMLBypassAttemptGated guards that requesting
// "index.html" directly can't bypass the auth gate the SPA-fallback branch
// applies - it's a real file in the embedded dist, so without the explicit
// exclusion it would otherwise hit the direct-serve fast path instead.
func TestNewHandlerServesIndexHTMLBypassAttemptGated(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/index.html", nil)
	rec := httptest.NewRecorder()
	newTestHandler(neverAuthenticated).ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("expected a direct /index.html request to be gated (302), got %d", rec.Code)
	}
}

func TestNewHandlerServesAppWhenAuthenticated(t *testing.T) {
	for _, path := range []string{"/", "/settings", "/devices/42"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			newTestHandler(alwaysAuthenticated).ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d", rec.Code)
			}
			if !strings.Contains(rec.Body.String(), "<html") {
				t.Errorf("expected index.html's content, got: %s", rec.Body.String())
			}
		})
	}
}

// An unknown API path is a 404, whoever asks: the SPA's index.html (for an
// authenticated client) or a redirect to /login (for an anonymous one) would
// reach a client expecting JSON as a parse error, hiding that the endpoint
// simply does not exist in this controller.
func TestNewHandlerUnknownAPIPathsAre404NotTheAppShell(t *testing.T) {
	for _, path := range []string{"/api/stats_group/2/devices", "/api/", "/api/nope/1", "/a/unknown", "/a/"} {
		for name, auth := range map[string]func(*http.Request) bool{"authenticated": alwaysAuthenticated, "anonymous": neverAuthenticated} {
			t.Run(name+" "+path, func(t *testing.T) {
				rec := httptest.NewRecorder()
				newTestHandler(auth).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

				if rec.Code != http.StatusNotFound {
					t.Fatalf("expected 404, got %d", rec.Code)
				}
				if loc := rec.Header().Get("Location"); loc != "" {
					t.Errorf("no redirect expected, got %q", loc)
				}
				if strings.Contains(rec.Body.String(), "<html") {
					t.Errorf("the app shell must not be served for an API path")
				}
				if !strings.Contains(rec.Body.String(), path) {
					t.Errorf("the message should name the unknown endpoint, got %q", rec.Body.String())
				}
			})
		}
	}
}

func TestNewHandlerAppRoutesThatMerelyStartWithAnAPILookingWordStillWork(t *testing.T) {
	// "/apis" and "/about" are client routes, not under "/api/" or "/a/"
	for _, path := range []string{"/apis", "/about", "/api", "/devices"} {
		rec := httptest.NewRecorder()
		newTestHandler(alwaysAuthenticated).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s: expected the app shell (200), got %d", path, rec.Code)
		}
	}
}

func TestNewHandlerSetsContentSecurityPolicy(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestHandler(alwaysAuthenticated).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rec.Header().Get("Content-Security-Policy"); got != contentSecurityPolicy {
		t.Errorf("expected the CSP header, got %q", got)
	}
}
