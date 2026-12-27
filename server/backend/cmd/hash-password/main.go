// Command hash-password prints the Argon2 hash of a password, in internal/util.Argon2HashSecret's
// format - the value for OWC_INITIAL_ADMIN_PWD_HASH. Reads the password from stdin (never argv);
// normally invoked via scripts/hash-password.sh.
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
