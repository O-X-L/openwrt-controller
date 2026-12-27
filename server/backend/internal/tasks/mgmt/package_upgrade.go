package tasks_mgmt

import (
	"regexp"
	"strings"
)

const (
	// TASK_LABEL_PACKAGE_UPGRADE is the WebUI task-history label prefix for a
	// package_upgrade task - shown as "package-upgrade: <package>".
	TASK_LABEL_PACKAGE_UPGRADE = "package-upgrade"

	// PACKAGE_CONTROLLER_AGENT is the apk package name of the agent itself - the
	// only package whose upgrade is special-cased (it terminates the agent, so the
	// detached bootstrap upgrade is used - see PackageUpgradeCommandAgentUpgrade).
	PACKAGE_CONTROLLER_AGENT = "controller-agent"

	// PACKAGE_CONTROLLER_AGENT_BOOTSTRAP is the apk package name of the bootstrap
	// package (the reinstall/upgrade hook that survives sysupgrade). Not
	// version-pinned, so it is upgraded via the plain generic path like any other
	// package.
	PACKAGE_CONTROLLER_AGENT_BOOTSTRAP = "controller-agent-bootstrap"

	// packageUpgradePrefix is the fixed leading part of PackageUpgradeCommand's
	// output, so PackageUpgradeLabel can recover the package name from it.
	packageUpgradePrefix = "apk update >/dev/null && apk upgrade "
)

// apkPackageNameRe is the charset an apk package name may use: an initial
// alphanumeric followed by alphanumerics, '+', '_', '.' or '-'. Used to
// validate the user-supplied package name before it is interpolated into a shell
// command (defense-in-depth against command injection - the generic-task
// endpoint already trusts an admin, but a package name should never be able to
// smuggle shell metacharacters).
var apkPackageNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+_.-]*$`)

// ValidApkPackageName reports whether name is a well-formed apk package name
// (and thus safe to embed verbatim in the upgrade command).
func ValidApkPackageName(name string) bool {
	return apkPackageNameRe.MatchString(name)
}

// SplitPackageVersion splits an apk "name-version" string into name and version
// at the first '-' immediately followed by a digit (apk versions always start
// with a digit, so that '-' separates name from version even when either
// contains '-'). Returns "", "" for a string with no such separator.
func SplitPackageVersion(s string) (name, version string) {
	runes := []rune(s)
	for i := 0; i+1 < len(runes); i++ {
		if runes[i] == '-' && runes[i+1] >= '0' && runes[i+1] <= '9' {
			return string(runes[:i]), string(runes[i+1:])
		}
	}
	return "", ""
}

// PackageUpgradeCommand builds the plain apk-upgrade command for one package: a
// foreground `apk update && apk upgrade <pkg>` that reports its real exit code
// and output. Suitable for any package whose upgrade does not terminate the
// agent (everything except controller-agent - see PackageUpgradeCommandAgentUpgrade).
func PackageUpgradeCommand(pkg string) string {
	return packageUpgradePrefix + pkg
}

// PackageUpgradeLabel recovers the apk package a package_upgrade command
// upgrades: PACKAGE_CONTROLLER_AGENT for the bootstrap entry point (plain or
// chained), the package suffix for the generated apk command, or "" for anything
// else. The WebUI task history uses it to show "package-upgrade: <pkg>" without
// shipping a dead package field to the device.
func PackageUpgradeLabel(cmd string) string {
	if cmd == PackageUpgradeCommandAgentUpgrade() || cmd == PackageUpgradeCommandAgentUpgradeChained() {
		return PACKAGE_CONTROLLER_AGENT
	}
	if strings.HasPrefix(cmd, packageUpgradePrefix) {
		return strings.TrimPrefix(cmd, packageUpgradePrefix)
	}
	return ""
}

// PackageUpgradeCommandAgentUpgrade builds the command that upgrades the
// controller-agent package itself. Upgrading it replaces the very binary running
// the command, so the backend does not inline any apk shell here: it delegates
// to the bootstrap package's on-demand entry point, which (under procd, in its
// own process group) stops the agent, runs the apk upgrade and starts it again.
// The command returns once procd has accepted the launch - the outcome is
// observed from the agent's version when it reconnects.
func PackageUpgradeCommandAgentUpgrade() string {
	return "/etc/init.d/controller-agent-bootstrap upgrade"
}

// PackageUpgradeCommandAgentUpgradeChained first upgrades the bootstrap package
// in the foreground (safe - it does not terminate the agent) and, only if that
// succeeded, launches the agent upgrade via PackageUpgradeCommandAgentUpgrade.
// Used unless the device's bootstrap is definitely current: the entry point that
// stops and restarts the agent is then itself the newest version before it runs -
// and devices whose bootstrap predates the `upgrade` action get it first.
func PackageUpgradeCommandAgentUpgradeChained() string {
	return PackageUpgradeCommand(PACKAGE_CONTROLLER_AGENT_BOOTSTRAP) + " && " + PackageUpgradeCommandAgentUpgrade()
}
