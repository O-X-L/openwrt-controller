package util

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

// ReadPassword reads a single line from stdin and returns it without the
// trailing newline. Passwords are deliberately read from stdin only - never a
// command-line argument - so they can't land in shell history or `ps` output.
// Shared by the cmd/hash-password and cmd/admin-password-reset helpers.
func ReadPassword(stdin io.Reader) (string, error) {
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no password provided")
	}
	return strings.TrimSuffix(line, "\n"), nil
}
