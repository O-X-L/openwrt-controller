package apiserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthzKeepsItsStatusAndReportsTheBuild(t *testing.T) {
	srv := NewServer(nil, nil, "", "", nil)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	// scripts wait for this exact string
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Errorf(`the body must still contain "status":"ok", got %s`, rec.Body.String())
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	started, err := time.Parse(time.RFC3339, body["started_at"])
	if err != nil || time.Since(started) > time.Hour || started.After(time.Now().Add(time.Minute)) {
		t.Errorf("started_at must be this process's start time, got %q (%v)", body["started_at"], err)
	}
	if built, ok := body["built_at"]; !ok {
		t.Errorf("built_at must be reported (empty when unknown)")
	} else if built != "" {
		if _, err := time.Parse(time.RFC3339, built); err != nil {
			t.Errorf("built_at must be RFC 3339 when known, got %q", built)
		}
	}
	if _, ok := body["version"]; !ok {
		t.Errorf("version must be reported")
	}
}

func TestHealthzNeedsNoAuth(t *testing.T) {
	srv := NewServer(nil, nil, "", "", nil)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("/healthz is public (the e2e scripts poll it before anything exists), got %d", rec.Code)
	}
}
