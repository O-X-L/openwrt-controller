package task

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

func listRequest(deviceID, query string) (*httptest.ResponseRecorder, *http.Request) {
	url := "/api/devices/" + deviceID + "/tasks"
	if query != "" {
		url += "?" + query
	}
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.SetPathValue("id", deviceID)
	return httptest.NewRecorder(), req
}

// capturing records the filter the handler passed to the store.
func capturing(got *types.TaskListFilter, page types.TaskPage) *db.DataStore {
	return &db.DataStore{Task: &db.TestMockTaskStore{
		ListTasksByDevicePageFunc: func(deviceID int, f types.TaskListFilter) (types.TaskPage, error) {
			*got = f
			return page, nil
		},
	}}
}

func TestHandleListByDeviceReturnsAPageWithItsTotals(t *testing.T) {
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		ListTasksByDevicePageFunc: func(deviceID int, f types.TaskListFilter) (types.TaskPage, error) {
			if deviceID != 5 {
				t.Errorf("unexpected deviceID: %d", deviceID)
			}
			return types.TaskPage{
				Tasks: []types.Task{
					{ID: 9, TaskID: "t9", DeviceID: 5, Kind: "generic", MonitorType: "cpu-load", PayloadJSON: `{"task":"cat /proc/loadavg"}`, Status: "finished", EventsJSON: "[]"},
					{ID: 7, TaskID: "t7", DeviceID: 5, Kind: "config", PayloadJSON: `{"files":{}}`, Status: "queued", EventsJSON: "[]"},
				},
				Total: 120, HasMore: true, Types: []string{"config", "cpu-load"},
				CategoryTotals: map[string]int64{"monitoring": 100, "management": 20},
			}, nil
		},
	}}

	rec, req := listRequest("5", "")
	HandleListByDevice(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp TaskListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(resp.Tasks) != 2 || resp.Tasks[0].MonitorType != "cpu-load" || resp.Tasks[0].Status != "finished" {
		t.Errorf("unexpected tasks: %+v", resp.Tasks)
	}
	if resp.Tasks[0].Category != "monitoring" || resp.Tasks[1].Category != "management" {
		t.Errorf("every task carries its category (a monitor type = monitoring, else management), got %q / %q", resp.Tasks[0].Category, resp.Tasks[1].Category)
	}
	if resp.Total != 120 || !resp.HasMore {
		t.Errorf("expected total 120 with more to come, got %d / %v", resp.Total, resp.HasMore)
	}
	if resp.NextBefore != 7 {
		t.Errorf("the cursor of the next page is the last task's id (7), got %d", resp.NextBefore)
	}
	if len(resp.Types) != 2 || resp.CategoryTotals["monitoring"] != 100 || resp.CategoryTotals["management"] != 20 {
		t.Errorf("types and category totals are passed on, got %v / %v", resp.Types, resp.CategoryTotals)
	}
}

func TestHandleListByDeviceLastPageHasNoCursor(t *testing.T) {
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{Tasks: []types.Task{{ID: 3, Kind: "config", Status: "finished"}}, Total: 1})
	rec, req := listRequest("5", "")
	HandleListByDevice(store)(rec, req)

	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if raw["has_more"] != false {
		t.Errorf("has_more must be false, got %v", raw["has_more"])
	}
	if _, present := raw["next_before"]; present {
		t.Errorf("there is no cursor when there is no older page, got %v", raw["next_before"])
	}
}

func TestHandleListByDeviceEmptyListsAreArraysNotNull(t *testing.T) {
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{}) // a store that returns nothing at all
	rec, req := listRequest("5", "")
	HandleListByDevice(store)(rec, req)

	var raw map[string]any
	json.Unmarshal(rec.Body.Bytes(), &raw)
	if tasks, ok := raw["tasks"].([]any); !ok || len(tasks) != 0 {
		t.Errorf("tasks must be [], got %v", raw["tasks"])
	}
	if types_, ok := raw["types"].([]any); !ok || len(types_) != 0 {
		t.Errorf("types must be [], got %v", raw["types"])
	}
	totals, ok := raw["category_totals"].(map[string]any)
	if !ok || totals["monitoring"] != float64(0) || totals["management"] != float64(0) {
		t.Errorf("both category totals must be there and zero, got %v", raw["category_totals"])
	}
}

