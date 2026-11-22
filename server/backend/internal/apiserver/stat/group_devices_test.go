package stat

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/types"
)

func groupDevicesRequest(id string) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/"+id+"/devices", nil)
	req.SetPathValue("id", id)
	return httptest.NewRecorder(), req
}

func TestHandleGetGroupDevicesRejectsBadInput(t *testing.T) {
	rec, req := groupDevicesRequest("abc")
	HandleGetGroupDevices(&db.DataStore{})(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}

	missing := &db.DataStore{Group: &db.TestMockGroupStore{
		GetGroupByIDFunc: func(int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
	}}
	rec, req = groupDevicesRequest("99")
	HandleGetGroupDevices(missing)(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetGroupDevicesReturnsEveryMemberWithItsLatestValues(t *testing.T) {
	model := "OWRT-Controller Test AP (DSA, 1 NIC)"
	recorded := time.Now().UTC().Truncate(time.Second)
	hb := recorded.Add(-5 * time.Second)

	var askedGroups []int
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			// the group and a sub-group
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id, id + 1}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(ids []int) ([]types.Device, error) {
				askedGroups = ids
				return []types.Device{
					{ID: 2, Name: "zeta", GroupID: 3, CPUCores: 4, Online: true, LastHeartbeatAt: &hb, Model: &model},
					{ID: 1, Name: "Alpha", GroupID: 2},
				}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetLastStatsForDevicesFunc: func(ids []int, task string) ([]types.Stat, error) {
				// only device 2 has reported, and only cpu-load and ram-usage
				switch task {
				case monitor.TypeCPULoad:
					return []types.Stat{{DeviceID: 2, MonitorType: task, ValueJSON: `{"load1":1,"load5":2,"load15":3}`, RecordedAt: recorded}}, nil
				case monitor.TypeRAMUsage:
					return []types.Stat{{DeviceID: 2, MonitorType: task, ValueJSON: `{"used_percent":41.5}`, RecordedAt: recorded}}, nil
				}
				return []types.Stat{}, nil
			},
		},
	}

	rec, req := groupDevicesRequest("2")
	HandleGetGroupDevices(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(askedGroups) != 2 {
		t.Errorf("devices of the group and its sub-groups are listed, got groups %v", askedGroups)
	}

	var resp struct {
		GroupID int `json:"group_id"`
		Devices []struct {
			ID       int        `json:"id"`
			Name     string     `json:"name"`
			GroupID  int        `json:"group_id"`
			Online   bool       `json:"online"`
			CPUCores int        `json:"cpu_cores"`
			Model    *string    `json:"model"`
			LastHB   *time.Time `json:"last_heartbeat_at"`
			Stats    map[string]struct {
				RecordedAt time.Time          `json:"recorded_at"`
				Value      map[string]float64 `json:"value"`
			} `json:"stats"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if resp.GroupID != 2 || len(resp.Devices) != 2 {
		t.Fatalf("expected both devices, got %+v", resp)
	}
	if resp.Devices[0].Name != "Alpha" || resp.Devices[1].Name != "zeta" {
		t.Errorf("devices are sorted by name, case-insensitively, got %q then %q", resp.Devices[0].Name, resp.Devices[1].Name)
	}

	alpha, zeta := resp.Devices[0], resp.Devices[1]
	if alpha.Stats == nil || len(alpha.Stats) != 0 {
		t.Errorf("a device that has not reported has an empty stats object (never null), got %#v", alpha.Stats)
	}
	if !zeta.Online || zeta.CPUCores != 4 || zeta.GroupID != 3 || zeta.Model == nil || zeta.LastHB == nil {
		t.Errorf("the device's own fields are passed along, got %+v", zeta)
	}
	if v := zeta.Stats[monitor.TypeCPULoad]; v.Value["load5"] != 2 || !v.RecordedAt.Equal(recorded) {
		t.Errorf("cpu-load value and time expected, got %+v", v)
	}
	if v := zeta.Stats[monitor.TypeRAMUsage]; v.Value["used_percent"] != 41.5 {
		t.Errorf("ram-usage value expected, got %+v", v)
	}
	if _, ok := zeta.Stats[monitor.TypeDiskUsageMain]; ok {
		t.Errorf("a type the device has not reported has no entry")
	}
}

func TestHandleGetGroupDevicesAnEmptyGroupIsAnEmptyList(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id}, nil },
		},
		Device: &db.TestMockDeviceStore{ListDevicesByGroupsFunc: func([]int) ([]types.Device, error) { return nil, nil }},
		Stat: &db.TestMockStatStore{
			GetLastStatsForDevicesFunc: func([]int, string) ([]types.Stat, error) { return []types.Stat{}, nil },
		},
	}
	rec, req := groupDevicesRequest("1")
	HandleGetGroupDevices(store)(rec, req)
	if rec.Code != http.StatusOK || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("expected 200 with JSON, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Devices []any `json:"devices"`
	}
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Devices == nil || len(resp.Devices) != 0 {
		t.Errorf("the devices must be an empty list, not null, got %s", rec.Body.String())
	}
}

func TestHandleGetGroupDevicesStoreFailuresReturn500(t *testing.T) {
	healthy := func() *db.DataStore {
		return &db.DataStore{
			Group: &db.TestMockGroupStore{
				GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
				ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id}, nil },
			},
			Device: &db.TestMockDeviceStore{ListDevicesByGroupsFunc: func([]int) ([]types.Device, error) { return []types.Device{{ID: 1}}, nil }},
			Stat: &db.TestMockStatStore{
				GetLastStatsForDevicesFunc: func([]int, string) ([]types.Stat, error) { return []types.Stat{}, nil },
			},
		}
	}
	boom := errors.New("boom")

	cases := map[string]func(*db.DataStore){
		"group lookup": func(s *db.DataStore) {
			s.Group.(*db.TestMockGroupStore).GetGroupByIDFunc = func(int) (types.Group, error) { return types.Group{}, boom }
		},
		"sub-group listing": func(s *db.DataStore) {
			s.Group.(*db.TestMockGroupStore).ListDescendantGroupIDsFunc = func(int) ([]int, error) { return nil, boom }
		},
		"device listing": func(s *db.DataStore) {
			s.Device.(*db.TestMockDeviceStore).ListDevicesByGroupsFunc = func([]int) ([]types.Device, error) { return nil, boom }
		},
		"stats": func(s *db.DataStore) {
			s.Stat.(*db.TestMockStatStore).GetLastStatsForDevicesFunc = func([]int, string) ([]types.Stat, error) { return nil, boom }
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			store := healthy()
			breakIt(store)
			rec, req := groupDevicesRequest("1")
			HandleGetGroupDevices(store)(rec, req)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("expected 500, got %d", rec.Code)
			}
		})
	}
}
