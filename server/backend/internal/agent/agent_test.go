package agent

import "testing"

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in      string
		wantOK  bool
		wantVer semver
	}{
		{"1.2.0", true, semver{1, 2, 0}},
		{"1.1.1", true, semver{1, 1, 1}},
		{"1.1.0", true, semver{1, 1, 0}},
		{"1.2", true, semver{1, 2, 0}},
		{"2", true, semver{2, 0, 0}},
		{"1.2.0-r1", true, semver{1, 2, 0}},
		{"", false, semver{}},
		{"garbage", false, semver{}},
		{"1.x.0", false, semver{}},
		{"1.2.3.4", false, semver{}},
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
	cases := []struct {
		device   string
		expected string
		want     Status
	}{
		{"1.2.0", "1.2.0", StatusUpToDate},
		{"1.2.0-r1", "1.2.0", StatusUpToDate},
		{"1.2.3", "1.2.0", StatusUpToDate}, // ahead (unusual)
		{"1.3.0", "1.2.0", StatusUpToDate}, // ahead on the minor

		{"2.0.0", "1.2.0", StatusUnsupported}, // ahead on the major

		{"1.2.1", "1.2.3", StatusUpdateAvailable},
		{"1.2.0", "1.2.1", StatusUpdateAvailable},

		{"1.1.9", "1.2.0", StatusOutdated},
		{"1.0.0", "1.2.0", StatusOutdated},

		{"0.9.0", "1.2.0", StatusVeryOld},
		{"0.1.0", "1.2.0", StatusVeryOld},

		{"", "1.2.0", StatusUnknown},
		{"garbage", "1.2.0", StatusUnknown},
		{"1.2.0", "", StatusUnknown},
		{"1.2.0", "garbage", StatusUnknown},
	}
	for _, c := range cases {
		if got := classify(c.device, c.expected); got != c.want {
			t.Errorf("classify(%q, %q) = %q, want %q", c.device, c.expected, got, c.want)
		}
	}
}

func TestSupportsApkPin(t *testing.T) {
	cases := []struct {
		version string
		want    bool
	}{
		{"1.3.2", true},
		{"1.3.0", true},
		{"1.2.0", true},
		{"1.2.9", true},
		{"2.0.0", true},
		{"1.1.1", false},
		{"1.1.0", false},
		{"1.0.0", false},
		{"0.9.0", false},
		{"", false},
		{"garbage", false},
	}
	for _, c := range cases {
		if got := SupportsApkPin(c.version); got != c.want {
			t.Errorf("SupportsApkPin(%q) = %v, want %v", c.version, got, c.want)
		}
	}
}

func TestClassifyAgainstExpected(t *testing.T) {
	// Sanity-check the tiers that can occur against the fixed constant.
	if got := Classify(ExpectedVersion); got != StatusUpToDate {
		t.Errorf("Classify(ExpectedVersion) = %q, want %q", got, StatusUpToDate)
	}
	if got := Classify("1.1.1"); got != StatusOutdated {
		t.Errorf("Classify(\"1.1.1\") = %q, want %q", got, StatusOutdated)
	}
	if got := Classify("0.9.0"); got != StatusVeryOld {
		t.Errorf("Classify(\"0.9.0\") = %q, want %q", got, StatusVeryOld)
	}
	if got := Classify("2.0.0"); got != StatusUnsupported {
		t.Errorf("Classify(\"2.0.0\") = %q, want %q", got, StatusUnsupported)
	}
	if got := Classify(""); got != StatusUnknown {
		t.Errorf("Classify(\"\") = %q, want %q", got, StatusUnknown)
	}
}

func TestClassifyBootstrap(t *testing.T) {
	defer resetLatest(t)

	// Before discovery, no bootstrap latest -> unknown.
	if got := ClassifyBootstrap("1.0.0"); got != StatusUnknown {
		t.Errorf("ClassifyBootstrap with no latest = %q, want %q", got, StatusUnknown)
	}

	SetLatestBootstrap("1.0.1")
	if got := ClassifyBootstrap("1.0.1"); got != StatusUpToDate {
		t.Errorf("ClassifyBootstrap(1.0.1) = %q, want %q", got, StatusUpToDate)
	}
	if got := ClassifyBootstrap("1.0.2"); got != StatusUpToDate {
		t.Errorf("ClassifyBootstrap(1.0.2, ahead) = %q, want %q", got, StatusUpToDate)
	}
	if got := ClassifyBootstrap("1.0.0"); got != StatusUpdateAvailable {
		t.Errorf("ClassifyBootstrap(1.0.0) = %q, want %q", got, StatusUpdateAvailable)
	}
	if got := ClassifyBootstrap(""); got != StatusUnknown {
		t.Errorf("ClassifyBootstrap(\"\") = %q, want %q", got, StatusUnknown)
	}
	if got := ClassifyBootstrap("garbage"); got != StatusUnknown {
		t.Errorf("ClassifyBootstrap(garbage) = %q, want %q", got, StatusUnknown)
	}
}

func TestBootstrapUpToDate(t *testing.T) {
	defer resetLatest(t)

	// No discovery yet -> not definitely current.
	if BootstrapUpToDate("1.0.1") {
		t.Error("BootstrapUpToDate with no latest = true, want false")
	}

	SetLatestBootstrap("1.0.1")
	if !BootstrapUpToDate("1.0.1") {
		t.Error("BootstrapUpToDate(1.0.1) = false, want true (current)")
	}
	if !BootstrapUpToDate("1.0.2") {
		t.Error("BootstrapUpToDate(1.0.2, ahead) = false, want true")
	}
	if BootstrapUpToDate("1.0.0") {
		t.Error("BootstrapUpToDate(1.0.0) = true, want false (behind)")
	}
	// Unreported/invalid versions are treated conservatively: not current.
	if BootstrapUpToDate("") {
		t.Error("BootstrapUpToDate(\"\") = true, want false")
	}
	if BootstrapUpToDate("garbage") {
		t.Error("BootstrapUpToDate(garbage) = true, want false")
	}
}
