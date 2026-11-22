// Command hash-password prints the Argon2 hash of a password, in the exact
// string format internal/util.Argon2HashSecret produces - the value to put in
// OWC_INITIAL_ADMIN_PWD_HASH. It reads the password from stdin (never a
// command-line argument) and is normally invoked via scripts/hash-password.sh,
// which prompts with echo hidden.
package main

import (
	"fmt"
	"os"

	"controller/internal/util"
)

func main() {
	password, err := util.ReadPassword(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	hash, err := util.Argon2HashSecret(password)
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to hash password:", err)
		os.Exit(1)
	}
	fmt.Println(hash)
}