// TestHandleListByDeviceOmitsUnnecessaryFields guards the actual trim: the
// list items must never carry task_id/device_id/payload/created_at -
// this endpoint is a table view, not a per-task detail lookup (that's
// GET /api/tasks/{task_id}, which still returns every field).
func TestHandleListByDeviceOmitsUnnecessaryFields(t *testing.T) {
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{Tasks: []types.Task{{
		ID: 1, TaskID: "should-not-appear", DeviceID: 5,
		Kind: "config", PayloadJSON: `{"files":{"/etc/config/x":"should-not-appear-either"}}`,
		Status: "finished", EventsJSON: "[]",
	}}})
	rec, req := listRequest("5", "")
	HandleListByDevice(store)(rec, req)

	var raw struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || len(raw.Tasks) != 1 {
		t.Fatalf("failed to decode response: %v (%s)", err, rec.Body.String())
	}
	for _, forbidden := range []string{"task_id", "device_id", "payload", "created_at"} {
		if _, present := raw.Tasks[0][forbidden]; present {
			t.Errorf("expected %q to be omitted from the list response, got %+v", forbidden, raw.Tasks[0])
		}
	}
}

func TestHandleListByDeviceDefaultsToFiftyAndReadsTheFilters(t *testing.T) {
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{})
	rec, req := listRequest("5", "")
	HandleListByDevice(store)(rec, req)
	if f.Limit != 50 || f.BeforeID != 0 || f.Category != "" || len(f.Types) != 0 || len(f.Statuses) != 0 || f.Query != "" {
		t.Errorf("without parameters: 50 newest tasks, no filter, got %+v", f)
	}

	rec, req = listRequest("5", "limit=20&before=123&category=management&type=config,cpu-load&type=mac-address&status=failed,failed_rolled_back&q=%20Roll%20back%20")
	HandleListByDevice(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if f.Limit != 20 || f.BeforeID != 123 || f.Category != "management" || f.Query != "Roll back" {
		t.Errorf("scalar filters not read: %+v", f)
	}
	if len(f.Types) != 3 || f.Types[0] != "config" || f.Types[1] != "cpu-load" || f.Types[2] != "mac-address" {
		t.Errorf("type takes a comma list and may repeat, got %v", f.Types)
	}
	if len(f.Statuses) != 2 || f.Statuses[1] != "failed_rolled_back" {
		t.Errorf("status takes a comma list, got %v", f.Statuses)
	}
}

func TestHandleListByDeviceCapsThePageSize(t *testing.T) {
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{})
	rec, req := listRequest("5", "limit=100000")
	HandleListByDevice(store)(rec, req)
	if rec.Code != http.StatusOK || f.Limit != 200 {
		t.Errorf("a huge limit is capped at 200, got status %d, limit %d", rec.Code, f.Limit)
	}
}

func TestHandleListByDeviceDropsBlankAndDuplicateFilterValues(t *testing.T) {
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{})
	rec, req := listRequest("5", "type=,config,,config,%20config&status=%20&q=%20%20")
	HandleListByDevice(store)(rec, req)
	if len(f.Types) != 1 || f.Types[0] != "config" || len(f.Statuses) != 0 || f.Query != "" {
		t.Errorf("blank and repeated values do not filter, got %+v", f)
	}
}

func TestHandleListByDeviceRejectsBadParameters(t *testing.T) {
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{})
	for name, query := range map[string]string{
		"limit zero":        "limit=0",
		"limit negative":    "limit=-5",
		"limit text":        "limit=many",
		"before zero":       "before=0",
		"before text":       "before=x",
		"unknown category":  "category=everything",
		"too many types":    "type=" + manyValues(60),
		"too many statuses": "status=" + manyValues(60),
		"search too long":   "q=" + manyChars(101),
	} {
		t.Run(name, func(t *testing.T) {
			f = types.TaskListFilter{Limit: -1}
			rec, req := listRequest("5", query)
			HandleListByDevice(store)(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d", rec.Code)
			}
			if f.Limit != -1 {
				t.Errorf("the store must not be queried for a bad request")
			}
		})
	}
}

func manyValues(n int) string {
	out := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			out += ","
		}
		out += "v" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	return out
}

