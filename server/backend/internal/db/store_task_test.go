package db

import (
	"fmt"
	"testing"
	"time"

	"controller/internal/config"
	"controller/internal/types"
)

func newTestTaskStore(t *testing.T) (*DefaultTaskStore, *DefaultDeviceStore) {
	t.Helper()
	d := newTestDB(t)
	return &DefaultTaskStore{DB: d}, &DefaultDeviceStore{DB: d}
}

func TestAddTask(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	task, err := taskStore.AddTask("task-1", e.ID, "generic", `{"id":"task-1"}`, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if task.Status != "queued" || task.TaskID != "task-1" {
		t.Errorf("unexpected task: %+v", task)
	}
}

func TestGetTaskByTaskIDNotFound(t *testing.T) {
	taskStore, _ := newTestTaskStore(t)

	if _, err := taskStore.GetTaskByTaskID("missing"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestListTasksByDevicePageEmpty(t *testing.T) {
	taskStore, _ := newTestTaskStore(t)

	page, err := taskStore.ListTasksByDevicePage(1, types.TaskListFilter{Limit: 50})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if page.Tasks == nil || len(page.Tasks) != 0 || page.Types == nil || len(page.Types) != 0 || page.Total != 0 || page.HasMore {
		t.Errorf("expected an empty page with non-nil slices, got %+v", page)
	}
	if page.CategoryTotals[types.TaskCategoryMonitoring] != 0 || page.CategoryTotals[types.TaskCategoryManagement] != 0 || len(page.CategoryTotals) != 2 {
		t.Errorf("both category totals are present and zero for a device without tasks, got %v", page.CategoryTotals)
	}
}

// pagedDevice gives a device with tasks: 4 config updates, 3 ad-hoc generic tasks and
// 5 scheduled cpu-load / 3 mac-address ones, added in that order (ids ascending).
func pagedDevice(t *testing.T) (*DefaultTaskStore, int) {
	t.Helper()
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	other, err := deviceStore.AddDevice("router-2", "def456", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	add := func(dev int, kind, monitorType string, n int) {
		for i := 0; i < n; i++ {
			if _, err := taskStore.AddTask(fmt.Sprintf("%d-%s-%s-%d", dev, kind, monitorType, i), dev, kind, "{}", monitorType); err != nil {
				t.Fatalf("setup: %v", err)
			}
		}
	}
	add(e.ID, "config", "", 4)
	add(e.ID, "generic", "", 3)
	add(e.ID, "generic", "cpu-load", 5)
	add(e.ID, "generic", "mac-address", 3)
	add(other.ID, "generic", "cpu-load", 7) // another device's tasks never show up
	return taskStore, e.ID
}

func ids(tasks []types.Task) []int {
	out := make([]int, len(tasks))
	for i, t := range tasks {
		out[i] = t.ID
	}
	return out
}

func TestListTasksByDevicePageOrdersNewestFirstAndOnlyThisDevice(t *testing.T) {
	taskStore, dev := pagedDevice(t)
	page, err := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Limit: 100})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(page.Tasks) != 15 || page.Total != 15 || page.HasMore {
		t.Fatalf("expected the device's 15 tasks in one page, got %d (total %d, more %v)", len(page.Tasks), page.Total, page.HasMore)
	}
	for i := 1; i < len(page.Tasks); i++ {
		if page.Tasks[i-1].ID <= page.Tasks[i].ID {
			t.Fatalf("expected descending ids, got %v", ids(page.Tasks))
		}
	}
	for _, task := range page.Tasks {
		if task.DeviceID != dev {
			t.Errorf("another device's task %d leaked into the list", task.ID)
		}
	}
}

func TestListTasksByDevicePageWalksEveryTaskExactlyOnce(t *testing.T) {
	taskStore, dev := pagedDevice(t)

	var seen []int
	before := 0
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatalf("paging does not terminate")
		}
		page, err := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Limit: 4, BeforeID: before})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if page.Total != 15 {
			t.Errorf("the total is the same on every page, got %d", page.Total)
		}
		if len(page.Tasks) > 4 {
			t.Fatalf("a page holds at most the limit (4), got %d", len(page.Tasks))
		}
		seen = append(seen, ids(page.Tasks)...)
		if !page.HasMore {
			break
		}
		before = page.Tasks[len(page.Tasks)-1].ID
	}
	if len(seen) != 15 {
		t.Fatalf("expected all 15 tasks, got %d: %v", len(seen), seen)
	}
	for i := 1; i < len(seen); i++ {
		if seen[i-1] <= seen[i] {
			t.Fatalf("expected strictly descending across pages (no repeats), got %v", seen)
		}
	}
}

