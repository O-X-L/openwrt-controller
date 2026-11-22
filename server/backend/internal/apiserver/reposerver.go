package apiserver

import (
	"errors"
	"log/slog"
	"net/http"
	"os"

	"controller/internal/config"
)

// repoHandler serves the static files of the self-hosted agent apk repo
// (setup.sh, packages.adb, the .apk files, ...) from dir. http.FileServer
// both serves files and renders a directory listing for a directory without
// an index, which is exactly what an apk repo needs: files are fetched by
// path, and the directory itself stays browsable.
func repoHandler(dir string) http.Handler {
	return AccessLogMiddleware(http.FileServer(http.Dir(dir)))
}

// ServeRepo starts a second HTTPS listener - distinct from the API/WebUI
// listener Serve starts - that serves the agent apk repo's static files.
// It uses the same TLS certificate/key as the API listener: it's the same
// host and the same process, so a device already trusts this certificate via
// the root CA embedded in its onboarding command (Roadmap.md A10's
// "controller as a local mirror"). Mirrors Serve's lifecycle: it starts in
// the background and returns immediately, and the caller owns graceful
// shutdown via the returned *http.Server - the repo listener must shut down
// together with the API listener and the embedded MQTT broker under the one
// process-level signal handler. When TLS is disabled (config.GetTLSEnabled,
// the local `go run ./cmd/controller` workflow) it serves plain HTTP, exactly
// like Serve.
func ServeRepo(addr, tlsCertPath, tlsKeyPath, dir string) *http.Server {
	httpSrv := &http.Server{
		Addr:    addr,
		Handler: repoHandler(dir),
	}

	go func() {
		var err error
		tlsEnabled := config.GetTLSEnabled()
		slog.Info("repo server starting", "addr", addr, "dir", dir, "tls", tlsEnabled)
		if tlsEnabled {
			err = httpSrv.ListenAndServeTLS(tlsCertPath, tlsKeyPath)
		} else {
			err = httpSrv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("repo ListenAndServe error", "error", err)
			os.Exit(1)
		}
	}()

	return httpSrv
}