func manyChars(n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = 'x'
	}
	return string(out)
}

func TestHandleListByDeviceAcceptsEveryCategoryValue(t *testing.T) {
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{})
	for _, c := range []string{"monitoring", "management", ""} {
		rec, req := listRequest("5", "category="+c)
		HandleListByDevice(store)(rec, req)
		if rec.Code != http.StatusOK || f.Category != c {
			t.Errorf("category %q: expected 200 and passed on, got %d / %q", c, rec.Code, f.Category)
		}
	}
}

func TestHandleListByDeviceInvalidID(t *testing.T) {
	store := &db.DataStore{Task: &db.TestMockTaskStore{}}
	rec, req := listRequest("abc", "")
	HandleListByDevice(store)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleListByDeviceStoreFailureReturns500(t *testing.T) {
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		ListTasksByDevicePageFunc: func(int, types.TaskListFilter) (types.TaskPage, error) {
			return types.TaskPage{}, errors.New("boom")
		},
	}}
	rec, req := listRequest("5", "")
	HandleListByDevice(store)(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestHandleListByDeviceShowsTheCommandOfAdHocGenericTasksOnly(t *testing.T) {
	long := ""
	for i := 0; i < 200; i++ {
		long += "x"
	}
	var f types.TaskListFilter
	store := capturing(&f, types.TaskPage{Tasks: []types.Task{
		{ID: 6, Kind: "generic", PayloadJSON: `{"id":"a","task":"reboot","triggers":["start","end"],"persist":true}`, Status: "finished"},
		{ID: 5, Kind: "generic", MonitorType: "cpu-load", PayloadJSON: `{"task":"cat /proc/loadavg"}`, Status: "finished"},
		{ID: 4, Kind: "config", PayloadJSON: `{"files":{},"task":"not a command"}`, Status: "finished"},
		{ID: 3, Kind: "generic", PayloadJSON: `not json`, Status: "finished"},
		{ID: 2, Kind: "generic", PayloadJSON: `{"task":"` + long + `"}`, Status: "finished"},
		{ID: 1, Kind: "generic", PayloadJSON: `{"task":"` + tasks_mgmt.TASK_COMMAND_REBOOT + `"}`, Status: "finished"},
	}})
	rec, req := listRequest("5", "")
	HandleListByDevice(store)(rec, req)

	var resp TaskListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if got := resp.Tasks[0].Command; got != "reboot" {
		t.Errorf("an ad-hoc generic task shows its command, got %q", got)
	}
	for i, name := range map[int]string{1: "a monitoring task", 2: "a config update", 3: "an unreadable payload"} {
		if resp.Tasks[i].Command != "" {
			t.Errorf("%s has no command to show, got %q", name, resp.Tasks[i].Command)
		}
	}
	if got := []rune(resp.Tasks[4].Command); len(got) != 121 || got[120] != '…' {
		t.Errorf("a long command is cut to 120 characters plus an ellipsis, got %d characters", len(got))
	}
	if got := resp.Tasks[5].Command; got != tasks_mgmt.TASK_LABEL_REBOOT {
		t.Errorf("a reboot task shows just 'reboot', got %q", got)
	}
}

func TestCommandOfPackageUpgrade(t *testing.T) {
	agentCmd := tasks_mgmt.PackageUpgradeCommandAgentUpgrade()
	cases := []struct {
		payload string
		want    string
	}{
		{`{"task":"` + agentCmd + `"}`, tasks_mgmt.TASK_LABEL_PACKAGE_UPGRADE + ": " + tasks_mgmt.PACKAGE_CONTROLLER_AGENT},
		{`{"task":"` + tasks_mgmt.PackageUpgradeCommand("some-lib") + `"}`, tasks_mgmt.TASK_LABEL_PACKAGE_UPGRADE + ": some-lib"},
		{`{"task":"echo hi"}`, tasks_mgmt.TASK_LABEL_PACKAGE_UPGRADE},
		{`not json`, tasks_mgmt.TASK_LABEL_PACKAGE_UPGRADE},
	}
	for _, c := range cases {
		got := commandOf(types.Task{Kind: "package_upgrade", PayloadJSON: c.payload})
		if got != c.want {
			t.Errorf("commandOf(%q) = %q, want %q", c.payload, got, c.want)
		}
	}
}
