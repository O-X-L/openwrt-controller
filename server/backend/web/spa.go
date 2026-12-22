package web

import (
	"io/fs"
	"net/http"
	"strings"
)

// apiPrefixes are the paths of the controller's own HTTP API. A request under
// one that no API handler took is an unknown endpoint (a client newer than the
// running controller, a typo) and answers 404 - never the SPA's index.html or
// a redirect to the login page, which a client expecting JSON can only report
// as a baffling parse error.
var apiPrefixes = []string{"/api/", "/a/"}

// staticAssetPrefixes are paths a wrong/expired build should 404 on
// rather than silently falling back to index.html (unlike an unknown
// client-side SvelteKit route, which should fall back so the SPA router
// can resolve it).
var staticAssetPrefixes = []string{"_app/"}

// loginPath is the one route exempt from NewHandler's auth gate - every
// other route falls back to index.html (this is an SPA with
// `fallback: 'index.html'` - see svelte.config.js - so login.html/etc don't
// exist as real files; there's nothing else to distinguish "/login" from
// any other client route at the HTTP layer).
const loginPath = "/login"

// contentSecurityPolicy is the CSP served with the embedded WebUI. It is a
// same-origin-only policy: the SPA never talks to anything but this
// controller, so connect-src/img-src/font-src are all locked to 'self'
// (plus data: for a handful of inline images) and object-src/base-uri/
// frame-ancestors are shut off. script-src and style-src need 'unsafe-inline'
// because app.html carries an inline theme bootstrap (runs before the first
// paint to avoid a dark-mode flash) and several components set inline
// `style=` attributes - the rest of the policy still blocks loading anything
// from outside the controller, clickjacking, and plugin/iframe embedding.
const contentSecurityPolicy = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'"

// NewHandler serves the embedded SvelteKit build: a plain static-file
// server for its own asset paths, falling back to index.html for
// everything else (client-side SPA routing - matches adapter-static's own
// `fallback: 'index.html'` in svelte.config.js). Mounted at "/" in
// apiserver.setupRoutes, after every /api/*, /a/*, /healthz pattern - Go's
// http.ServeMux always prefers the more specific pattern regardless of
// registration order, so this can never shadow a real API route.
//
// isAuthenticated gates the SPA-fallback branch only (real static assets -
// JS/CSS/images under _app/, etc. - are always served regardless: the
// browser needs them to even render the login page's own JS bundle, and
// none of them are per-user/sensitive content anyway, just the compiled
// app shell). A request for any route other than loginPath that isn't
// authenticated gets redirected to loginPath instead of index.html - this
// is what makes e.g. a direct/bookmarked GET /settings while logged out
// land on the login page itself, rather than relying solely on the SPA's
// own client-side redirect (apiserver.IsAuthenticatedRequest is the
// production caller - same two credentials AuthMiddleware accepts).
func NewHandler(isAuthenticated func(*http.Request) bool) http.Handler {
	return newHandler(FS, isAuthenticated)
}

// newHandler is NewHandler against an explicit fs.FS: the production embed
// (web.FS, via NewHandler) or an in-memory fixture (spa_test.go), so the
// SPA-serving logic is testable on a fresh checkout without a real frontend
// build in web/dist/.
func newHandler(embedded fs.FS, isAuthenticated func(*http.Request) bool) http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic("web: dist subdirectory missing from embed - " + err.Error())
	}
	fileServer := http.FileServer(http.FS(dist))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)

		for _, prefix := range apiPrefixes {
			if strings.HasPrefix(r.URL.Path, prefix) {
				http.Error(w, "Unknown API endpoint: "+r.Method+" "+r.URL.Path, http.StatusNotFound)
				return
			}
		}

		path := strings.TrimPrefix(r.URL.Path, "/")

		// "index.html" is deliberately excluded from the direct-serve fast
		// path below (unlike every other real file) - it must go through
		// the same auth gate the SPA-fallback branch applies, or a request
		// for it by its literal name would bypass the gate entirely.
		if path != "" && path != "index.html" {
			if _, err := fs.Stat(dist, path); err == nil {
				// A real file at this exact path - let http.FileServer
				// serve it directly, keeping the original request untouched.
				fileServer.ServeHTTP(w, r)
				return
			}

			for _, prefix := range staticAssetPrefixes {
				if strings.HasPrefix(path, prefix) {
					http.NotFound(w, r)
					return
				}
			}
		}

		if r.URL.Path != loginPath && !isAuthenticated(r) {
			http.Redirect(w, r, loginPath, http.StatusFound)
			return
		}

		// SPA fallback: an unknown, non-asset path (e.g. "devices/5") -
		// serve index.html's content directly via http.ServeContent
		// rather than routing back through http.FileServer/fileServer,
		// which would 301-redirect any request whose *path* ends in
		// "/index.html" to "./" (see net/http's serveFile) - we want the
		// browser to keep the original client-side route in its address
		// bar, not get redirected to "/".
		f, err := dist.Open("index.html")
		if err != nil {
			http.Error(w, "WebUI not built yet - run `npm run build` in server/frontend (see Overview.md)", http.StatusServiceUnavailable)
			return
		}
		defer f.Close()

		info, err := f.Stat()
		if err != nil {
			http.Error(w, "WebUI not built yet - run `npm run build` in server/frontend (see Overview.md)", http.StatusServiceUnavailable)
			return
		}

		seeker, ok := f.(interface {
			Read([]byte) (int, error)
			Seek(int64, int) (int64, error)
		})
		if !ok {
			http.Error(w, "Failed to serve WebUI", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Cache-Control", "max-age=600, must-revalidate")
		http.ServeContent(w, r, "index.html", info.ModTime(), seeker)
	})
}
