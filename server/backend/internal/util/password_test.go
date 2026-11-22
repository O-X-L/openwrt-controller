package util

import (
	"strings"
	"testing"
)

func TestReadPasswordFromStdin(t *testing.T) {
	got, err := ReadPassword(strings.NewReader("secret\n"))
	if err != nil {
		t.Fatalf("ReadPassword failed: %v", err)
	}
	if got != "secret" {
		t.Errorf("ReadPassword = %q, want %q", got, "secret")
	}
}

func TestReadPasswordNoInput(t *testing.T) {
	if _, err := ReadPassword(strings.NewReader("")); err == nil {
		t.Errorf("expected an error with empty stdin")
	}
}
