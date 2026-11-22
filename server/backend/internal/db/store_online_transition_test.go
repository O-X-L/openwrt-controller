package db

import (
	"testing"
	"time"
)

func newTestOnlineTransitionStore(t *testing.T) (*DefaultOnlineTransitionStore, *DefaultDeviceStore) {
	t.Helper()
	gormDB := newTestDB(t)
	return &DefaultOnlineTransitionStore{DB: gormDB}, &DefaultDeviceStore{DB: gormDB}
}

func TestListOnlineTransitionsIncludesOverlappingClosedTransition(t *testing.T) {
	transitionStore, deviceStore := newTestOnlineTransitionStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	now := time.Now().Truncate(time.Second)
	if err := deviceStore.SetDeviceOnline("abc123", now.Add(-2*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := deviceStore.SetDeviceOffline("abc123", now.Add(-time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := deviceStore.SetDeviceOnline("abc123", now.Add(-30*time.Minute)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	transitions, err := transitionStore.ListOnlineTransitions(e.ID, now.Add(-90*time.Minute), now.Add(-45*time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(transitions) != 1 {
		t.Fatalf("expected exactly one overlapping transition, got %+v", transitions)
	}
}

func TestListOnlineTransitionsExcludesNonOverlappingTransition(t *testing.T) {
	transitionStore, deviceStore := newTestOnlineTransitionStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	now := time.Now().Truncate(time.Second)
	if err := deviceStore.SetDeviceOnline("abc123", now.Add(-10*24*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := deviceStore.SetDeviceOffline("abc123", now.Add(-9*24*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := deviceStore.SetDeviceOnline("abc123", now.Add(-9*24*time.Hour).Add(time.Second)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	transitions, err := transitionStore.ListOnlineTransitions(e.ID, now.Add(-time.Hour), now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(transitions) != 0 {
		t.Fatalf("expected no transitions in a window well after the old one closed, got %+v", transitions)
	}
}

func TestListOnlineTransitionsIncludesOpenTransitionRegardlessOfTo(t *testing.T) {
	transitionStore, deviceStore := newTestOnlineTransitionStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	now := time.Now().Truncate(time.Second)
	if err := deviceStore.SetDeviceOnline("abc123", now.Add(-2*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := deviceStore.SetDeviceOffline("abc123", now.Add(-time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	// A window that starts and ends well after went_offline_at (-1h) but
	// still before "now" - the still-open transition (came_back_online_at
	// IS NULL) has no upper bound yet, so it must still overlap and be
	// returned even though "to" here isn't "now" itself.
	transitions, err := transitionStore.ListOnlineTransitions(e.ID, now.Add(-40*time.Minute), now.Add(-20*time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(transitions) != 1 || transitions[0].CameBackOnlineAt != nil {
		t.Fatalf("expected the open transition to be returned regardless of to, got %+v", transitions)
	}
}

func TestDeleteOnlineTransitionsOlderThanOnlyPurgesClosedRows(t *testing.T) {
	transitionStore, deviceStore := newTestOnlineTransitionStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	now := time.Now().Truncate(time.Second)

	// An old, closed transition - should be purged.
	if err := deviceStore.SetDeviceOnline("abc123", now.Add(-100*24*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := deviceStore.SetDeviceOffline("abc123", now.Add(-99*24*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := deviceStore.SetDeviceOnline("abc123", now.Add(-98*24*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	// A still-open (ongoing) transition, also old - must survive regardless
	// of age (see DeleteOnlineTransitionsOlderThan's doc comment).
	if err := deviceStore.SetDeviceOffline("abc123", now.Add(-97*24*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	deleted, err := transitionStore.DeleteOnlineTransitionsOlderThan(now.Add(-24 * time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected exactly one closed transition purged, got %d", deleted)
	}

	remaining, err := transitionStore.ListOnlineTransitions(e.ID, now.Add(-200*24*time.Hour), now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(remaining) != 1 || remaining[0].CameBackOnlineAt != nil {
		t.Fatalf("expected only the open transition to remain, got %+v", remaining)
	}
}
