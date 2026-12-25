package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp env-file: %v", err)
	}
	return path
}

func TestLoadEnvFileSetsUnsetVariables(t *testing.T) {
	const key = "OWC_TEST_ENVFILE_UNSET"
	os.Unsetenv(key)
	t.Cleanup(func() { os.Unsetenv(key) })

	if err := loadEnvFile(writeEnvFile(t, "# comment\n\n"+key+"=hello\n")); err != nil {
		t.Fatalf("loadEnvFile: %v", err)
	}
	if got := os.Getenv(key); got != "hello" {
		t.Errorf("expected %s=hello, got %q", key, got)
	}
}

func TestLoadEnvFileDoesNotOverrideExisting(t *testing.T) {
	const key = "OWC_TEST_ENVFILE_EXISTING"
	t.Setenv(key, "from-env")

	if err := loadEnvFile(writeEnvFile(t, key+"=from-file\n")); err != nil {
		t.Fatalf("loadEnvFile: %v", err)
	}
	if got := os.Getenv(key); got != "from-env" {
		t.Errorf("expected the existing %s=from-env to win, got %q", key, got)
	}
}

func TestLoadEnvFileSkipsMalformedLines(t *testing.T) {
	const key = "OWC_TEST_ENVFILE_MALFORMED"
	os.Unsetenv(key)
	t.Cleanup(func() { os.Unsetenv(key) })

	content := "no-equals-sign-here\n" + key + "=ok\n" + "=value-without-key\n"
	if err := loadEnvFile(writeEnvFile(t, content)); err != nil {
		t.Fatalf("loadEnvFile: %v", err)
	}
	if got := os.Getenv(key); got != "ok" {
		t.Errorf("expected %s=ok, got %q", key, got)
	}
}

func TestLoadEnvFileMissingFile(t *testing.T) {
	if err := loadEnvFile(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected an error for a missing env-file")
	}
}

func TestLoadEnvFileFromArgs(t *testing.T) {
	const key = "OWC_TEST_ENVFILE_ARGS"
	os.Unsetenv(key)
	t.Cleanup(func() { os.Unsetenv(key) })

	path := writeEnvFile(t, key+"=fromfile\n")
	if err := loadEnvFileFromArgs([]string{"--config", path}); err != nil {
		t.Fatalf("loadEnvFileFromArgs: %v", err)
	}
	if got := os.Getenv(key); got != "fromfile" {
		t.Errorf("expected %s=fromfile, got %q", key, got)
	}
}

func TestLoadEnvFileFromArgsShortFlag(t *testing.T) {
	const key = "OWC_TEST_ENVFILE_ARGS_SHORT"
	os.Unsetenv(key)
	t.Cleanup(func() { os.Unsetenv(key) })

	path := writeEnvFile(t, key+"=fromfile\n")
	if err := loadEnvFileFromArgs([]string{"-c", path}); err != nil {
		t.Fatalf("loadEnvFileFromArgs: %v", err)
	}
	if got := os.Getenv(key); got != "fromfile" {
		t.Errorf("expected %s=fromfile, got %q", key, got)
	}
}

func TestLoadEnvFileFromArgsEqualsForm(t *testing.T) {
	const key = "OWC_TEST_ENVFILE_ARGS_EQ"
	os.Unsetenv(key)
	t.Cleanup(func() { os.Unsetenv(key) })

	path := writeEnvFile(t, key+"=fromfile\n")
	if err := loadEnvFileFromArgs([]string{"--config=" + path}); err != nil {
		t.Fatalf("loadEnvFileFromArgs: %v", err)
	}
	if got := os.Getenv(key); got != "fromfile" {
		t.Errorf("expected %s=fromfile, got %q", key, got)
	}
}

func TestLoadEnvFileFromArgsNoFlagIsNoop(t *testing.T) {
	if err := loadEnvFileFromArgs([]string{"--version"}); err != nil {
		t.Fatalf("no config flag should be a no-op, got %v", err)
	}
}

func TestLoadEnvFileFromArgsMissingPath(t *testing.T) {
	if err := loadEnvFileFromArgs([]string{"--config"}); err == nil {
		t.Fatal("expected an error when --config has no value")
	}
}
