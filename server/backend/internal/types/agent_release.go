package types

import "time"

// AgentRelease is a singleton (id 1) caching the newest controller-agent and
// controller-agent-bootstrap versions the controller has confirmed exist in the
// apk repo. A derived cache written by internal/agent's version-discovery job -
// not an operator setting - growing only toward the repo's newest version.
type AgentRelease struct {
	ID int `json:"-" gorm:"column:id;primaryKey"`

	// LatestVersion is the full "major.minor.patch" controller-agent version the
	// job has confirmed (on the ExpectedVersion line).
	LatestVersion string `json:"latest_version" gorm:"column:latest_version;not null;default:''"`

	// BootstrapVersion is the newest controller-agent-bootstrap version the job
	// has confirmed (any version - the bootstrap is not version-pinned).
	BootstrapVersion string `json:"bootstrap_version" gorm:"column:bootstrap_version;not null;default:''"`

	// UpdatedAt is when this row was last written.
	UpdatedAt time.Time `json:"updated_at" gorm:"column:updated_at"`
}