func TestListTasksByDevicePageExactMultipleOfTheLimitHasNoPhantomNextPage(t *testing.T) {
	taskStore, dev := pagedDevice(t)
	page, err := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Limit: 15})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(page.Tasks) != 15 || page.HasMore {
		t.Errorf("exactly 15 tasks fit a page of 15: expected 15 and no more, got %d / more=%v", len(page.Tasks), page.HasMore)
	}
}

// The reason for a keyset cursor: tasks arrive while someone reads page 2, and an
// offset would slide every later row. With a cursor the next page is unaffected.
func TestListTasksByDevicePageNextPageIsStableWhileNewTasksArrive(t *testing.T) {
	taskStore, dev := pagedDevice(t)
	first, err := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Limit: 5})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cursor := first.Tasks[len(first.Tasks)-1].ID
	before, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Limit: 5, BeforeID: cursor})

	for i := 0; i < 6; i++ { // six new monitoring tasks land on top
		if _, err := taskStore.AddTask(fmt.Sprintf("late-%d", i), dev, "generic", "{}", "cpu-load"); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	after, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Limit: 5, BeforeID: cursor})

	if fmt.Sprint(ids(before.Tasks)) != fmt.Sprint(ids(after.Tasks)) {
		t.Errorf("the page behind the cursor must not move: %v then %v", ids(before.Tasks), ids(after.Tasks))
	}
	if after.Total != before.Total+6 {
		t.Errorf("the total does grow with the new tasks: %d -> %d", before.Total, after.Total)
	}
}

func TestListTasksByDevicePageFiltersByCategory(t *testing.T) {
	taskStore, dev := pagedDevice(t)

	monitoring, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Category: types.TaskCategoryMonitoring, Limit: 100})
	if monitoring.Total != 8 || len(monitoring.Tasks) != 8 {
		t.Errorf("monitoring = every task with a monitor type (5 cpu-load + 3 mac-address), got %d / total %d", len(monitoring.Tasks), monitoring.Total)
	}
	for _, task := range monitoring.Tasks {
		if task.MonitorType == "" || task.Category() != types.TaskCategoryMonitoring {
			t.Errorf("task %d is not a monitoring task: %+v", task.ID, task)
		}
	}
	if fmt.Sprint(monitoring.Types) != "[cpu-load mac-address]" {
		t.Errorf("the type list follows the category, got %v", monitoring.Types)
	}

	management, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Category: types.TaskCategoryManagement, Limit: 100})
	if management.Total != 7 || len(management.Tasks) != 7 {
		t.Errorf("management = config updates and ad-hoc tasks (4 + 3), got %d / total %d", len(management.Tasks), management.Total)
	}
	for _, task := range management.Tasks {
		if task.MonitorType != "" || task.Category() != types.TaskCategoryManagement {
			t.Errorf("task %d is not a management task: %+v", task.ID, task)
		}
	}
	if fmt.Sprint(management.Types) != "[config generic]" {
		t.Errorf("the type list follows the category, got %v", management.Types)
	}

	all, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Limit: 100})
	if fmt.Sprint(all.Types) != "[config cpu-load generic mac-address]" {
		t.Errorf("without a category every type is listed, sorted, got %v", all.Types)
	}
}

