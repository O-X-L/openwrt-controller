package task

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/httputil"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

// TaskListItem is HandleListByDevice's per-task response shape - a trimmed
// view of types.Task for a device's task-history table, dropping fields that
// view has no use for: TaskID (only needed to poll GET /api/tasks/{task_id}
// right after a fresh dispatch - the POST response still returns it in full),
// DeviceID (implied by which device's list this is), PayloadJSON (Kind/
// MonitorType already say what a task *is*), and CreatedAt (UpdatedAt already
// reflects a task still in flight; the two are otherwise the same instant for
// anything finished). ID doubles as the paging cursor.
type TaskListItem struct {
	ID          int    `json:"id"`
	Kind        string `json:"kind"`
	MonitorType string `json:"monitor_type,omitempty"`
	Category    string `json:"category"`
	// Command is what an ad-hoc generic task ran ("reboot"), so the history can
	// say more than "generic"; empty for config updates and scheduled monitoring
	// tasks.
	Command   string    `json:"command,omitempty"`
	Status    string    `json:"status"`
	Events    string    `json:"events"`
	UpdatedAt time.Time `json:"updated_at"`
}

const maxCommandLength = 120

// commandOf is the command line of an ad-hoc generic task, cut to a length a
// table cell can hold - the full payload stays behind GET /api/tasks/{id}.
func commandOf(t types.Task) string {
	// A package upgrade is its own kind - show "package-upgrade: <pkg>", the
	// package recovered from the task command (no dead package field is shipped
	// to the device).
	if t.Kind == config.TASK_KIND_PACKAGE_UPGRADE {
		var p struct {
			Task string `json:"task"`
		}
		if json.Unmarshal([]byte(t.PayloadJSON), &p) == nil {
			if pkg := tasks_mgmt.PackageUpgradeLabel(p.Task); pkg != "" {
				return tasks_mgmt.TASK_LABEL_PACKAGE_UPGRADE + ": " + pkg
			}
		}
		return tasks_mgmt.TASK_LABEL_PACKAGE_UPGRADE
	}
	if t.Kind != config.TASK_KIND_GENERIC || t.MonitorType != "" {
		return ""
	}
	var payload struct {
		Task string `json:"task"`
	}
	if json.Unmarshal([]byte(t.PayloadJSON), &payload) != nil {
		return ""
	}
	// A reboot is dispatched as `reboot && sleep 30` (the sleep keeps the shell
	// alive until the reboot kills it) - show just "reboot".
	if payload.Task == tasks_mgmt.TASK_COMMAND_REBOOT {
		return tasks_mgmt.TASK_LABEL_REBOOT
	}
	if runes := []rune(payload.Task); len(runes) > maxCommandLength {
		return string(runes[:maxCommandLength]) + "…"
	}
	return payload.Task
}

func toTaskListItem(t types.Task) TaskListItem {
	return TaskListItem{
		ID:          t.ID,
		Kind:        t.Kind,
		MonitorType: t.MonitorType,
		Category:    t.Category(),
		Command:     commandOf(t),
		Status:      t.Status,
		Events:      t.EventsJSON,
		UpdatedAt:   t.UpdatedAt,
	}
}

const (
	defaultTaskPageSize = 50
	maxTaskPageSize     = 200
	maxTaskFilterValues = 50 // per list filter - a browser never sends more than there are types/statuses
)

// TaskListResponse is one page of a device's task history, newest first.
type TaskListResponse struct {
	Tasks []TaskListItem `json:"tasks"`
	// Total counts every task matching the filters, however many pages that is.
	Total int64 `json:"total"`
	// HasMore says older matching tasks exist; NextBefore is the cursor to fetch
	// them (?before=): the id of this page's last task.
	HasMore    bool `json:"has_more"`
	NextBefore int  `json:"next_before,omitempty"`
	// Types are the task types the device has within the requested category
	// (what a "type" filter can offer), whatever the other filters say.
	Types []string `json:"types"`
	// CategoryTotals is the size of each category for this device ("monitoring",
	// "management"), whatever else is filtered - the WebUI tab counts.
	CategoryTotals map[string]int64 `json:"category_totals"`
}

// splitList reads a comma-separated query value (and repeated parameters)
// into a de-duplicated list, dropping blanks.
func splitList(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part != "" && !seen[part] {
				seen[part] = true
				out = append(out, part)
			}
		}
	}
	return out
}

// parseTaskListFilter reads and validates GET /api/devices/{id}/tasks' query:
// limit (default 50, at most 200), before (the keyset cursor), category
// (monitoring | management), type, status (comma-separated lists) and q (search
// words). Returns an error message for the 400 response.
func parseTaskListFilter(r *http.Request) (types.TaskListFilter, string) {
	q := r.URL.Query()
	f := types.TaskListFilter{Limit: defaultTaskPageSize}

	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return f, "Invalid limit"
		}
		f.Limit = min(n, maxTaskPageSize)
	}
	if raw := q.Get("before"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return f, "Invalid before"
		}
		f.BeforeID = n
	}
	switch c := q.Get("category"); c {
	case "", types.TaskCategoryMonitoring, types.TaskCategoryManagement:
		f.Category = c
	default:
		return f, "Invalid category (expected monitoring or management)"
	}
	f.Types = splitList(q["type"])
	f.Statuses = splitList(q["status"])
	if len(f.Types) > maxTaskFilterValues || len(f.Statuses) > maxTaskFilterValues {
		return f, "Too many type/status values"
	}
	f.Query = strings.TrimSpace(q.Get("q"))
	if len(f.Query) > 100 {
		return f, "Search too long"
	}
	return f, ""
}

// HandleListByDevice returns one page of a device's task history, newest first
// - 50 tasks by default, older ones via ?before=<next_before>, narrowed by
// ?category= / ?type= / ?status= / ?q= (see parseTaskListFilter). Filtering
// happens here, not in the browser, so a page is always a page of matches and
// Total counts all of them.
func HandleListByDevice(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		filter, problem := parseTaskListFilter(r)
		if problem != "" {
			http.Error(w, problem, http.StatusBadRequest)
			return
		}

		page, err := store.Task.ListTasksByDevicePage(deviceID, filter)
		if err != nil {
			slog.Error("failed to list tasks for device", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to list tasks", http.StatusInternalServerError)
			return
		}

		resp := TaskListResponse{
			Tasks:   make([]TaskListItem, len(page.Tasks)),
			Total:   page.Total,
			HasMore: page.HasMore,
			Types:   page.Types,

			CategoryTotals: page.CategoryTotals,
		}
		if resp.CategoryTotals == nil {
			resp.CategoryTotals = map[string]int64{types.TaskCategoryMonitoring: 0, types.TaskCategoryManagement: 0}
		}
		if resp.Types == nil {
			resp.Types = []string{}
		}
		for i, t := range page.Tasks {
			resp.Tasks[i] = toTaskListItem(t)
		}
		if page.HasMore && len(page.Tasks) > 0 {
			resp.NextBefore = page.Tasks[len(page.Tasks)-1].ID
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}
