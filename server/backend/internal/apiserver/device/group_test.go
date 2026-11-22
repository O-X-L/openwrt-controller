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

func putGroup(store *db.DataStore, id, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/devices/"+id+"/group", strings.NewReader(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	HandleSetGroup(store)(rec, req)
	return rec
}

func TestHandleSetGroupMovesDeviceAndReturnsIt(t *testing.T) {
	groupID := 1
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			UpdateDeviceGroupFunc: func(id, gid int) error {
				if id != 7 {
					t.Errorf("unexpected id %d", id)
				}
				groupID = gid
				return nil
			},
			GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id, GroupID: groupID}, nil },
		},
		Group: &db.TestMockGroupStore{GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil }},
	}
	rec := putGroup(store, "7", `{"group_id":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var d types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if groupID != 3 || d.GroupID != 3 {
		t.Errorf("group not stored/returned: stored=%d returned=%d", groupID, d.GroupID)
	}
}

func TestHandleSetGroupRejections(t *testing.T) {
	groupOK := &db.TestMockGroupStore{GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil }}
	groupMissing := &db.TestMockGroupStore{GetGroupByIDFunc: func(int) (types.Group, error) { return types.Group{}, db.ErrNotFound }}
	groupFailing := &db.TestMockGroupStore{GetGroupByIDFunc: func(int) (types.Group, error) { return types.Group{}, errStoreFailure }}
	moved := false
	device := &db.TestMockDeviceStore{UpdateDeviceGroupFunc: func(int, int) error { moved = true; return nil }}
	notFound := &db.TestMockDeviceStore{UpdateDeviceGroupFunc: func(int, int) error { return db.ErrNotFound }}
	failing := &db.TestMockDeviceStore{UpdateDeviceGroupFunc: func(int, int) error { return errStoreFailure }}

	for name, c := range map[string]struct {
		store      *db.DataStore
		id, body   string
		wantStatus int
	}{
		"unknown device": {&db.DataStore{Device: notFound, Group: groupOK}, "9", `{"group_id":2}`, http.StatusNotFound},
		"store failure":  {&db.DataStore{Device: failing, Group: groupOK}, "9", `{"group_id":2}`, http.StatusInternalServerError},
		"unknown group":  {&db.DataStore{Device: device, Group: groupMissing}, "1", `{"group_id":2}`, http.StatusBadRequest},
		"group failure":  {&db.DataStore{Device: device, Group: groupFailing}, "1", `{"group_id":2}`, http.StatusInternalServerError},
		"missing group":  {&db.DataStore{Device: device, Group: groupOK}, "1", `{}`, http.StatusBadRequest},
		"bad id":         {&db.DataStore{Device: device, Group: groupOK}, "abc", `{"group_id":2}`, http.StatusBadRequest},
		"bad json":       {&db.DataStore{Device: device, Group: groupOK}, "1", `nope`, http.StatusBadRequest},
	} {
		if rec := putGroup(c.store, c.id, c.body); rec.Code != c.wantStatus {
			t.Errorf("%s: expected %d, got %d", name, c.wantStatus, rec.Code)
		}
	}
	if moved {
		t.Error("a rejected request must not move the device")
	}
}
