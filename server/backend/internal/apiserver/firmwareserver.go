package apiserver

import (
	"errors"
	"log/slog"
	"net/http"
	"os"

	"controller/internal/apiserver/firmware_image"
	"controller/internal/config"
	"controller/internal/db"
)

// ServeFirmwareDownload starts a dedicated, device-facing HTTPS listener that
// serves exactly one thing: the tokenized firmware-image download
// (GET /fwdl/{token}). It is deliberately separate from the admin
// API/WebUI listener - devices never reach the web app, only this minimal
// token-authenticated endpoint, so a compromised device has nothing else to
// probe here. It uses the same TLS certificate/key as the other listeners (same
// host, same process), so a device already trusts it via the root CA embedded in
// its onboarding command. Mirrors Serve/ServeRepo's lifecycle: starts in the
// background, returns immediately, and the caller owns graceful shutdown via the
// returned *http.Server.
func ServeFirmwareDownload(addr, tlsCertPath, tlsKeyPath string, store *db.DataStore) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+config.FIRMWARE_DOWNLOAD_URL_PATH+"{token}", firmware_image.HandleDownload(store))

	httpSrv := &http.Server{Addr: addr, Handler: mux}

	go func() {
		var err error
		tlsEnabled := config.GetTLSEnabled()
		slog.Info("firmware download server starting", "addr", addr, "tls", tlsEnabled)
		if tlsEnabled {
			err = httpSrv.ListenAndServeTLS(tlsCertPath, tlsKeyPath)
		} else {
			err = httpSrv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("firmware download server error", "error", err)
			os.Exit(1)
		}
	}()

	return httpSrv
}
