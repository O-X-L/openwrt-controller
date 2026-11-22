//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

type taskListResponse struct {
	Tasks []struct {
		ID          int    `json:"id"`
		Kind        string `json:"kind"`
		MonitorType string `json:"monitor_type"`
		Category    string `json:"category"`
		Status      string `json:"status"`
		Command     string `json:"command"`
	} `json:"tasks"`
	Total          int64            `json:"total"`
	HasMore        bool             `json:"has_more"`
	NextBefore     int              `json:"next_before"`
	Types          []string         `json:"types"`
	CategoryTotals map[string]int64 `json:"category_totals"`
}

func getTaskList(t *testing.T, apiURL string, deviceID int, query string) taskListResponse {
	t.Helper()
	resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/devices/%d/tasks?%s", apiURL, deviceID, query), nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for ?%s, got %d", query, resp.StatusCode)
	}
	var out taskListResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("failed to decode the task list: %v", err)
	}
	return out
}

// walkTasks follows the cursor page by page and returns every task id it saw, in order.
func walkTasks(t *testing.T, apiURL string, deviceID int, query string) []int {
	t.Helper()
	var seen []int
	before := 0
	for pages := 0; ; pages++ {
		if pages > 50 {
			t.Fatalf("paging ?%s does not terminate", query)
		}
		q := query
		if before > 0 {
			q += fmt.Sprintf("&before=%d", before)
		}
		page := getTaskList(t, apiURL, deviceID, q)
		for _, task := range page.Tasks {
			seen = append(seen, task.ID)
		}
		if !page.HasMore {
			if page.NextBefore != 0 {
				t.Errorf("the last page has no cursor, got %d", page.NextBefore)
			}
			return seen
		}
		if page.NextBefore != page.Tasks[len(page.Tasks)-1].ID {
			t.Fatalf("the cursor is the last task's id: %d vs %d", page.NextBefore, page.Tasks[len(page.Tasks)-1].ID)
		}
		before = page.NextBefore
	}
}

func strictlyDescending(ids []int) bool {
	for i := 1; i < len(ids); i++ {
		if ids[i-1] <= ids[i] {
			return false
		}
	}
	return true
}