func TestListTasksByDevicePageCategoryTotalsIgnoreTheFilter(t *testing.T) {
	taskStore, dev := pagedDevice(t)
	for _, f := range []types.TaskListFilter{
		{Limit: 5},
		{Category: types.TaskCategoryManagement, Limit: 2},
		{Category: types.TaskCategoryMonitoring, Types: []string{"mac-address"}, Statuses: []string{"finished"}, Query: "zzz", Limit: 5},
	} {
		page, err := taskStore.ListTasksByDevicePage(dev, f)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if page.CategoryTotals[types.TaskCategoryMonitoring] != 8 || page.CategoryTotals[types.TaskCategoryManagement] != 7 {
			t.Errorf("tab sizes are the device's own totals (8 monitoring, 7 management) whatever is filtered, got %v for %+v", page.CategoryTotals, f)
		}
	}
}

func TestListTasksByDevicePageFiltersByTypeAndStatus(t *testing.T) {
	taskStore, dev := pagedDevice(t)
	all, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Limit: 100})
	// finish two of the cpu-load tasks and fail one config update
	for _, task := range all.Tasks {
		switch {
		case task.MonitorType == "cpu-load" && task.Status == "queued" && task.ID%2 == 0:
			taskStore.SetTaskStatus(task.TaskID, "finished")
		case task.Kind == "config" && task.ID%4 == 0:
			taskStore.SetTaskStatus(task.TaskID, "failed_rolled_back")
		}
	}

	cpu, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Types: []string{"cpu-load"}, Limit: 100})
	if cpu.Total != 5 {
		t.Errorf("type cpu-load: expected 5, got %d", cpu.Total)
	}
	cfgOrMac, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Types: []string{"config", "mac-address"}, Limit: 100})
	if cfgOrMac.Total != 7 {
		t.Errorf("types config + mac-address: expected 4 + 3, got %d", cfgOrMac.Total)
	}
	generic, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Types: []string{"generic"}, Limit: 100})
	if generic.Total != 3 {
		t.Errorf("a task without a monitor type is typed by its kind: expected the 3 ad-hoc generic tasks, got %d", generic.Total)
	}

	failed, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Statuses: []string{"failed_rolled_back"}, Limit: 100})
	for _, task := range failed.Tasks {
		if task.Status != "failed_rolled_back" {
			t.Errorf("status filter let %q through", task.Status)
		}
	}
	if failed.Total != int64(len(failed.Tasks)) || failed.Total == 0 {
		t.Errorf("expected the failed config update(s), got %d / %d", len(failed.Tasks), failed.Total)
	}

	both, _ := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Types: []string{"cpu-load"}, Statuses: []string{"finished"}, Limit: 100})
	for _, task := range both.Tasks {
		if task.MonitorType != "cpu-load" || task.Status != "finished" {
			t.Errorf("type and status filters combine (AND), got %+v", task)
		}
	}
}

func TestListTasksByDevicePageFilteredPagesAreFullPages(t *testing.T) {
	// the point of filtering on the server: 3 mac-address tasks hidden among 15 still fill a page
	taskStore, dev := pagedDevice(t)
	page, err := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Types: []string{"mac-address", "config"}, Limit: 5})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(page.Tasks) != 5 || page.Total != 7 || !page.HasMore {
		t.Errorf("expected a full first page (5 of 7, more to come), got %d of %d, more=%v", len(page.Tasks), page.Total, page.HasMore)
	}
}

func TestListTasksByDevicePageSearchMatchesTypeAndStatusWords(t *testing.T) {
	taskStore, dev := pagedDevice(t)
	count := func(q string) int64 {
		page, err := taskStore.ListTasksByDevicePage(dev, types.TaskListFilter{Query: q, Limit: 100})
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", q, err)
		}
		return page.Total
	}
	if got := count("CPU"); got != 5 {
		t.Errorf("case-insensitive substring of the type: expected 5, got %d", got)
	}
	if got := count("mac"); got != 3 {
		t.Errorf("expected 3, got %d", got)
	}
	if got := count("queued"); got != 15 {
		t.Errorf("the status is searched too: every task is queued, got %d", got)
	}
	if got := count("cpu queued"); got != 5 {
		t.Errorf("every word has to match (type cpu AND status queued): expected 5, got %d", got)
	}
	if got := count("cpu mac"); got != 0 {
		t.Errorf("no task is both: expected 0, got %d", got)
	}
	if got := count("   "); got != 15 {
		t.Errorf("a blank search is no search, got %d", got)
	}
}

