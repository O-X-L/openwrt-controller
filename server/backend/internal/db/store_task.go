package db

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"controller/internal/config"
	"controller/internal/types"
)

type DefaultTaskStore struct {
	DB *gorm.DB
}

func (s *DefaultTaskStore) AddTask(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
	t := types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, PayloadJSON: payloadJSON, MonitorType: monitorType}
	if err := s.DB.Create(&t).Error; err != nil {
		return types.Task{}, err
	}
	return t, nil
}

func (s *DefaultTaskStore) GetTaskByTaskID(taskID string) (types.Task, error) {
	var t types.Task
	if err := s.DB.Where("task_id = ?", taskID).First(&t).Error; err != nil {
		return t, translateNotFound(err)
	}
	return t, nil
}

// taskTypeExpr is a task's type as the WebUI shows it: its monitor type, or
// its kind (config / generic) when it has none.
const taskTypeExpr = "COALESCE(NULLIF(monitor_type, ''), kind)"

// escapeLike makes s match literally inside a LIKE pattern that declares
// ESCAPE '\' (SQLite has no default escape character, Postgres' default is
// the same backslash).
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// taskScope is the device's tasks narrowed by the category and - when
// withFilters - by types, statuses and the search words. A fresh query on
// every call: gorm statements must not be reused.
func (s *DefaultTaskStore) taskScope(deviceID int, f types.TaskListFilter, withFilters bool) *gorm.DB {
	q := s.DB.Model(&types.Task{}).Where("device_id = ?", deviceID)
	switch f.Category {
	case types.TaskCategoryMonitoring:
		q = q.Where("COALESCE(monitor_type, '') <> ''")
	case types.TaskCategoryManagement:
		q = q.Where("COALESCE(monitor_type, '') = ''")
	}
	if !withFilters {
		return q
	}
	if len(f.Types) > 0 {
		q = q.Where(taskTypeExpr+" IN ?", f.Types)
	}
	if len(f.Statuses) > 0 {
		q = q.Where("status IN ?", f.Statuses)
	}
	for _, word := range strings.Fields(strings.ToLower(f.Query)) {
		like := "%" + escapeLike(word) + "%"
		q = q.Where("(LOWER("+taskTypeExpr+") LIKE ? ESCAPE '\\' OR LOWER(status) LIKE ? ESCAPE '\\')", like, like)
	}
	return q
}

// ListTasksByDevicePage returns one page of a device's tasks, newest first.
// Paging is by keyset (f.BeforeID, the id of the last task of the previous page)
// rather than by offset: new tasks arrive all the time, and an offset would
// shift every later page under the reader. One extra row is read to know
// whether an older page exists.
func (s *DefaultTaskStore) ListTasksByDevicePage(deviceID int, f types.TaskListFilter) (types.TaskPage, error) {
	page := types.TaskPage{Tasks: []types.Task{}, Types: []string{}}

	if err := s.taskScope(deviceID, f, true).Count(&page.Total).Error; err != nil {
		return types.TaskPage{}, err
	}

	rows := s.taskScope(deviceID, f, true)
	if f.BeforeID > 0 {
		rows = rows.Where("id < ?", f.BeforeID)
	}
	if err := rows.Order("id DESC").Limit(f.Limit + 1).Find(&page.Tasks).Error; err != nil {
		return types.TaskPage{}, err
	}
	if len(page.Tasks) > f.Limit {
		page.HasMore = true
		page.Tasks = page.Tasks[:f.Limit]
	}

	if err := s.taskScope(deviceID, f, false).Pluck("DISTINCT "+taskTypeExpr, &page.Types).Error; err != nil {
		return types.TaskPage{}, err
	}
	sort.Strings(page.Types)

	var perCategory []struct {
		Category string
		N        int64
	}
	if err := s.DB.Model(&types.Task{}).
		Select("CASE WHEN COALESCE(monitor_type, '') <> '' THEN '"+types.TaskCategoryMonitoring+"' ELSE '"+types.TaskCategoryManagement+"' END AS category, COUNT(*) AS n").
		Where("device_id = ?", deviceID).Group("category").Scan(&perCategory).Error; err != nil {
		return types.TaskPage{}, err
	}
	page.CategoryTotals = map[string]int64{types.TaskCategoryMonitoring: 0, types.TaskCategoryManagement: 0}
	for _, c := range perCategory {
		page.CategoryTotals[c.Category] = c.N
	}
	return page, nil
}

func (s *DefaultTaskStore) SetTaskStatus(taskID, status string) error {
	res := s.DB.Model(&types.Task{}).Where("task_id = ?", taskID).Update("status", status)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// AppendTaskEvent appends a single response-event to a task's event log and
// updates its status. It reads-modifies-writes inside a transaction since a
// task's events always arrive serially for a given task_id (the agent
// processes one task at a time per triggers-sequence), so no extra locking
// is required beyond the transaction boundary - the row lock below is
// belt-and-suspenders on Postgres; on SQLite (which doesn't support
// row-level locking) it's a documented no-op (the clause is silently
// dropped by the SQLite dialector), which doesn't change real behavior
// given the same single-writer-per-task_id invariant.
func (s *DefaultTaskStore) AppendTaskEvent(taskID string, eventJSON string, status string) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var t types.Task
		if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Where("task_id = ?", taskID).First(&t).Error; err != nil {
			return translateNotFound(err)
		}

		var events []json.RawMessage
		if t.EventsJSON != "" {
			if err := json.Unmarshal([]byte(t.EventsJSON), &events); err != nil {
				return err
			}
		}
		events = append(events, json.RawMessage(eventJSON))

		updatedEventsJSON, err := json.Marshal(events)
		if err != nil {
			return err
		}

		return tx.Model(&types.Task{}).Where("task_id = ?", taskID).Updates(map[string]any{
			"events_json": string(updatedEventsJSON),
			"status":      status,
		}).Error
	})
}

