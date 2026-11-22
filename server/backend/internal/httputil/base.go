// Package httputil holds small HTTP helpers shared between the apiserver
// package and its route sub-packages (device, task) - kept separate from
// apiserver itself to avoid an import cycle (apiserver imports device/task
// to wire routes; device/task need these helpers too).
package httputil

import (
	"net/http"
	"strconv"
)

// IntPathValue parses the given net/http path-pattern wildcard as an int.
func IntPathValue(r *http.Request, name string) (int, error) {
	return strconv.Atoi(r.PathValue(name))
}
