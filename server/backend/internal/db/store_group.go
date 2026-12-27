package db

import (
	"errors"
	"fmt"

	"gorm.io/gorm"

	"controller/internal/config"
	"controller/internal/types"
)

var (
	ErrMaxDepthExceeded = errors.New("max group nesting depth exceeded")
	ErrGroupHasChildren = errors.New("group has child groups")
	ErrGroupHasDevices  = errors.New("group has member devices")
	ErrGroupProtected   = errors.New("group is protected and cannot be deleted")
)

type DefaultGroupStore struct {
	DB *gorm.DB
}

// AddGroup always requires an existing parent - there is no code path here
// that creates a root group; that's seedDefaultGroups' job exclusively, at
// startup, once.
func (s *DefaultGroupStore) AddGroup(parentID int, prettyName string) (types.Group, error) {
	chain, err := groupChainToRoot(s.DB, parentID)
	if err != nil {
		return types.Group{}, err
	}
	if len(chain) >= config.MaxGroupDepth {
		return types.Group{}, ErrMaxDepthExceeded
	}

	g := types.Group{ParentID: &parentID, PrettyName: prettyName}
	if err := s.DB.Create(&g).Error; err != nil {
		return types.Group{}, err
	}
	return g, nil
}

// groupChainToRoot returns groupID's own row plus every ancestor up to the
// root, nearest-first. No recursive SQL (plain app-level logic), cheap since
// MaxGroupDepth bounds the walk. Shared by AddGroup's depth check and the
// settings inheritance resolvers.
func groupChainToRoot(db *gorm.DB, groupID int) ([]types.Group, error) {
	var g types.Group
	if err := db.First(&g, groupID).Error; err != nil {
		return nil, translateNotFound(err)
	}

	chain := []types.Group{g}
	cur := g
	for cur.ParentID != nil {
		// A fresh struct per iteration is deliberate: reusing `g` (with its
		// non-zero ID) makes GORM add that old ID as an extra implicit
		// condition, ANDed with the new one - silently matching nothing.
		var parent types.Group
		if err := db.First(&parent, *cur.ParentID).Error; err != nil {
			return nil, err
		}
		cur = parent
		chain = append(chain, parent)
		if len(chain) > config.MaxGroupDepth+1 {
			// No reparenting exists yet to create one, but fail loudly
			// rather than looping forever if a cycle ever does appear.
			return nil, fmt.Errorf("group tree depth exceeds sane bound - possible cycle at group id %d", parent.ID)
		}
	}
	return chain, nil
}

// ListDescendantGroupIDs returns groupID plus every descendant group - the
// mirror image of groupChainToRoot. Bounded by config.MaxGroupDepth's max
// tree depth, so cheap even as a multi-query BFS.
func (s *DefaultGroupStore) ListDescendantGroupIDs(groupID int) ([]int, error) {
	if _, err := s.GetGroupByID(groupID); err != nil {
		return nil, err
	}

	ids := []int{groupID}
	frontier := []int{groupID}
	for len(frontier) > 0 {
		var children []types.Group
		if err := s.DB.Where("parent_id IN ?", frontier).Find(&children).Error; err != nil {
			return nil, err
		}
		frontier = frontier[:0]
		for _, c := range children {
			ids = append(ids, c.ID)
			frontier = append(frontier, c.ID)
		}
	}
	return ids, nil
}

func (s *DefaultGroupStore) GetGroupByID(id int) (types.Group, error) {
	var g types.Group
	if err := s.DB.First(&g, id).Error; err != nil {
		return g, translateNotFound(err)
	}
	return g, nil
}

func (s *DefaultGroupStore) GetDefaultGroup() (types.Group, error) {
	var g types.Group
	if err := s.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		return g, translateNotFound(err)
	}
	return g, nil
}

func (s *DefaultGroupStore) ListGroups() ([]types.Group, error) {
	groups := []types.Group{}
	if err := s.DB.Order("id ASC").Find(&groups).Error; err != nil {
		return nil, err
	}
	return groups, nil
}

func (s *DefaultGroupStore) RenameGroup(id int, prettyName string) error {
	res := s.DB.Model(&types.Group{}).Where("id = ?", id).Update("pretty_name", prettyName)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// DeleteGroup checks protection first, unconditionally - "global"
// (ParentID == nil) and "default" (IsDefault) can never be deleted, even
// when empty, since the rooted-tree/every-device-in-a-group invariants
// depend on them always existing.
func (s *DefaultGroupStore) DeleteGroup(id int) error {
	var g types.Group
	if err := s.DB.First(&g, id).Error; err != nil {
		return translateNotFound(err)
	}
	if g.ParentID == nil || g.IsDefault {
		return ErrGroupProtected
	}

	var childCount int64
	if err := s.DB.Model(&types.Group{}).Where("parent_id = ?", id).Count(&childCount).Error; err != nil {
		return err
	}
	if childCount > 0 {
		return ErrGroupHasChildren
	}

	var deviceCount int64
	if err := s.DB.Model(&types.Device{}).Where("group_id = ?", id).Count(&deviceCount).Error; err != nil {
		return err
	}
	if deviceCount > 0 {
		return ErrGroupHasDevices
	}

	res := s.DB.Delete(&types.Group{}, id)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}
