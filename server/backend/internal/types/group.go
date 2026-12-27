package types

import "time"

// Group is a node in the single-parent device-organization tree (Roadmap.md B5;
// Vision.md's nested-group config inheritance isn't implemented yet - just the
// tree). Doubles as the GORM model for "groups", same style as Device: explicit
// gorm tags, no declared relations.
//
// Two groups are auto-created at startup (see internal/db.seedDefaultGroups)
// and are permanently undeletable:
//   - "global": the root, identified structurally as the one row with
//     ParentID == nil.
//   - "default": where devices without a group at onboarding land; identified
//     by IsDefault (not name), so renaming PrettyName can't break the lookup.
type Group struct {
	ID         int       `json:"id" gorm:"column:id;primaryKey"`
	ParentID   *int      `json:"parent_id" gorm:"column:parent_id;index"`
	PrettyName string    `json:"pretty_name" gorm:"column:pretty_name;not null"`
	IsDefault  bool      `json:"is_default" gorm:"column:is_default;not null;default:false"`
	CreatedAt  time.Time `json:"created_at" gorm:"column:created_at"`

	// Overrides lists the settings categories this group itself overrides (has
	// its own row): "general", "network", "system", "ssh", "wireless". Computed
	// on read by the group list endpoint, never stored (gorm:"-").
	Overrides []string `json:"overrides,omitempty" gorm:"-"`
}