// TestEndToEndDeviceTaskListPaginatesAndFilters runs the whole list against the real
// DB (both drivers - the LIKE escaping and the grouped count are the parts that could
// differ between them): pages of 50 by cursor, the monitoring / management tabs, and
// type / status / search filters that stay correct however many pages they span.
func TestEndToEndDeviceTaskListPaginatesAndFilters(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, store, _, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, _, _ := createDevice(t, apiURL, "it-router-tasks")
			otherID, _, _ := createDevice(t, apiURL, "it-router-tasks-other")

			add := func(dev int, kind, monitorType string, n int) {
				for i := 0; i < n; i++ {
					if _, err := store.Task.AddTask(fmt.Sprintf("%d-%s-%s-%d", dev, kind, monitorType, i), dev, kind, "{}", monitorType); err != nil {
						t.Fatalf("setup: %v", err)
					}
				}
			}
			add(deviceID, "config", "", 30)
			add(deviceID, "generic", "", 25)
			add(deviceID, "generic", "cpu-load", 40)
			add(deviceID, "generic", "mac-address", 30)
			add(otherID, "generic", "cpu-load", 9)

			// the first page: 50 of 125, the newest first
			first := getTaskList(t, apiURL, deviceID, "")
			if len(first.Tasks) != 50 || first.Total != 125 || !first.HasMore || first.NextBefore == 0 {
				t.Fatalf("default page: expected 50 of 125 with a cursor, got %d of %d (more %v, cursor %d)", len(first.Tasks), first.Total, first.HasMore, first.NextBefore)
			}
			if first.CategoryTotals["monitoring"] != 70 || first.CategoryTotals["management"] != 55 {
				t.Errorf("tab sizes: expected 70 monitoring / 55 management, got %v", first.CategoryTotals)
			}
			if !strictlyDescending([]int{first.Tasks[0].ID, first.Tasks[49].ID}) {
				t.Errorf("newest first")
			}

			// walking the cursor visits every task exactly once
			all := walkTasks(t, apiURL, deviceID, "limit=50")
			if len(all) != 125 || !strictlyDescending(all) {
				t.Errorf("expected all 125 tasks once, newest first; got %d (descending: %v)", len(all), strictlyDescending(all))
			}

			// the tabs
			management := walkTasks(t, apiURL, deviceID, "limit=20&category=management")
			monitoring := walkTasks(t, apiURL, deviceID, "limit=20&category=monitoring")
			if len(management) != 55 || len(monitoring) != 70 {
				t.Errorf("management = config + ad-hoc (55), monitoring = scheduled (70), got %d / %d", len(management), len(monitoring))
			}
			mg := getTaskList(t, apiURL, deviceID, "category=management")
			if fmt.Sprint(mg.Types) != "[config generic]" {
				t.Errorf("the type list follows the tab, got %v", mg.Types)
			}
			for _, task := range mg.Tasks {
				if task.Category != "management" || task.MonitorType != "" {
					t.Errorf("a management task carries no monitor type, got %+v", task)
				}
			}
			mn := getTaskList(t, apiURL, deviceID, "category=monitoring")
			if fmt.Sprint(mn.Types) != "[cpu-load mac-address]" {
				t.Errorf("the type list follows the tab, got %v", mn.Types)
			}

			// filters still fill whole pages and count all matches
			cfg := getTaskList(t, apiURL, deviceID, "limit=10&type=config")
			if len(cfg.Tasks) != 10 || cfg.Total != 30 || !cfg.HasMore {
				t.Errorf("type=config: expected a full page of 10 out of 30, got %d of %d", len(cfg.Tasks), cfg.Total)
			}
			if got := getTaskList(t, apiURL, deviceID, "type=config,mac-address").Total; got != 60 {
				t.Errorf("a type list ORs its values: expected 60, got %d", got)
			}

			// status filter: fail some config updates
			failedIDs := 0
			for _, task := range getTaskList(t, apiURL, deviceID, "limit=200&type=config").Tasks {
				if task.ID%3 == 0 {
					if err := store.Task.SetTaskStatus(fmt.Sprintf("%d-config--%d", deviceID, task.ID), "failed"); err == nil {
						failedIDs++
					}
				}
			}
			failed := getTaskList(t, apiURL, deviceID, "status=failed,failed_rolled_back")
			for _, task := range failed.Tasks {
				if task.Status != "failed" {
					t.Errorf("the status filter let %q through", task.Status)
				}
			}
			if failed.Total != int64(len(failed.Tasks)) {
				t.Errorf("total matches the tasks on a one-page result: %d vs %d", failed.Total, len(failed.Tasks))
			}

			// search: words, case, and % / _ as plain characters
			for query, want := range map[string]int64{"CPU": 40, "mac": 30, "cpu queued": 40, "cpu mac": 0, "%": 0, "_": 0, "c_u": 0, "-": 70} {
				if got := getTaskList(t, apiURL, deviceID, "q="+url.QueryEscape(query)).Total; got != want {
					t.Errorf("search %q: expected %d, got %d", query, want, got)
				}
			}

			// another device's list is its own
			other := getTaskList(t, apiURL, otherID, "")
			if other.Total != 9 || other.CategoryTotals["monitoring"] != 9 || other.CategoryTotals["management"] != 0 {
				t.Errorf("the other device has its own 9 monitoring tasks, got %d / %v", other.Total, other.CategoryTotals)
			}

			// bad parameters are refused, not guessed at
			for _, bad := range []string{"limit=0", "limit=x", "before=0", "category=all"} {
				resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/devices/%d/tasks?%s", apiURL, deviceID, bad), nil)
				resp.Body.Close()
				if resp.StatusCode != http.StatusBadRequest {
					t.Errorf("?%s: expected 400, got %d", bad, resp.StatusCode)
				}
			}
		})
	}
}
