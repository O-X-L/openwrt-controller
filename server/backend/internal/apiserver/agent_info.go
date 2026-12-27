package apiserver

import (
	"encoding/json"
	"net/http"

	agentinfo "controller/internal/agent"
)

// handleAgentInfo serves GET /api/agent: expected_version is the agent
// compatibility line (internal/agent.ExpectedVersion); latest_version is the
// newest patch in that line the version-discovery job has confirmed in the apk
// repo, and latest_bootstrap_version the newest bootstrap version (both empty
// until first discovery).
func handleAgentInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"expected_version":         agentinfo.ExpectedVersion,
		"latest_version":           agentinfo.LatestVersion(),
		"latest_bootstrap_version": agentinfo.LatestBootstrapVersion(),
	})
}
