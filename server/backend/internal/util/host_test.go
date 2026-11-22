package util

import "testing"

func TestHostOnlyStripsPort(t *testing.T) {
	if got := HostOnly("127.0.0.1:54321"); got != "127.0.0.1" {
		t.Errorf("expected \"127.0.0.1\", got %q", got)
	}
}

func TestHostOnlyStripsPortIPv6(t *testing.T) {
	if got := HostOnly("[::1]:54321"); got != "::1" {
		t.Errorf("expected \"::1\", got %q", got)
	}
}

func TestHostOnlyFallsBackOnUnparseableInput(t *testing.T) {
	if got := HostOnly("not-a-host-port"); got != "not-a-host-port" {
		t.Errorf("expected the original string unchanged, got %q", got)
	}
}

func TestHostOnlyEmptyString(t *testing.T) {
	if got := HostOnly(""); got != "" {
		t.Errorf("expected empty string unchanged, got %q", got)
	}
}
