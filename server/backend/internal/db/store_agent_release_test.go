package db

import (
	"testing"

	"controller/internal/types"
)

func newTestAgentReleaseStore(t *testing.T) *DefaultAgentReleaseStore {
	t.Helper()
	return &DefaultAgentReleaseStore{DB: newTestDB(t)}
}

func TestGetAgentReleaseNotFoundWhenNeverRecorded(t *testing.T) {
	store := newTestAgentReleaseStore(t)

	if _, err := store.GetAgentRelease(); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpsertAgentVersionCreatesThenAdvances(t *testing.T) {
	store := newTestAgentReleaseStore(t)

	if err := store.UpsertAgentVersion("1.3.5"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := store.GetAgentRelease()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != agentReleaseID {
		t.Errorf("expected the singleton's fixed ID (%d), got %d", agentReleaseID, got.ID)
	}
	if got.LatestVersion != "1.3.5" {
		t.Errorf("expected latest_version %q, got %q", "1.3.5", got.LatestVersion)
	}

	if err := store.UpsertAgentVersion("1.3.6"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err = store.GetAgentRelease()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LatestVersion != "1.3.6" {
		t.Errorf("expected latest_version to advance to %q, got %q", "1.3.6", got.LatestVersion)
	}

	// Still one row, not two.
	var count int64
	if err := store.DB.Model(&types.AgentRelease{}).Count(&count).Error; err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 1 {
		t.Errorf("expected exactly one AgentRelease row, got %d", count)
	}
}

func TestUpsertBootstrapVersionSharesTheSingletonRow(t *testing.T) {
	store := newTestAgentReleaseStore(t)

	if err := store.UpsertAgentVersion("1.3.6"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := store.UpsertBootstrapVersion("1.0.1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetAgentRelease()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LatestVersion != "1.3.6" || got.BootstrapVersion != "1.0.1" {
		t.Errorf("expected both versions on the one row, got agent=%q bootstrap=%q", got.LatestVersion, got.BootstrapVersion)
	}

	// Advancing the bootstrap must not clobber the agent version, and vice versa.
	if err := store.UpsertBootstrapVersion("1.0.2"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err = store.GetAgentRelease()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LatestVersion != "1.3.6" || got.BootstrapVersion != "1.0.2" {
		t.Errorf("expected bootstrap to advance without touching the agent version, got agent=%q bootstrap=%q", got.LatestVersion, got.BootstrapVersion)
	}

	var count int64
	if err := store.DB.Model(&types.AgentRelease{}).Count(&count).Error; err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 1 {
		t.Errorf("expected exactly one AgentRelease row, got %d", count)
	}
}
