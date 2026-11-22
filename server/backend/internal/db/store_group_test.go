package db

import (
	"testing"

	"controller/internal/config"
)

// globalAndDefault returns the seeded root ("global", ParentID nil) and
// default (IsDefault) groups by looking them up through ListGroups, which
// exercises that method along the way.
func globalAndDefault(t *testing.T, store *DefaultGroupStore) (global, def struct{ ID int }) {
	t.Helper()
	groups, err := store.ListGroups()
	if err != nil {
		t.Fatalf("failed to list groups: %v", err)
	}
	for _, g := range groups {
		if g.ParentID == nil {
			global.ID = g.ID
		}
		if g.IsDefault {
			def.ID = g.ID
		}
	}
	if global.ID == 0 || def.ID == 0 {
		t.Fatalf("expected both a root and a default group to be seeded, got %+v", groups)
	}
	return global, def
}

func TestSeedDefaultGroupsCreatesExactlyGlobalAndDefault(t *testing.T) {
	store := newTestGroupStore(t)

	groups, err := store.ListGroups()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected exactly 2 seeded groups, got %d: %+v", len(groups), groups)
	}

	global, def := globalAndDefault(t, store)
	defGroup, err := store.GetGroupByID(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if defGroup.ParentID == nil || *defGroup.ParentID != global.ID {
		t.Errorf("expected default's parent to be global (%d), got %+v", global.ID, defGroup.ParentID)
	}
}

func TestSeedDefaultGroupsIsIdempotent(t *testing.T) {
	store := newTestGroupStore(t)

	if _, err := seedDefaultGroups(store.DB); err != nil {
		t.Fatalf("unexpected error re-seeding: %v", err)
	}

	groups, err := store.ListGroups()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected re-seeding to be a no-op, got %d groups: %+v", len(groups), groups)
	}
}

func TestGetDefaultGroup(t *testing.T) {
	store := newTestGroupStore(t)
	_, def := globalAndDefault(t, store)

	g, err := store.GetDefaultGroup()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g.ID != def.ID || !g.IsDefault {
		t.Errorf("unexpected default group: %+v", g)
	}
}

func TestAddGroupSuccess(t *testing.T) {
	store := newTestGroupStore(t)
	_, def := globalAndDefault(t, store)

	g, err := store.AddGroup(def.ID, "Building A")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g.ID == 0 || g.PrettyName != "Building A" || g.ParentID == nil || *g.ParentID != def.ID {
		t.Errorf("unexpected group: %+v", g)
	}
}

