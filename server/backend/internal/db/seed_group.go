package db

import (
	"errors"
	"fmt"

	"gorm.io/gorm"

	"controller/internal/types"
)

// seedDefaultGroups idempotently ensures the two structurally-required groups
// exist: "global" (tree root, ParentID nil) and "default" (its child,
// IsDefault true - every device that doesn't specify a group at onboarding
// lands here, see InitDB's post-migrate backfill). Both are permanently
// undeletable (store_group.go's DeleteGroup).
//
// Called once at every startup (see InitDB) - check-then-create rather than
// a DB-level uniqueness guard, fine given the single-binary/single-execution
// model (Vision.md's "Example Flow"): no concurrent second instance races it.
func seedDefaultGroups(gormDB *gorm.DB) (types.Group, error) {
	var global types.Group
	err := gormDB.Where("parent_id IS NULL").First(&global).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		global = types.Group{PrettyName: "Global"}
		if err = gormDB.Create(&global).Error; err != nil {
			return types.Group{}, fmt.Errorf("failed to seed root group: %w", err)
		}
	case err != nil:
		return types.Group{}, fmt.Errorf("failed to look up root group: %w", err)
	}

	var def types.Group
	err = gormDB.Where("is_default = ?", true).First(&def).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		def = types.Group{ParentID: &global.ID, PrettyName: "Default", IsDefault: true}
		if err = gormDB.Create(&def).Error; err != nil {
			return types.Group{}, fmt.Errorf("failed to seed default group: %w", err)
		}
	case err != nil:
		return types.Group{}, fmt.Errorf("failed to look up default group: %w", err)
	}

	return def, nil
}
