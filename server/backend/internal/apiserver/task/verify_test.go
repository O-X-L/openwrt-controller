package task

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runVerify executes verifyCommands() the way the agent does - each command
// in its own `sh -c`, in order, stopping at the first failure - with stub
// uci/ping/sleep binaries first in PATH. It returns the combined output and
// whether every command succeeded. A shell variable set by one command is
// not visible to the next, which is exactly what this mirrors.
func runVerify(t *testing.T, uciOutput string, pingOK bool) (string, bool) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh available")
	}

	dir := t.TempDir()
	stub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("uci", `[ -n "`+uciOutput+`" ] && echo "`+uciOutput+`"; [ -n "`+uciOutput+`" ]`)
	if pingOK {
		stub("ping", `echo "$@" >> "`+filepath.Join(dir, "ping.log")+`"; exit 0`)
	} else {
		stub("ping", `echo "$@" >> "`+filepath.Join(dir, "ping.log")+`"; exit 1`)
	}
	stub("sleep", "exit 0") // the retry loop must not make the test slow

	var out strings.Builder
	for _, command := range verifyCommands(false, 0) {
		cmd := exec.Command("sh", "-c", command)
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		b, err := cmd.CombinedOutput()
		out.Write(b)
		if err != nil {
			return out.String(), false
		}
	}

	if pingOK {
		if log, _ := os.ReadFile(filepath.Join(dir, "ping.log")); !strings.Contains(string(log), uciOutput) {
			t.Errorf("the controller-agent's configured server %q was not what got pinged: %q", uciOutput, log)
		}
	}
	return out.String(), true
}

func TestVerifyPassesWhenTheConfiguredServerAnswers(t *testing.T) {
	// runVerify also asserts (via the ping stub's log) that the agent's
	// configured server - not some hardcoded host - is what got pinged.
	out, ok := runVerify(t, "10.0.0.1", true)
	if !ok {
		t.Fatalf("verification must pass when the server answers, output: %q", out)
	}
	if !strings.Contains(out, "ok") {
		t.Errorf("a successful ping should print 'ok' for the WebUI, got %q", out)
	}
}

func TestVerifyFailsWhenTheServerIsUnreachable(t *testing.T) {
	out, ok := runVerify(t, "10.0.0.1", false)
	if ok {
		t.Fatalf("verification must fail when the server never answers")
	}
	if !strings.Contains(out, "controller 10.0.0.1 unreachable") {
		t.Errorf("the failure must name the server (not an empty one), got %q", out)
	}
}

func TestVerifyFailsWhenNoServerIsConfigured(t *testing.T) {
	out, ok := runVerify(t, "", true)
	if ok {
		t.Fatalf("verification must fail without a configured server")
	}
	if !strings.Contains(out, "no controller-agent server configured") {
		t.Errorf("unexpected output %q", out)
	}
}

// The regression this file exists for: verifyCommands used to be two
// commands, the second pinging a variable only the first one had set - in the
// agent's separate shells it was empty, so every config update failed
// verification and was rolled back.
func TestVerifyDoesNotDependOnStateBetweenCommands(t *testing.T) {
	for i, command := range verifyCommands(true, 1) {
		if strings.Contains(command, `"$h"`) && !strings.Contains(command, "h=$(") {
			t.Errorf("command %d uses $h without setting it itself: %s", i, command)
		}
	}
}

func TestVerifyCommandsIncludesWifiOnlyForAP(t *testing.T) {
	if got := len(verifyCommands(true, 1)); got != 2 {
		t.Errorf("an AP model gets 2 verify commands (ping + wifi), got %d", got)
	}
	if got := len(verifyCommands(false, 0)); got != 1 {
		t.Errorf("a non-AP model gets 1 verify command (ping only), got %d", got)
	}
}

func TestVerifyCommandWifiLoaded(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh available")
	}

	run := func(expected int, recentlyDeployed bool, iwinfoBody string) (string, bool) {
		dir := t.TempDir()
		stub := func(name, body string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if recentlyDeployed {
			stub("find", "echo /etc/config/wireless; exit 0")
		} else {
			stub("find", "exit 0")
		}
		stub("iwinfo", iwinfoBody)
		stub("sleep", "exit 0")

		cmd := exec.Command("sh", "-c", verifyCommandWifiLoaded(expected))
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		b, err := cmd.CombinedOutput()
		return string(b), err == nil
	}

	// Not recently deployed (the agent's pre-update health check): the running
	// config is the old one, so the count check must be skipped and pass.
	if out, ok := run(3, false, "exit 1"); !ok {
		t.Fatalf("verification must pass (skip) when the wireless config was not recently deployed, got %q", out)
	}

	// Recently deployed and all expected SSIDs up: passes (and prints ok).
	if out, ok := run(1, true, "cat <<'EOF'\nESSID: \"Office\"\nEOF"); !ok {
		t.Fatalf("verification must pass when the expected SSID count is up, got %q", out)
	} else if !strings.Contains(out, "ok") {
		t.Errorf("a successful wifi check should print 'ok' for the WebUI, got %q", out)
	}

	// Recently deployed and nothing up: the expected count is 1 but iwinfo
	// reports 0 -> fail, naming the counts.
	if out, ok := run(1, true, "exit 0"); ok {
		t.Fatalf("verification must fail when no SSID is up, got %q", out)
	} else if !strings.Contains(out, "expected 1, got 0") {
		t.Errorf("the failure should report the expected vs loaded count, got %q", out)
	}
}