func TestAddGroupUnknownParentReturnsNotFound(t *testing.T) {
	store := newTestGroupStore(t)

	if _, err := store.AddGroup(999, "Orphan"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

// global=1, default=2 (its child) - config.MaxGroupDepth (10) leaves 8 more
// levels below default before AddGroup must start rejecting.
func TestAddGroupEnforcesMaxDepth(t *testing.T) {
	store := newTestGroupStore(t)
	_, def := globalAndDefault(t, store)

	parentID := def.ID
	for i := 0; i < config.MaxGroupDepth-2; i++ {
		g, err := store.AddGroup(parentID, "Level")
		if err != nil {
			t.Fatalf("unexpected error creating level %d: %v", i, err)
		}
		parentID = g.ID
	}

	if _, err := store.AddGroup(parentID, "TooDeep"); err != ErrMaxDepthExceeded {
		t.Fatalf("expected ErrMaxDepthExceeded, got %v", err)
	}
}

func TestGetGroupByIDNotFound(t *testing.T) {
	store := newTestGroupStore(t)

	if _, err := store.GetGroupByID(999); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestRenameGroupSuccess(t *testing.T) {
	store := newTestGroupStore(t)
	_, def := globalAndDefault(t, store)
	g, err := store.AddGroup(def.ID, "Building A")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := store.RenameGroup(g.ID, "Building B"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetGroupByID(g.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.PrettyName != "Building B" {
		t.Errorf("expected renamed group, got %+v", got)
	}
}

func TestRenameGroupNotFound(t *testing.T) {
	store := newTestGroupStore(t)

	if err := store.RenameGroup(999, "Whatever"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestDeleteGroupNotFound(t *testing.T) {
	store := newTestGroupStore(t)

	if err := store.DeleteGroup(999); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestDeleteGroupBlockedForGlobal(t *testing.T) {
	store := newTestGroupStore(t)
	global, _ := globalAndDefault(t, store)

	if err := store.DeleteGroup(global.ID); err != ErrGroupProtected {
		t.Fatalf("expected ErrGroupProtected, got %v", err)
	}
}

// The default group is protected even when nothing is a member of it yet -
// this is checked unconditionally, before the has-children/has-devices
// checks, and must never depend on those checks alone.
func TestDeleteGroupBlockedForDefaultEvenWhenEmpty(t *testing.T) {
	store := newTestGroupStore(t)
	_, def := globalAndDefault(t, store)

	if err := store.DeleteGroup(def.ID); err != ErrGroupProtected {
		t.Fatalf("expected ErrGroupProtected, got %v", err)
	}
}

func TestDeleteGroupBlockedWhenHasChildren(t *testing.T) {
	store := newTestGroupStore(t)
	_, def := globalAndDefault(t, store)
	parent, err := store.AddGroup(def.ID, "Parent")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.AddGroup(parent.ID, "Child"); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := store.DeleteGroup(parent.ID); err != ErrGroupHasChildren {
		t.Fatalf("expected ErrGroupHasChildren, got %v", err)
	}
}

func TestDeleteGroupBlockedWhenHasDevices(t *testing.T) {
	store := newTestGroupStore(t)
	_, def := globalAndDefault(t, store)
	leaf, err := store.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	deviceStore := &DefaultDeviceStore{DB: store.DB}
	if _, err := deviceStore.AddDevice("router-1", "abc123", "hash", leaf.ID); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := store.DeleteGroup(leaf.ID); err != ErrGroupHasDevices {
		t.Fatalf("expected ErrGroupHasDevices, got %v", err)
	}
}

func TestDeleteGroupSuccessForEmptyLeaf(t *testing.T) {
	store := newTestGroupStore(t)
	_, def := globalAndDefault(t, store)
	leaf, err := store.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := store.DeleteGroup(leaf.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := store.GetGroupByID(leaf.ID); err != ErrNotFound {
		t.Fatalf("expected group to be gone, got err=%v", err)
	}
}

func containsInt(ids []int, want int) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

// default -> child -> grandchild, for ListDescendantGroupIDs tests below.
func newTestGroupChain(t *testing.T, store *DefaultGroupStore) (child, grandchild struct{ ID int }) {
	t.Helper()
	_, def := globalAndDefault(t, store)
	c, err := store.AddGroup(def.ID, "Child")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	gc, err := store.AddGroup(c.ID, "Grandchild")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	child.ID, grandchild.ID = c.ID, gc.ID
	return child, grandchild
}

func TestListDescendantGroupIDsFromMiddleReturnsSelfAndBelow(t *testing.T) {
	store := newTestGroupStore(t)
	child, grandchild := newTestGroupChain(t, store)

	ids, err := store.ListDescendantGroupIDs(child.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 2 || !containsInt(ids, child.ID) || !containsInt(ids, grandchild.ID) {
		t.Errorf("expected [child, grandchild], got %v", ids)
	}
}

func TestListDescendantGroupIDsFromRootReturnsWholeSubtree(t *testing.T) {
	store := newTestGroupStore(t)
	global, def := globalAndDefault(t, store)
	child, grandchild := newTestGroupChain(t, store)

	ids, err := store.ListDescendantGroupIDs(global.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []int{global.ID, def.ID, child.ID, grandchild.ID} {
		if !containsInt(ids, want) {
			t.Errorf("expected descendant set %v to contain %d", ids, want)
		}
	}
	if len(ids) != 4 {
		t.Errorf("expected exactly 4 groups (global, default, child, grandchild), got %d: %v", len(ids), ids)
	}
}

func TestListDescendantGroupIDsFromLeafReturnsJustItself(t *testing.T) {
	store := newTestGroupStore(t)
	_, grandchild := newTestGroupChain(t, store)

	ids, err := store.ListDescendantGroupIDs(grandchild.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 1 || ids[0] != grandchild.ID {
		t.Errorf("expected [%d], got %v", grandchild.ID, ids)
	}
}

func TestListDescendantGroupIDsNotFound(t *testing.T) {
	store := newTestGroupStore(t)

	if _, err := store.ListDescendantGroupIDs(999); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
