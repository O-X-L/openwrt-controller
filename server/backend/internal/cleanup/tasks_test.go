package cleanup

import (
	"errors"
	"testing"
	"time"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

func TestTaskRetentionJobDeletesEachCategoryOnItsOwnSchedule(t *testing.T) {
	var calls []struct {
		category string
		cutoff   time.Time
	}
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			DeleteTasksOlderThanFunc: func(category string, cutoff time.Time) (int64, error) {
				calls = append(calls, struct {
					category string
					cutoff   time.Time
				}{category, cutoff})
				return 5, nil
			},
		},
	}

	management := 24 * time.Hour
	monitoring := 2 * time.Hour
	job := NewTaskRetentionJob(store, management, monitoring)

	if job.Name != "task-retention" {
		t.Errorf("expected job name 'task-retention', got %q", job.Name)
	}
	if err := job.Run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(calls) != 2 {
		t.Fatalf("expected two deletions (monitoring then management), got %d", len(calls))
	}
	if calls[0].category != types.TaskCategoryMonitoring {
		t.Errorf("expected monitoring to be purged first, got %+v", calls[0])
	}
	if calls[1].category != types.TaskCategoryManagement {
		t.Errorf("expected management to be purged second, got %+v", calls[1])
	}
	if got := time.Until(calls[0].cutoff).Round(time.Minute); got != -monitoring {
		t.Errorf("expected monitoring cutoff ~%v ago, got %v", monitoring, -got)
	}
	if got := time.Until(calls[1].cutoff).Round(time.Minute); got != -management {
		t.Errorf("expected management cutoff ~%v ago, got %v", management, -got)
	}
}

func TestTaskRetentionJobPropagatesStoreError(t *testing.T) {
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			DeleteTasksOlderThanFunc: func(category string, cutoff time.Time) (int64, error) {
				return 0, errors.New("db unavailable")
			},
		},
	}

	job := NewTaskRetentionJob(store, time.Hour, time.Hour)
	if err := job.Run(); err == nil {
		t.Fatalf("expected the store error to propagate")
	}
}

func TestTaskTimeoutSweepJobMarksStuckTasks(t *testing.T) {
	var gotStatuses []string
	var gotCutoff time.Time
	var gotUpgradeStatuses []string
	var gotUpgradeCutoff time.Time
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			MarkStuckTasksTimedOutFunc: func(statuses []string, cutoff time.Time) (int64, error) {
				gotStatuses, gotCutoff = statuses, cutoff
				return 3, nil
			},
			MarkStuckUpgradeTasksTimedOutFunc: func(statuses []string, cutoff time.Time) (int64, error) {
				gotUpgradeStatuses, gotUpgradeCutoff = statuses, cutoff
				return 1, nil
			},
		},
	}

	timeout := 10 * time.Minute
	upgradeTimeout := 20 * time.Minute
	before := time.Now().Add(-timeout)
	upgradeBefore := time.Now().Add(-upgradeTimeout)
	job := NewTaskTimeoutSweepJob(store, timeout, upgradeTimeout)

	if job.Name != "task-timeout-sweep" {
		t.Errorf("expected job name 'task-timeout-sweep', got %q", job.Name)
	}
	if err := job.Run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	after := time.Now().Add(-timeout)
	if gotCutoff.Before(before) || gotCutoff.After(after) {
		t.Errorf("expected cutoff ~%v, got %v", before, gotCutoff)
	}
	if len(gotStatuses) != len(config.TASK_STATUSES_IN_PROGRESS) {
		t.Errorf("expected statuses %v, got %v", config.TASK_STATUSES_IN_PROGRESS, gotStatuses)
	}

	upgradeAfter := time.Now().Add(-upgradeTimeout)
	if gotUpgradeCutoff.Before(upgradeBefore) || gotUpgradeCutoff.After(upgradeAfter) {
		t.Errorf("expected upgrade cutoff ~%v, got %v", upgradeBefore, gotUpgradeCutoff)
	}
	if len(gotUpgradeStatuses) != len(config.TASK_STATUSES_IN_PROGRESS) {
		t.Errorf("expected upgrade statuses %v, got %v", config.TASK_STATUSES_IN_PROGRESS, gotUpgradeStatuses)
	}
}

func TestTaskTimeoutSweepJobPropagatesStoreError(t *testing.T) {
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			MarkStuckTasksTimedOutFunc: func(statuses []string, cutoff time.Time) (int64, error) {
				return 0, errors.New("db unavailable")
			},
		},
	}

	job := NewTaskTimeoutSweepJob(store, time.Minute, 2*time.Minute)
	if err := job.Run(); err == nil {
		t.Fatalf("expected the store error to propagate")
	}
}
