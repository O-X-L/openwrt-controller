package cleanup

import (
	"errors"
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/types"
)

func TestStatsRetentionJobDeletesPerGroupUsingResolvedRetention(t *testing.T) {
	gotCutoffs := map[int]time.Time{}
	retentionHoursByGroup := map[int]int{1: 24, 2: 1}

	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) {
				return []types.Group{{ID: 1}, {ID: 2}}, nil
			},
		},
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			ResolveEffectiveSettingsFunc: func(groupID int) (types.EffectiveGeneralSettings, error) {
				return types.EffectiveGeneralSettings{StatsRetentionHours: retentionHoursByGroup[groupID]}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			DeleteStatsOlderThanForGroupFunc: func(groupID int, cutoff time.Time) (int64, error) {
				gotCutoffs[groupID] = cutoff
				return 3, nil
			},
		},
	}

	job := NewStatsRetentionJob(store)
	if job.Name != "stats-retention" {
		t.Errorf("expected job name 'stats-retention', got %q", job.Name)
	}
	if err := job.Run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(gotCutoffs) != 2 {
		t.Fatalf("expected DeleteStatsOlderThanForGroup called once per group, got %+v", gotCutoffs)
	}
	// Group 1's 24h retention cutoff must be earlier (further in the past)
	// than group 2's 1h retention cutoff - each group's own resolved value
	// was actually used, not one shared cutoff for both.
	if !gotCutoffs[1].Before(gotCutoffs[2]) {
		t.Errorf("expected group 1's cutoff (%v) to be before group 2's (%v)", gotCutoffs[1], gotCutoffs[2])
	}
}

func TestStatsRetentionJobPropagatesListGroupsError(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) { return nil, errors.New("db unavailable") },
		},
	}

	job := NewStatsRetentionJob(store)
	if err := job.Run(); err == nil {
		t.Fatalf("expected the store error to propagate")
	}
}

func TestStatsRetentionJobPropagatesResolveError(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) { return []types.Group{{ID: 1}}, nil },
		},
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			ResolveEffectiveSettingsFunc: func(groupID int) (types.EffectiveGeneralSettings, error) {
				return types.EffectiveGeneralSettings{}, errors.New("resolve failed")
			},
		},
	}

	job := NewStatsRetentionJob(store)
	if err := job.Run(); err == nil {
		t.Fatalf("expected the store error to propagate")
	}
}

func TestStatsRetentionJobPropagatesDeleteError(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) { return []types.Group{{ID: 1}}, nil },
		},
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			ResolveEffectiveSettingsFunc: func(groupID int) (types.EffectiveGeneralSettings, error) {
				return types.EffectiveGeneralSettings{StatsRetentionHours: 24}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			DeleteStatsOlderThanForGroupFunc: func(groupID int, cutoff time.Time) (int64, error) {
				return 0, errors.New("db unavailable")
			},
		},
	}

	job := NewStatsRetentionJob(store)
	if err := job.Run(); err == nil {
		t.Fatalf("expected the store error to propagate")
	}
}
