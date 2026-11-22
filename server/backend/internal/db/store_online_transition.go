package db

import (
	"time"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultOnlineTransitionStore struct {
	DB *gorm.DB
}

// ListOnlineTransitions returns every transition for deviceID overlapping
// [from, to) - see db.OnlineTransitionStore's doc comment for the overlap
// semantics (a still-open transition always matches, regardless of to).
func (s *DefaultOnlineTransitionStore) ListOnlineTransitions(deviceID int, from, to time.Time) ([]types.OnlineTransition, error) {
	transitions := []types.OnlineTransition{}
	if err := s.DB.Where(
		"device_id = ? AND went_offline_at < ? AND (came_back_online_at IS NULL OR came_back_online_at >= ?)",
		deviceID, to.UTC(), from.UTC(),
	).Order("went_offline_at ASC").Find(&transitions).Error; err != nil {
		return nil, err
	}
	return transitions, nil
}

// DeleteOnlineTransitionsOlderThan purges only closed transitions (see
// db.OnlineTransitionStore's doc comment for why an open one is never
// touched here).
func (s *DefaultOnlineTransitionStore) DeleteOnlineTransitionsOlderThan(cutoff time.Time) (int64, error) {
	res := s.DB.Where("came_back_online_at IS NOT NULL AND came_back_online_at < ?", cutoff.UTC()).
		Delete(&types.OnlineTransition{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
