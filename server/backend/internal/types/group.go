package types

import "time"

// Group is a node in the single-parent device-organization tree
// (Roadmap.md's B5, Vision.md's nested-group config inheritance - not
// implemented yet, this is just the tree itself). Doubles as the GORM model
// for the "groups" table, same style as Device: explicit gorm column tags,
// no declared relations.
//
// Two groups are auto-created at startup (see internal/db.seedDefaultGroups)
// and are permanently undeletable:
//   - "global": the tree root, identified structurally as the one row with
//     ParentID == nil - never has a parent, unlike every other group.
//   - "default": every device that doesn't specify a group at onboarding
//     lands here. Identified by IsDefault == true rather than by name, so
//     renaming its PrettyName can never break that lookup.
type Group struct {
	ID         int       `json:"id" gorm:"column:id;primaryKey"`
	ParentID   *int      `json:"parent_id" gorm:"column:parent_id;index"`
	PrettyName string    `json:"pretty_name" gorm:"column:pretty_name;not null"`
	IsDefault  bool      `json:"is_default" gorm:"column:is_default;not null;default:false"`
	CreatedAt  time.Time `json:"created_at" gorm:"column:created_at"`

	// Overrides lists the settings categories this group itself overrides
	// (has its own settings row): "general", "network", "system", "ssh",
	// "wireless".
	// Computed on read by the group list endpoint (apiserver/group), never
	// stored - matching Device.SSIDs' gorm:"-" pattern.
	Overrides []string `json:"overrides,omitempty" gorm:"-"`
}
