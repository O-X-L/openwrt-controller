package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"controller/internal/config"
	"controller/internal/db"
)

func TestHandleSessionDeleteClearsCookiesAndDeletesSession(t *testing.T) {
	var deletedID string
	mockAuth := &db.TestMockAuthStore{
		DeleteSessionFunc: func(id string) error {
			deletedID = id
			return nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleSessionDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/a/session", nil)
	req.AddCookie(&http.Cookie{Name: config.COOKIE_SESSION, Value: "sess-1"})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if deletedID != "sess-1" {
		t.Errorf("expected the session cookie's value to be deleted, got %q", deletedID)
	}

	cleared := map[string]bool{}
	for _, c := range rec.Result().Cookies() {
		if c.Name == config.COOKIE_SESSION || c.Name == config.COOKIE_CSRF {
			if c.Value == "" && c.Expires.Before(time.Now()) {
				cleared[c.Name] = true
			}
		}
	}
	if !cleared[config.COOKIE_SESSION] || !cleared[config.COOKIE_CSRF] {
		t.Errorf("expected both cookies to be cleared with an expiry in the past, got %+v", rec.Result().Cookies())
	}
}

func TestHandleSessionDeleteIsIdempotentWithNoCookie(t *testing.T) {
	called := false
	mockAuth := &db.TestMockAuthStore{
		DeleteSessionFunc: func(id string) error {
			called = true
			return nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleSessionDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/a/session", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 even with no session cookie, got %d", rec.Code)
	}
	if called {
		t.Errorf("expected DeleteSession not to be called with no session cookie present")
	}
}
