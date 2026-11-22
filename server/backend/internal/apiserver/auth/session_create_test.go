package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleSessionCreateSuccess(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		ValidatePasswordFunc: func(username, password string) (types.User, error) {
			if username != "admin" || password != "s3cr3t" {
				return types.User{}, db.ErrNotFound
			}
			return types.User{ID: 1, Username: "admin", Role: types.RoleAdmin}, nil
		},
		CreateSessionFunc: func(userID int) (types.Session, error) {
			return types.Session{ID: "sess-1", UserID: userID, CSRFToken: "csrf-1"}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleSessionCreate(store, validator.New())

	body, _ := json.Marshal(SessionCreateRequest{Username: "admin", Password: "s3cr3t"})
	req := httptest.NewRequest(http.MethodPost, "/a/session", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	cookies := rec.Result().Cookies()
	var gotSid, gotCSRF bool
	for _, c := range cookies {
		if c.Name == config.COOKIE_SESSION && c.Value == "sess-1" {
			gotSid = true
			if !c.HttpOnly {
				t.Errorf("expected the session cookie to be HttpOnly")
			}
		}
		if c.Name == config.COOKIE_CSRF && c.Value == "csrf-1" {
			gotCSRF = true
			if c.HttpOnly {
				t.Errorf("expected the csrf cookie to NOT be HttpOnly (JS needs to read it)")
			}
		}
	}
	if !gotSid || !gotCSRF {
		t.Errorf("expected both sid and csrf cookies to be set, got %+v", cookies)
	}
}

func TestHandleSessionCreateRejectsInvalidCredentials(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		ValidatePasswordFunc: func(username, password string) (types.User, error) {
			return types.User{}, db.ErrNotFound
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleSessionCreate(store, validator.New())

	body, _ := json.Marshal(SessionCreateRequest{Username: "admin", Password: "wrong"})
	req := httptest.NewRequest(http.MethodPost, "/a/session", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestHandleSessionCreateRejectsMissingFields(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	handler := HandleSessionCreate(store, validator.New())

	body, _ := json.Marshal(SessionCreateRequest{})
	req := httptest.NewRequest(http.MethodPost, "/a/session", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleSessionCreateRejectsMalformedJSON(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	handler := HandleSessionCreate(store, validator.New())

	req := httptest.NewRequest(http.MethodPost, "/a/session", bytes.NewReader([]byte("not-json")))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
