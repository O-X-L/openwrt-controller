package apiserver

import (
	"errors"
	"log/slog"
	"net/http"
	"os"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/mqttservice"
	"controller/internal/pki"
)

type Server struct {
	DataStore     *db.DataStore
	Mux           *http.ServeMux
	Validator     *validator.Validate
	CA            *pki.CA
	ClientCertDir string
	RootCACertPEM string
	Publisher     mqttservice.Publisher
}

// NewServer wires up the validator and every route. clientCertDir is where
// issued device client-certs are persisted (see pki.WriteClientCert) -
// typically the directory the sub-CA itself lives in. rootCACertPEM is
// embedded in each onboarded device's config as its trust anchor - not the
// sub-CA ca holds, since a device only ever verifies the *server's* TLS
// cert (the embedded broker's, signed directly by the root), never another
// device's - see internal/onboarding.IssueDeviceConfig.
func NewServer(store *db.DataStore, ca *pki.CA, clientCertDir, rootCACertPEM string, publisher mqttservice.Publisher) *Server {
	srv := &Server{
		DataStore:     store,
		Mux:           http.NewServeMux(),
		Validator:     validator.New(),
		CA:            ca,
		ClientCertDir: clientCertDir,
		RootCACertPEM: rootCACertPEM,
		Publisher:     publisher,
	}
	srv.setupRoutes()
	return srv
}

// Serve starts the HTTP server in the background and returns immediately -
// the caller owns the process's overall lifecycle (signal handling,
// graceful shutdown via the returned *http.Server's own Shutdown method),
// since this server normally runs alongside the embedded MQTT broker in the
// same process (see cmd/controller) and both need to shut down together
// under one signal handler, not two independent ones. If both tlsCertPath
// and tlsKeyPath are set, it serves TLS; otherwise plain HTTP (e.g. the
// local `go run ./cmd/controller` dev workflow).
func (s *Server) Serve(addr, tlsCertPath, tlsKeyPath string) *http.Server {
	httpSrv := &http.Server{
		Addr:    addr,
		Handler: AccessLogMiddleware(CORSMiddleware(s.Mux)),
	}

	go func() {
		var err error
		tlsEnabled := config.GetTLSEnabled()
		slog.Info("API server starting", "addr", addr, "tls", tlsEnabled)
		if tlsEnabled {
			err = httpSrv.ListenAndServeTLS(tlsCertPath, tlsKeyPath)
		} else {
			err = httpSrv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("ListenAndServe error", "error", err)
			os.Exit(1)
		}
	}()

	return httpSrv
}