// LIKE treats % and _ as wildcards; a search for them must mean the characters themselves.
func TestListTasksByDevicePageSearchTreatsWildcardsLiterally(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, _ := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	taskStore.AddTask("a", e.ID, "generic", "{}", "cpu-load")
	taskStore.AddTask("b", e.ID, "generic", "{}", "ram-usage")

	for q, want := range map[string]int64{"%": 0, "_": 0, "c_u": 0, "c%d": 0, `\`: 0, "cpu-load": 1, "-": 2} {
		page, err := taskStore.ListTasksByDevicePage(e.ID, types.TaskListFilter{Query: q, Limit: 10})
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", q, err)
		}
		if page.Total != want {
			t.Errorf("search %q: expected %d, got %d (wildcards must not match anything)", q, want, page.Total)
		}
	}
}

func TestSetTaskStatusNotFound(t *testing.T) {
	taskStore, _ := newTestTaskStore(t)

	if err := taskStore.SetTaskStatus("missing", "dispatched"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestSetTaskStatusSuccess(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	task, err := taskStore.AddTask("task-1", e.ID, "generic", "{}", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := taskStore.SetTaskStatus(task.TaskID, "dispatched"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := taskStore.GetTaskByTaskID(task.TaskID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Status != "dispatched" {
		t.Errorf("expected status dispatched, got %q", got.Status)
	}
}

func TestAppendTaskEventAppendsToExistingEvents(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	task, err := taskStore.AddTask("task-1", e.ID, "generic", "{}", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := taskStore.AppendTaskEvent(task.TaskID, `{"trigger":"start"}`, "dispatched"); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := taskStore.AppendTaskEvent(task.TaskID, `{"trigger":"end"}`, "done"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := taskStore.GetTaskByTaskID(task.TaskID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := `[{"trigger":"start"},{"trigger":"end"}]`
	if got.EventsJSON != want {
		t.Errorf("expected events %q, got %q", want, got.EventsJSON)
	}
	if got.Status != "done" {
		t.Errorf("expected status done, got %q", got.Status)
	}
}

func TestAppendTaskEventNotFoundRollsBack(t *testing.T) {
	taskStore, _ := newTestTaskStore(t)

	if err := taskStore.AppendTaskEvent("missing", `{"trigger":"end"}`, "done"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestDeleteTasksOlderThanPurgesOnlyExpiredRows(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	oldTask, err := taskStore.AddTask("task-old", e.ID, "generic", "{}", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := taskStore.AddTask("task-recent", e.ID, "generic", "{}", ""); err != nil {
		t.Fatalf("setup: %v", err)
	}

	// AddTask has no way to set created_at directly (GORM stamps it at
	// insert time) - backdating it afterward is the only way to exercise
	// the cutoff without an actual 48h wait.
	old := time.Now().Add(-48 * time.Hour)
	if err := taskStore.DB.Model(&types.Task{}).Where("task_id = ?", oldTask.TaskID).Update("created_at", old).Error; err != nil {
		t.Fatalf("setup: failed to backdate task: %v", err)
	}

	deleted, err := taskStore.DeleteTasksOlderThan(types.TaskCategoryManagement, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 row deleted, got %d", deleted)
	}

	if _, err := taskStore.GetTaskByTaskID("task-old"); err != ErrNotFound {
		t.Errorf("expected old task to be purged, got err=%v", err)
	}
	if _, err := taskStore.GetTaskByTaskID("task-recent"); err != nil {
		t.Errorf("expected recent task to survive, got err=%v", err)
	}
}

func TestDeleteTasksOlderThanNoMatches(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := taskStore.AddTask("task-1", e.ID, "generic", "{}", ""); err != nil {
		t.Fatalf("setup: %v", err)
	}

	deleted, err := taskStore.DeleteTasksOlderThan(types.TaskCategoryManagement, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deleted != 0 {
		t.Errorf("expected 0 rows deleted, got %d", deleted)
	}
}

// TestDeleteTasksOlderThanFiltersByCategory guards the monitoring/management
// split: each category's purge must only touch rows of that category - a
// monitoring task (monitor_type set) is not a management task and vice versa.
func TestDeleteTasksOlderThanFiltersByCategory(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	monitorTask, err := taskStore.AddTask("mon-old", e.ID, "generic", "{}", "cpu-load")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := taskStore.AddTask("mgmt-old", e.ID, "config", "{}", ""); err != nil {
		t.Fatalf("setup: %v", err)
	}

	old := time.Now().Add(-48 * time.Hour)
	if err := taskStore.DB.Model(&types.Task{}).Where("task_id IN ?", []string{"mon-old", "mgmt-old"}).Update("created_at", old).Error; err != nil {
		t.Fatalf("setup: failed to backdate tasks: %v", err)
	}

	deleted, err := taskStore.DeleteTasksOlderThan(types.TaskCategoryMonitoring, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected only the monitoring task to be purged, got %d", deleted)
	}
	if _, err := taskStore.GetTaskByTaskID(monitorTask.TaskID); err != ErrNotFound {
		t.Errorf("expected the monitoring task to be purged, got err=%v", err)
	}
	if _, err := taskStore.GetTaskByTaskID("mgmt-old"); err != nil {
		t.Errorf("expected the management task to survive a monitoring purge, got err=%v", err)
	}
}

// backdateTaskUpdatedAt directly overwrites a task's updated_at column -
// GORM stamps it at write time, so backdating it is the only way to
// exercise a cutoff without an actual wait (same technique
// TestDeleteTasksOlderThanPurgesOnlyExpiredRows uses for created_at).
func backdateTaskUpdatedAt(t *testing.T, taskStore *DefaultTaskStore, taskID string, at time.Time) {
	t.Helper()
	if err := taskStore.DB.Model(&types.Task{}).Where("task_id = ?", taskID).Update("updated_at", at).Error; err != nil {
		t.Fatalf("setup: failed to backdate task updated_at: %v", err)
	}
}

func TestMarkStuckTasksTimedOutMarksOnlyStuckMatchingStatuses(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	stuck, err := taskStore.AddTask("task-stuck", e.ID, "generic", "{}", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := taskStore.SetTaskStatus(stuck.TaskID, config.TASK_STATUS_DISPATCHED); err != nil {
		t.Fatalf("setup: %v", err)
	}
	backdateTaskUpdatedAt(t, taskStore, stuck.TaskID, time.Now().Add(-2*time.Hour))

	fresh, err := taskStore.AddTask("task-fresh", e.ID, "generic", "{}", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := taskStore.SetTaskStatus(fresh.TaskID, config.TASK_STATUS_DISPATCHED); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// left at its just-now updated_at - not stuck long enough

	terminal, err := taskStore.AddTask("task-terminal", e.ID, "generic", "{}", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := taskStore.SetTaskStatus(terminal.TaskID, config.TASK_STATUS_FINISHED); err != nil {
		t.Fatalf("setup: %v", err)
	}
	backdateTaskUpdatedAt(t, taskStore, terminal.TaskID, time.Now().Add(-2*time.Hour)) // old, but already terminal

	n, err := taskStore.MarkStuckTasksTimedOut(config.TASK_STATUSES_IN_PROGRESS, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected exactly 1 task marked timed out, got %d", n)
	}

	got, err := taskStore.GetTaskByTaskID(stuck.TaskID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Status != config.TASK_STATUS_TIMED_OUT {
		t.Errorf("expected stuck task to be marked %q, got %q", config.TASK_STATUS_TIMED_OUT, got.Status)
	}

	gotFresh, err := taskStore.GetTaskByTaskID(fresh.TaskID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotFresh.Status != config.TASK_STATUS_DISPATCHED {
		t.Errorf("expected fresh in-progress task to be left alone, got %q", gotFresh.Status)
	}

	gotTerminal, err := taskStore.GetTaskByTaskID(terminal.TaskID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotTerminal.Status != config.TASK_STATUS_FINISHED {
		t.Errorf("expected already-terminal task to be left alone even though old, got %q", gotTerminal.Status)
	}
}

func TestMarkStuckTasksTimedOutNoMatches(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := taskStore.AddTask("task-1", e.ID, "generic", "{}", ""); err != nil {
		t.Fatalf("setup: %v", err)
	}

	n, err := taskStore.MarkStuckTasksTimedOut(config.TASK_STATUSES_IN_PROGRESS, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 0 {
		t.Errorf("expected 0 rows marked, got %d", n)
	}
}

func TestMarkStuckUpgradeTasksTimedOutMarksOnlyUpgrades(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	stuckGeneric, err := taskStore.AddTask("stuck-generic", e.ID, "generic", "{}", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := taskStore.SetTaskStatus(stuckGeneric.TaskID, config.TASK_STATUS_STARTED); err != nil {
		t.Fatalf("setup: %v", err)
	}
	backdateTaskUpdatedAt(t, taskStore, stuckGeneric.TaskID, time.Now().Add(-2*time.Hour))

	stuckUpgrade, err := taskStore.AddTask("stuck-upgrade", e.ID, config.TASK_KIND_SYSTEM_UPGRADE, `{"id":"stuck-upgrade"}`, "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := taskStore.SetTaskStatus(stuckUpgrade.TaskID, config.TASK_STATUS_UPGRADING); err != nil {
		t.Fatalf("setup: %v", err)
	}
	backdateTaskUpdatedAt(t, taskStore, stuckUpgrade.TaskID, time.Now().Add(-2*time.Hour))

	// The generic sweep must not touch the stuck upgrade task.
	n, err := taskStore.MarkStuckTasksTimedOut(config.TASK_STATUSES_IN_PROGRESS, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected exactly 1 generic task marked timed out, got %d", n)
	}
	gotUpgrade, err := taskStore.GetTaskByTaskID(stuckUpgrade.TaskID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotUpgrade.Status != config.TASK_STATUS_UPGRADING {
		t.Errorf("expected the upgrade task to be left alone by the generic sweep, got %q", gotUpgrade.Status)
	}

	// The upgrade sweep marks only the upgrade task.
	un, err := taskStore.MarkStuckUpgradeTasksTimedOut(config.TASK_STATUSES_IN_PROGRESS, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if un != 1 {
		t.Fatalf("expected exactly 1 upgrade task marked timed out, got %d", un)
	}
	gotUpgrade, err = taskStore.GetTaskByTaskID(stuckUpgrade.TaskID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotUpgrade.Status != config.TASK_STATUS_TIMED_OUT {
		t.Errorf("expected the stuck upgrade task to be marked %q, got %q", config.TASK_STATUS_TIMED_OUT, gotUpgrade.Status)
	}
}

func TestGetOpenUpgradeTask(t *testing.T) {
	taskStore, deviceStore := newTestTaskStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// No upgrade task yet -> ErrNotFound.
	if _, err := taskStore.GetOpenUpgradeTask(e.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// A queued/generic task must not match.
	if _, err := taskStore.AddTask("g1", e.ID, config.TASK_KIND_GENERIC, `{}`, ""); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := taskStore.GetOpenUpgradeTask(e.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound for a generic task, got %v", err)
	}

	// An upgrade task still "started" must not match either.
	up, err := taskStore.AddTask("u1", e.ID, config.TASK_KIND_SYSTEM_UPGRADE, `{"id":"u1"}`, "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := taskStore.SetTaskStatus("u1", config.TASK_STATUS_STARTED); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := taskStore.GetOpenUpgradeTask(e.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound while still started, got %v", err)
	}

	// Flip it to "upgrading" -> it matches.
	if err := taskStore.SetTaskStatus("u1", config.TASK_STATUS_UPGRADING); err != nil {
		t.Fatalf("setup: %v", err)
	}
	got, err := taskStore.GetOpenUpgradeTask(e.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.TaskID != "u1" || got.ID != up.ID {
		t.Errorf("unexpected task: %+v", got)
	}
}