// DeleteTasksOlderThan deletes every task of category created before cutoff.
// category is types.TaskCategoryMonitoring (rows with a monitor_type set -
// the backend's own scheduled tasks) or types.TaskCategoryManagement
// (everything else: config updates, ad-hoc commands, reboots). The two are
// purged on different schedules (internal/cleanup.NewTaskRetentionJob), so
// the retention job needs to address each category separately.
func (s *DefaultTaskStore) DeleteTasksOlderThan(category string, cutoff time.Time) (int64, error) {
	q := s.DB.Where("created_at < ?", cutoff)
	switch category {
	case types.TaskCategoryMonitoring:
		q = q.Where("monitor_type <> ''")
	case types.TaskCategoryManagement:
		q = q.Where("monitor_type = ''")
	default:
		return 0, fmt.Errorf("db: unknown task category %q", category)
	}
	res := q.Delete(&types.Task{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// MarkStuckTasksTimedOut bulk-updates every non-upgrade task currently in one
// of statuses (expected: config.TASK_STATUSES_IN_PROGRESS) that hasn't been
// updated since before cutoff to config.TASK_STATUS_TIMED_OUT. Filtered on
// updated_at, not created_at - a task still genuinely making progress
// (fresh events keep bumping updated_at) shouldn't be killed just because
// its total age crosses the cutoff; only one that hasn't budged in that
// long is actually stuck. system_upgrade tasks are excluded: they have their
// own, longer timeout (see MarkStuckUpgradeTasksTimedOut), since a firmware
// flash + reboot + firstboot reinstall legitimately takes far longer than a
// config update.
func (s *DefaultTaskStore) MarkStuckTasksTimedOut(statuses []string, cutoff time.Time) (int64, error) {
	res := s.DB.Model(&types.Task{}).
		Where("status IN ? AND updated_at < ? AND kind <> ?", statuses, cutoff, config.TASK_KIND_SYSTEM_UPGRADE).
		Update("status", config.TASK_STATUS_TIMED_OUT)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// MarkStuckUpgradeTasksTimedOut is the system_upgrade-only counterpart of
// MarkStuckTasksTimedOut: it marks a firmware-upgrade task still sitting in
// an in-progress status with no new event for at least cutoff as timed_out.
// The device reconnects on its own after the flash, so only an upgrade that
// has gone silent for the full (longer) upgrade timeout is considered stuck.
func (s *DefaultTaskStore) MarkStuckUpgradeTasksTimedOut(statuses []string, cutoff time.Time) (int64, error) {
	res := s.DB.Model(&types.Task{}).
		Where("status IN ? AND updated_at < ? AND kind = ?", statuses, cutoff, config.TASK_KIND_SYSTEM_UPGRADE).
		Update("status", config.TASK_STATUS_TIMED_OUT)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// GetOpenUpgradeTask returns the device's most recent system_upgrade task that
// is currently "upgrading" (the agent reported it is flashing), or ErrNotFound.
// The newest by id: only one upgrade runs per device at a time in practice, but
// "most recent" is the safe read if a stale one ever lingers.
func (s *DefaultTaskStore) GetOpenUpgradeTask(deviceID int) (types.Task, error) {
	var t types.Task
	if err := s.DB.Where("device_id = ? AND kind = ? AND status = ?",
		deviceID, config.TASK_KIND_SYSTEM_UPGRADE, config.TASK_STATUS_UPGRADING).
		Order("id DESC").First(&t).Error; err != nil {
		return t, translateNotFound(err)
	}
	return t, nil
}

// ListActiveTasks returns every task for the given devices still in an
// in-progress status (config.TASK_STATUSES_IN_PROGRESS) - a small set, since a
// device runs at most a few tasks at once. Backs apiserver/device's
// attachActiveTasks, which locks a device's action buttons while a
// reboot/upgrade is running.
func (s *DefaultTaskStore) ListActiveTasks(deviceIDs []int) ([]types.Task, error) {
	if len(deviceIDs) == 0 {
		return []types.Task{}, nil
	}
	tasks := []types.Task{}
	if err := s.DB.Where("device_id IN ? AND status IN ?", deviceIDs, config.TASK_STATUSES_IN_PROGRESS).
		Find(&tasks).Error; err != nil {
		return nil, err
	}
	return tasks, nil
}

// HasActiveTaskOfKind reports whether the device has a task of the given kind
// still in an in-progress status.
func (s *DefaultTaskStore) HasActiveTaskOfKind(deviceID int, kind string) (bool, error) {
	var count int64
	if err := s.DB.Model(&types.Task{}).
		Where("device_id = ? AND kind = ? AND status IN ?", deviceID, kind, config.TASK_STATUSES_IN_PROGRESS).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
