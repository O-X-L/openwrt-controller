package tasks_mgmt

import (
	"strings"
	"testing"
)

func TestPackageUpgradeCommand(t *testing.T) {
	if got := PackageUpgradeCommand("some-lib"); got != "apk update >/dev/null && apk upgrade some-lib" {
		t.Errorf("expected the plain apk upgrade command, got %q", got)
	}
}

func TestPackageUpgradeCommandAgentUpgrade(t *testing.T) {
	if got := PackageUpgradeCommandAgentUpgrade(); got != "/etc/init.d/controller-agent-bootstrap upgrade" {
		t.Errorf("expected the bootstrap's upgrade entry point, got %q", got)
	}
}

func TestPackageUpgradeCommandAgentUpgradeChained(t *testing.T) {
	want := "apk update >/dev/null && apk upgrade controller-agent-bootstrap && /etc/init.d/controller-agent-bootstrap upgrade"
	if got := PackageUpgradeCommandAgentUpgradeChained(); got != want {
		t.Errorf("expected the bootstrap upgrade chained before the agent upgrade, got %q", got)
	}
}

func TestPackageUpgradeLabel(t *testing.T) {
	if got := PackageUpgradeLabel(PackageUpgradeCommandAgentUpgrade()); got != PACKAGE_CONTROLLER_AGENT {
		t.Errorf("the agent entry point maps to %q, got %q", PACKAGE_CONTROLLER_AGENT, got)
	}
	if got := PackageUpgradeLabel(PackageUpgradeCommandAgentUpgradeChained()); got != PACKAGE_CONTROLLER_AGENT {
		t.Errorf("the chained agent upgrade maps to %q, got %q", PACKAGE_CONTROLLER_AGENT, got)
	}
	if got := PackageUpgradeLabel(PackageUpgradeCommand("some-lib")); got != "some-lib" {
		t.Errorf("a generic upgrade recovers its package, got %q", got)
	}
	if got := PackageUpgradeLabel("echo hi"); got != "" {
		t.Errorf("a non-package-upgrade command has no label, got %q", got)
	}
}

func TestValidApkPackageName(t *testing.T) {
	for _, valid := range []string{
		"controller-agent",
		"controller-agent-bootstrap",
		"foo.bar",
		"foo_bar",
		"foo+bar",
		"a1",
		"libc6.5",
	} {
		if !ValidApkPackageName(valid) {
			t.Errorf("expected %q to be valid", valid)
		}
	}
	for _, invalid := range []string{
		"",
		"foo bar",
		"foo;rm -rf /",
		"foo&&reboot",
		"-foo",
		"foo/bar",
		"foo$(id)",
		"foo`id`",
		"foo|bar",
	} {
		if ValidApkPackageName(invalid) {
			t.Errorf("expected %q to be invalid", invalid)
		}
	}
}

// A well-formed name must not contain anything that could smuggle shell
// metacharacters into the generated upgrade command.
func TestValidApkPackageNameRejectsShellMetacharacters(t *testing.T) {
	for _, s := range []string{";", "&", "|", "`", "$(", " ", "\n", ">", "<"} {
		if strings.ContainsAny(s, ";|&`$ \n><") && ValidApkPackageName("foo"+s+"bar") {
			t.Errorf("expected %q to be rejected", "foo"+s+"bar")
		}
	}
}
