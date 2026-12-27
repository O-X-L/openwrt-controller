package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func resetLatest(t *testing.T) {
	t.Helper()
	setLatest("")
	SetLatestBootstrap("")
}

func TestParsePackagesTxt(t *testing.T) {
	got := parsePackagesTxt("controller-agent-1.2.0-r1\ncontroller-agent-1.3.6-r1\ncontroller-agent-bootstrap-1.0.0-r1\n\nnot-a-package\n")
	want := map[string][]string{
		"controller-agent":           {"1.2.0-r1", "1.3.6-r1"},
		"controller-agent-bootstrap": {"1.0.0-r1"},
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d packages, got %+v", len(want), got)
	}
	for name, versions := range want {
		if len(got[name]) != len(versions) {
			t.Fatalf("package %q: expected versions %v, got %v", name, versions, got[name])
		}
		for i := range versions {
			if got[name][i] != versions[i] {
				t.Errorf("package %q version %d = %q, want %q", name, i, got[name][i], versions[i])
			}
		}
	}
}

func TestNewestOnLine(t *testing.T) {
	cases := []struct {
		versions []string
		line     string
		want     string
	}{
		{[]string{"1.2.0-r1", "1.3.6-r1"}, "1.3", "1.3.6-r1"},
		{[]string{"1.2.0-r1"}, "1.3", ""},
		{[]string{"2.0.0-r1", "1.3.6-r1"}, "1.3", "1.3.6-r1"},
		{nil, "1.3", ""},
		{[]string{"1.3.6-r1"}, "garbage", ""},
	}
	for _, c := range cases {
		if got := newestOnLine(c.versions, c.line); got != c.want {
			t.Errorf("newestOnLine(%v, %q) = %q, want %q", c.versions, c.line, got, c.want)
		}
	}
}

func TestNewestAny(t *testing.T) {
	cases := []struct {
		versions []string
		want     string
	}{
		{[]string{"1.0.0-r1", "2.0.0-r1"}, "2.0.0-r1"},
		{[]string{"1.0.0-r1"}, "1.0.0-r1"},
		{nil, ""},
		{[]string{"garbage"}, ""},
	}
	for _, c := range cases {
		if got := newestAny(c.versions); got != c.want {
			t.Errorf("newestAny(%v) = %q, want %q", c.versions, got, c.want)
		}
	}
}

func TestFetchPackageVersions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/packages.txt" {
			_, _ = w.Write([]byte("controller-agent-1.3.6-r1\ncontroller-agent-bootstrap-1.0.0-r1\n"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	got, err := fetchPackageVersions(srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 packages, got %+v", got)
	}
	// A trailing slash on the repo URL must not break path construction.
	if _, err := fetchPackageVersions(srv.URL + "/"); err != nil {
		t.Errorf("trailing slash broke path construction: %v", err)
	}
	// A non-200 response is an error, not a silent empty result.
	if _, err := fetchPackageVersions(srv.URL + "/nope"); err == nil {
		t.Error("expected an error for a non-200 response")
	}
}

func TestClassifyUsesLatestVersion(t *testing.T) {
	defer resetLatest(t)

	// Before discovery, Classify falls back to ExpectedVersion.
	if got := Classify("1.3.5"); got != StatusUpToDate {
		t.Errorf("Classify(1.3.5) with no latest = %q, want %q", got, StatusUpToDate)
	}

	setLatest("1.3.6")
	if got := Classify("1.3.6"); got != StatusUpToDate {
		t.Errorf("Classify(1.3.6) = %q, want %q", got, StatusUpToDate)
	}
	if got := Classify("1.3.5"); got != StatusUpdateAvailable {
		t.Errorf("Classify(1.3.5) = %q, want %q", got, StatusUpdateAvailable)
	}
	if got := Classify("1.2.0"); got != StatusOutdated {
		t.Errorf("Classify(1.2.0) = %q, want %q", got, StatusOutdated)
	}
	if got := Classify("0.9.0"); got != StatusVeryOld {
		t.Errorf("Classify(0.9.0) = %q, want %q", got, StatusVeryOld)
	}
	if got := Classify("2.0.0"); got != StatusUnsupported {
		t.Errorf("Classify(2.0.0) = %q, want %q", got, StatusUnsupported)
	}
}
