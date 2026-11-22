package device

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func putComment(store *db.DataStore, id, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/devices/"+id+"/comment", strings.NewReader(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	HandleSetComment(store)(rec, req)
	return rec
}

func TestHandleSetCommentStoresMultilineTextAndReturnsDevice(t *testing.T) {
	var saved string
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		UpdateDeviceCommentFunc: func(id int, c string) error {
			if id != 7 {
				t.Errorf("unexpected id %d", id)
			}
			saved = c
			return nil
		},
		GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id, Comment: saved}, nil },
	}}
	rec := putComment(store, "7", `{"comment":"line 1\nline 2"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var d types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if saved != "line 1\nline 2" || d.Comment != saved {
		t.Errorf("comment not stored/returned: saved=%q returned=%q", saved, d.Comment)
	}
}

func TestHandleSetCommentRejections(t *testing.T) {
	notFound := &db.DataStore{Device: &db.TestMockDeviceStore{UpdateDeviceCommentFunc: func(int, string) error { return db.ErrNotFound }}}
	failing := &db.DataStore{Device: &db.TestMockDeviceStore{UpdateDeviceCommentFunc: func(int, string) error { return errStoreFailure }}}
	ok := &db.DataStore{Device: &db.TestMockDeviceStore{}}
	tooLong := `{"comment":"` + strings.Repeat("x", MaxCommentLength+1) + `"}`

	for name, c := range map[string]struct {
		store      *db.DataStore
		id, body   string
		wantStatus int
	}{
		"unknown device": {notFound, "9", `{"comment":"x"}`, http.StatusNotFound},
		"store failure":  {failing, "9", `{"comment":"x"}`, http.StatusInternalServerError},
		"bad id":         {ok, "abc", `{"comment":"x"}`, http.StatusBadRequest},
		"bad json":       {ok, "1", `nope`, http.StatusBadRequest},
		"too long":       {ok, "1", tooLong, http.StatusBadRequest},
	} {
		if rec := putComment(c.store, c.id, c.body); rec.Code != c.wantStatus {
			t.Errorf("%s: expected %d, got %d", name, c.wantStatus, rec.Code)
		}
	}
}

func TestHandleSetCommentCountsCharactersNotBytes(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}}
	body := `{"comment":"` + strings.Repeat("ä", MaxCommentLength) + `"}`
	if rec := putComment(store, "1", body); rec.Code != http.StatusOK {
		t.Fatalf("a comment of exactly the maximum characters must be accepted, got %d", rec.Code)
	}
}
