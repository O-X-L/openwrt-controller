package openwrt_models

import "testing"

// These use DUMMY (1_dummy.go) rather than a real manufacturer's model -
// a real one can be renamed/discontinued (and removed from
// mikrotik.go/tplink.go/ubiquiti.go/zyxel.go) once the product ships,
// which would break a test asserting against it for a reason having
// nothing to do with what's actually under test here (Lookup/IsSupported's
// own mechanics, not any specific vendor's data).
func TestLookupFindsKnownModel(t *testing.T) {
	cfg, ok := Lookup("OWRT-Controller Test AP (DSA, 1 NIC)")
	if !ok {
		t.Fatalf("expected the dummy test model to be supported")
	}
	if cfg.Wifi2GDevicePath == "" {
		t.Errorf("expected a non-empty Wifi2GDevicePath, got %+v", cfg)
	}
}

func TestLookupUnknownModel(t *testing.T) {
	if _, ok := Lookup("Some Unsupported Router"); ok {
		t.Fatalf("expected an unknown model to not be supported")
	}
}

func TestIsSupported(t *testing.T) {
	if !IsSupported("OWRT-Controller Test AP (swconfig)") {
		t.Errorf("expected the dummy test model to be supported")
	}
	if IsSupported("Some Unsupported Router") {
		t.Errorf("expected an unknown model to not be supported")
	}
}

// TestNoDuplicateModelKeysAcrossManufacturers exercises buildModelIndex
// again directly (byModel is already built once at package-init from
// exactly this data) - a real regression test for a copy-pasted model key
// landing in two manufacturers' maps, which buildModelIndex is meant to
// catch by panicking rather than silently letting one shadow the other.
func TestNoDuplicateModelKeysAcrossManufacturers(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("unexpected panic - a model key is duplicated across manufacturers: %v", r)
		}
	}()
	buildModelIndex()
}

func TestBuildModelIndexPanicsOnDuplicateKey(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatalf("expected a panic for a duplicate model key")
		}
	}()

	original := Manufacturers
	defer func() { Manufacturers = original }()
	Manufacturers = map[string]map[string]OpenWRTModel{
		"A": {"Same Model": {}},
		"B": {"Same Model": {}},
	}
	buildModelIndex()
}

// TestRealModelsDeclareMemory guards that every real (non-Dummy) model names
// its built-in RAM: MemoryMB is what the server leans on to reason about
// low-end devices, and a zero value here is always an omission, never a real
// 0-MiB device. Dummy (1_dummy.go) is excluded - it is test-only fixtures.
func TestRealModelsDeclareMemory(t *testing.T) {
	for manufacturer, models := range Manufacturers {
		if manufacturer == "Dummy" {
			continue
		}
		for model, cfg := range models {
			if cfg.MemoryMB <= 0 {
				t.Errorf("%s %q declares no built-in memory (MemoryMB=%d) - set the model's RAM in MiB", manufacturer, model, cfg.MemoryMB)
			}
		}
	}
}
