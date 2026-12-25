package firmware_image

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleFetchRefusesDuplicateVersion(t *testing.T) {
	var gotSource string
	store := &db.DataStore{FirmwareImage: &db.TestMockFirmwareImageStore{
		GetFirmwareImageByModelVersionSourceFunc: func(model, version, source string) (types.FirmwareImage, error) {
			gotSource = source
			return types.FirmwareImage{ID: 1, Model: model, Version: version}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodPost, "/api/firmware-images/fetch",
		strings.NewReader(`{"model":"Ubiquiti UniFi AP Pro","version":"25.12.7"}`))
	rec := httptest.NewRecorder()
	HandleFetch(store, validator.New())(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an already-cached version, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotSource != types.FirmwareSourceFirmwareSelector {
		t.Errorf("expected the redundant-fetch check to look only at official images (source %q), got %q",
			types.FirmwareSourceFirmwareSelector, gotSource)
	}
}

func TestHandleFetchRejectsUnknownModel(t *testing.T) {
	store := &db.DataStore{FirmwareImage: &db.TestMockFirmwareImageStore{}}

	req := httptest.NewRequest(http.MethodPost, "/api/firmware-images/fetch",
		strings.NewReader(`{"model":"no such model","version":"25.12.7"}`))
	rec := httptest.NewRecorder()
	HandleFetch(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for an unknown model, got %d: %s", rec.Code, rec.Body.String())
	}
}
