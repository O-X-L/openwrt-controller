package firmware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/config"
	"controller/internal/httputil"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in      string
		wantOK  bool
		wantVer openwrtVersion
	}{
		{"25.12.6", true, openwrtVersion{branch: [2]int{25, 12}, patch: 6}},
		{"24.10.8", true, openwrtVersion{branch: [2]int{24, 10}, patch: 8}},
		{"23.05", true, openwrtVersion{branch: [2]int{23, 5}, patch: 0}},
		{"25.12.0-rc1", true, openwrtVersion{branch: [2]int{25, 12}, patch: 0}},
		{"", false, openwrtVersion{}},
		{"snapshot", false, openwrtVersion{}},
		{"25", false, openwrtVersion{}},
		{"25.12.x", false, openwrtVersion{}},
	}
	for _, c := range cases {
		got, ok := parseVersion(c.in)
		if ok != c.wantOK {
			t.Errorf("parseVersion(%q) ok = %v, want %v", c.in, ok, c.wantOK)
			continue
		}
		if ok && got != c.wantVer {
			t.Errorf("parseVersion(%q) = %+v, want %+v", c.in, got, c.wantVer)
		}
	}
}

func TestClassify(t *testing.T) {
	release := Release{Stable: "25.12.6", OldStable: "24.10.8"}
	cases := []struct {
		device  string
		release Release
		want    Status
	}{
		{"25.12.6", release, StatusUpToDate},
		{"25.12.5", release, StatusUpdateAvailable},
		{"25.12.0", release, StatusUpdateAvailable},
		{"25.12.0-rc1", release, StatusUpdateAvailable},
		{"25.12.7", release, StatusUpToDate}, // ahead of stable (unusual)
		{"26.01.0", release, StatusUpToDate}, // ahead on the branch
		{"24.10.8", release, StatusOutdated},
		{"24.10.0", release, StatusOutdated},
		{"23.05.5", release, StatusVeryOld},
		{"22.03.7", release, StatusVeryOld},
		{"19.07.10", release, StatusVeryOld},
		{"", release, StatusUnknown},
		{"25.12.6", Release{}, StatusUnknown},
		{"garbage", release, StatusUnknown},
		{"25.12.6", Release{Stable: "garbage"}, StatusUnknown},
		// without oldstable, an older branch can only be "outdated"
		{"23.05.5", Release{Stable: "25.12.6"}, StatusOutdated},
	}
	for _, c := range cases {
		if got := Classify(c.device, c.release); got != c.want {
			t.Errorf("Classify(%q, %+v) = %q, want %q", c.device, c.release, got, c.want)
		}
	}
}

func TestStableVersions(t *testing.T) {
	got := stableVersions([]string{"25.12.7", "25.12.0-rc5", "", "24.10.8", "snapshot", "23.05.6", "garbage", "22.03.7"})
	want := []string{"25.12.7", "24.10.8", "23.05.6", "22.03.7"}
	if len(got) != len(want) {
		t.Fatalf("stableVersions() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("stableVersions() = %v, want %v", got, want)
		}
	}
	if stableVersions(nil) != nil {
		t.Errorf("stableVersions(nil) = %v, want nil", stableVersions(nil))
	}
}

func TestRefresh(t *testing.T) {
	reset := func() { current.Store(Release{}) }

	t.Run("success", func(t *testing.T) {
		reset()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ua := r.Header.Get("User-Agent"); ua != httputil.UserAgent {
				t.Errorf("User-Agent = %q, want %q", ua, httputil.UserAgent)
			}
			w.Write([]byte(`{"stable_version":"25.12.6","oldstable_version":"24.10.8"}`))
		}))
		defer srv.Close()
		t.Setenv(config.ENV_OPENWRT_VERSIONS_URL, srv.URL)

		if err := refresh(); err != nil {
			t.Fatalf("refresh() = %v", err)
		}
		if got := LatestStable(); got != "25.12.6" {
			t.Errorf("LatestStable() = %q, want %q", got, "25.12.6")
		}
		rel := CurrentRelease()
		if rel.Stable != "25.12.6" || rel.OldStable != "24.10.8" || rel.Versions != nil {
			t.Errorf("CurrentRelease() = %+v, want stable+oldstable (no versions)", rel)
		}
	})

	t.Run("non-200", func(t *testing.T) {
		reset()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "nope", http.StatusNotFound)
		}))
		defer srv.Close()
		t.Setenv(config.ENV_OPENWRT_VERSIONS_URL, srv.URL)

		if err := refresh(); err == nil {
			t.Fatal("refresh() = nil, want error for non-200")
		}
		if got := LatestStable(); got != "" {
			t.Errorf("LatestStable() = %q, want empty after failed refresh", got)
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		reset()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`not json`))
		}))
		defer srv.Close()
		t.Setenv(config.ENV_OPENWRT_VERSIONS_URL, srv.URL)

		if err := refresh(); err == nil {
			t.Fatal("refresh() = nil, want error for invalid JSON")
		}
	})

	t.Run("missing stable_version", func(t *testing.T) {
		reset()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"oldstable_version":"24.10.8"}`))
		}))
		defer srv.Close()
		t.Setenv(config.ENV_OPENWRT_VERSIONS_URL, srv.URL)

		if err := refresh(); err == nil {
			t.Fatal("refresh() = nil, want error for missing stable_version")
		}
	})

	t.Run("unreachable", func(t *testing.T) {
		reset()
		t.Setenv(config.ENV_OPENWRT_VERSIONS_URL, "http://127.0.0.1:1")
		if err := refresh(); err == nil {
			t.Fatal("refresh() = nil, want error for unreachable URL")
		}
	})
}
