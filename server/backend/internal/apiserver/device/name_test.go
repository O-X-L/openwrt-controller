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

func putName(store *db.DataStore, id, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/devices/"+id+"/name", strings.NewReader(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	HandleSetName(store)(rec, req)
	return rec
}

func TestHandleSetNameTrimsAndReturnsDevice(t *testing.T) {
	var saved string
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		UpdateDeviceNameFunc: func(id int, name string) error {
			if id != 7 {
				t.Errorf("unexpected id %d", id)
			}
			saved = name
			return nil
		},
		GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id, Name: saved}, nil },
	}}
	rec := putName(store, "7", `{"name":"  ap-office-1  "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var d types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if saved != "ap-office-1" || d.Name != saved {
		t.Errorf("name not stored/returned: saved=%q returned=%q", saved, d.Name)
	}
}

func TestHandleSetNameRejections(t *testing.T) {
	notFound := &db.DataStore{Device: &db.TestMockDeviceStore{UpdateDeviceNameFunc: func(int, string) error { return db.ErrNotFound }}}
	failing := &db.DataStore{Device: &db.TestMockDeviceStore{UpdateDeviceNameFunc: func(int, string) error { return errStoreFailure }}}
	ok := &db.DataStore{Device: &db.TestMockDeviceStore{}}
	tooLong := `{"name":"` + strings.Repeat("x", MaxNameLength+1) + `"}`

	for name, c := range map[string]struct {
		store      *db.DataStore
		id, body   string
		wantStatus int
	}{
		"unknown device": {notFound, "9", `{"name":"x"}`, http.StatusNotFound},
		"store failure":  {failing, "9", `{"name":"x"}`, http.StatusInternalServerError},
		"bad id":         {ok, "abc", `{"name":"x"}`, http.StatusBadRequest},
		"bad json":       {ok, "1", `nope`, http.StatusBadRequest},
		"empty name":     {ok, "1", `{"name":""}`, http.StatusBadRequest},
		"blank name":     {ok, "1", `{"name":"   "}`, http.StatusBadRequest},
		"too long":       {ok, "1", tooLong, http.StatusBadRequest},
	} {
		if rec := putName(c.store, c.id, c.body); rec.Code != c.wantStatus {
			t.Errorf("%s: expected %d, got %d", name, c.wantStatus, rec.Code)
		}
	}
}

func TestHandleSetNameCountsCharactersNotBytes(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}}
	body := `{"name":"` + strings.Repeat("ä", MaxNameLength) + `"}`
	if rec := putName(store, "1", body); rec.Code != http.StatusOK {
		t.Fatalf("a name of exactly the maximum characters must be accepted, got %d", rec.Code)
	}
}
