package db

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"controller/internal/types"
)

// agentReleaseID is the fixed primary key of the one-and-only AgentRelease row.
const agentReleaseID = 1

type DefaultAgentReleaseStore struct {
	DB *gorm.DB
}

// GetAgentRelease returns the cached latest agent version, or ErrNotFound if
// the discovery job has never confirmed one.
func (s *DefaultAgentReleaseStore) GetAgentRelease() (types.AgentRelease, error) {
	var r types.AgentRelease
	if err := s.DB.First(&r, agentReleaseID).Error; err != nil {
		return r, translateNotFound(err)
	}
	return r, nil
}

// UpsertAgentVersion records the newly-confirmed controller-agent version,
// creating the singleton row on first write or advancing it in place.
func (s *DefaultAgentReleaseStore) UpsertAgentVersion(version string) error {
	return s.upsertField("latest_version", version)
}

// UpsertBootstrapVersion records the newly-confirmed controller-agent-bootstrap
// version, creating the singleton row on first write or advancing it in place.
func (s *DefaultAgentReleaseStore) UpsertBootstrapVersion(version string) error {
	return s.upsertField("bootstrap_version", version)
}

// upsertField sets one column on the single AgentRelease row, creating the row
// if it doesn't exist yet.
func (s *DefaultAgentReleaseStore) upsertField(column, value string) error {
	now := time.Now().UTC()
	fields := map[string]any{column: value, "updated_at": now}

	var existing types.AgentRelease
	err := s.DB.First(&existing, agentReleaseID).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		fields["id"] = agentReleaseID
		return s.DB.Model(&types.AgentRelease{}).Create(fields).Error
	case err != nil:
		return err
	}
	return s.DB.Model(&existing).Updates(fields).Error
}
