package apiserver

import (
	"encoding/json"
	"net/http"

	agentinfo "controller/internal/agent"
)

// handleAgentInfo serves GET /api/agent: the controller-agent package version
// this controller release expects devices to run - the "should-be" version
// the WebUI shows when describing a device's agent-version status. A build
// constant (see internal/agent.ExpectedVersion), so it is never empty.
func handleAgentInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"expected_version": agentinfo.ExpectedVersion,
	})
}
