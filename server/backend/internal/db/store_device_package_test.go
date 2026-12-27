package db

import (
	"testing"

	"controller/internal/types"
)

func TestReplaceAndListDevicePackages(t *testing.T) {
	store := &DefaultDevicePackageStore{DB: newTestDB(t)}

	// Empty before any report.
	got, err := store.ListDevicePackages(1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no packages before a report, got %+v", got)
	}

	pkgs := []types.DevicePackage{
		{Name: "controller-agent", Version: "1.3.6-r1"},
		{Name: "base-files", Version: "1573-r17684"},
	}
	if err := store.ReplaceDevicePackages(1, pkgs); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err = store.ListDevicePackages(1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 packages, got %+v", got)
	}
	if got[0].Name != "base-files" || got[1].Name != "controller-agent" {
		t.Errorf("expected name-ordered packages, got %+v", got)
	}
	if got[0].DeviceID != 1 || got[0].UpdatedAt.IsZero() {
		t.Errorf("expected device id + timestamp to be stamped, got %+v", got[0])
	}

	// A later report replaces the inventory wholesale.
	if err := store.ReplaceDevicePackages(1, []types.DevicePackage{{Name: "only-pkg", Version: "2.0.0-r0"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err = store.ListDevicePackages(1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].Name != "only-pkg" {
		t.Errorf("expected the inventory to be replaced, got %+v", got)
	}

	// Devices are independent.
	got, err = store.ListDevicePackages(2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected device 2 to have no packages, got %+v", got)
	}
}
