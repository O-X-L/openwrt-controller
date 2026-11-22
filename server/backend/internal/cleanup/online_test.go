package cleanup

import (
	"errors"
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/types"
)

func TestOnlineHeartbeatFallbackJobMarksStaleDevicesOffline(t *testing.T) {
	lastHeartbeat := time.Now().Add(-5 * time.Minute)
	var gotConnectID string
	var gotWentOfflineAt time.Time
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			ListStaleOnlineDevicesFunc: func(cutoff time.Time) ([]types.Device, error) {
				return []types.Device{{ConnectID: "dev1", LastHeartbeatAt: &lastHeartbeat}}, nil
			},
			SetDeviceOfflineFunc: func(connectID string, wentOfflineAt time.Time) error {
				gotConnectID, gotWentOfflineAt = connectID, wentOfflineAt
				return nil
			},
		},
	}

	job := NewOnlineHeartbeatFallbackJob(store, 2*time.Minute)
	if job.Name != "online-heartbeat-fallback" {
		t.Errorf("expected job name 'online-heartbeat-fallback', got %q", job.Name)
	}
	if err := job.Run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotConnectID != "dev1" {
		t.Errorf("expected SetDeviceOffline to be called for dev1, got %q", gotConnectID)
	}
	// Backdated to the device's own LastHeartbeatAt, not "now" - see the
	// job's doc comment for why.
	if !gotWentOfflineAt.Equal(lastHeartbeat) {
		t.Errorf("expected went_offline_at to be backdated to %v, got %v", lastHeartbeat, gotWentOfflineAt)
	}
}

func TestOnlineHeartbeatFallbackJobFallsBackToLastOnlineChangeAtWithNoHeartbeat(t *testing.T) {
	lastOnlineChange := time.Now().Add(-10 * time.Minute)
	var gotWentOfflineAt time.Time
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			ListStaleOnlineDevicesFunc: func(cutoff time.Time) ([]types.Device, error) {
				return []types.Device{{ConnectID: "dev1", LastOnlineChangeAt: &lastOnlineChange}}, nil
			},
			SetDeviceOfflineFunc: func(connectID string, wentOfflineAt time.Time) error {
				gotWentOfflineAt = wentOfflineAt
				return nil
			},
		},
	}

	job := NewOnlineHeartbeatFallbackJob(store, 2*time.Minute)
	if err := job.Run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !gotWentOfflineAt.Equal(lastOnlineChange) {
		t.Errorf("expected went_offline_at to fall back to LastOnlineChangeAt %v, got %v", lastOnlineChange, gotWentOfflineAt)
	}
}

func TestOnlineHeartbeatFallbackJobSkipsDeviceOnSetOfflineError(t *testing.T) {
	lastHeartbeat := time.Now().Add(-5 * time.Minute)
	otherLastHeartbeat := time.Now().Add(-5 * time.Minute)
	var calls []string
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			ListStaleOnlineDevicesFunc: func(cutoff time.Time) ([]types.Device, error) {
				return []types.Device{
					{ConnectID: "dev1", LastHeartbeatAt: &lastHeartbeat},
					{ConnectID: "dev2", LastHeartbeatAt: &otherLastHeartbeat},
				}, nil
			},
			SetDeviceOfflineFunc: func(connectID string, wentOfflineAt time.Time) error {
				calls = append(calls, connectID)
				if connectID == "dev1" {
					return errors.New("db unavailable")
				}
				return nil
			},
		},
	}

	job := NewOnlineHeartbeatFallbackJob(store, 2*time.Minute)
	// One device failing to update must not stop the sweep from processing
	// the rest, and must not itself fail the whole job.
	if err := job.Run(); err != nil {
		t.Fatalf("expected a single device's error to not fail the job, got %v", err)
	}
	if len(calls) != 2 {
		t.Errorf("expected both devices to be attempted, got %v", calls)
	}
}

func TestOnlineHeartbeatFallbackJobPropagatesListError(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			ListStaleOnlineDevicesFunc: func(cutoff time.Time) ([]types.Device, error) {
				return nil, errors.New("db unavailable")
			},
		},
	}

	job := NewOnlineHeartbeatFallbackJob(store, time.Minute)
	if err := job.Run(); err == nil {
		t.Fatalf("expected the store error to propagate")
	}
}

func TestOnlineTransitionRetentionJobDeletesOlderThanRetention(t *testing.T) {
	var gotCutoff time.Time
	store := &db.DataStore{
		OnlineTransition: &db.TestMockOnlineTransitionStore{
			DeleteOnlineTransitionsOlderThanFunc: func(cutoff time.Time) (int64, error) {
				gotCutoff = cutoff
				return 4, nil
			},
		},
	}

	retention := 60 * 24 * time.Hour
	before := time.Now().Add(-retention)
	job := NewOnlineTransitionRetentionJob(store, retention)

	if job.Name != "online-transition-retention" {
		t.Errorf("expected job name 'online-transition-retention', got %q", job.Name)
	}
	if err := job.Run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	after := time.Now().Add(-retention)
	if gotCutoff.Before(before) || gotCutoff.After(after) {
		t.Errorf("expected cutoff ~%v, got %v", before, gotCutoff)
	}
}

func TestOnlineTransitionRetentionJobPropagatesStoreError(t *testing.T) {
	store := &db.DataStore{
		OnlineTransition: &db.TestMockOnlineTransitionStore{
			DeleteOnlineTransitionsOlderThanFunc: func(cutoff time.Time) (int64, error) {
				return 0, errors.New("db unavailable")
			},
		},
	}

	job := NewOnlineTransitionRetentionJob(store, time.Hour)
	if err := job.Run(); err == nil {
		t.Fatalf("expected the store error to propagate")
	}
}
