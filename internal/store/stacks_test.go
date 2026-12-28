package store

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

func TestStoreStacksAndLiveSlotsPersistenceAndMigration(t *testing.T) {
	t.Parallel()
	// Verify upgrading a BaseVersion store creates stacks and live_slots cleanly.
	path := filepath.Join(t.TempDir(), "fyr.db")
	writeRaw(t, path, records, map[string]string{SchemaKey: strconv.Itoa(BaseVersion)})
	s, err := Open(path)
	if err != nil {
		t.Fatalf("open base store: %v", err)
	}
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	st := &core.Stack{
		ID:   "stk_0123456789abcdef",
		Name: "acme stack",
		Projects: []core.StackProject{
			{ProjectID: "p_wm", EnvSlug: "ACME_WM"},
			{ProjectID: "p_bar", EnvSlug: "ACME_BAR"},
		},
		TryCmd:      "make try",
		TryAllowed:  true,
		RollbackCmd: "make rollback",
		Notes:       "Build wm first.",
		UpdatedAt:   now,
	}
	slot := &core.HostLiveSlot{
		StackID:     st.ID,
		WorkspaceID: "goal_1111222233334444",
		Heads:       map[string]string{"p_wm": "aaaa1111", "p_bar": "bbbb2222"},
		BranchHeads: map[string]string{"t_1/c_1": "aaaa1111"},
		At:          now,
	}
	if _, err := s.Write(func(tx *Tx) error {
		if err := tx.PutStack(st); err != nil {
			return err
		}
		return tx.PutLiveSlot(slot)
	}); err != nil {
		t.Fatalf("write stack & slot: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen and verify persistence.
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()

	gotStacks, err := s2.Stacks()
	if err != nil || len(gotStacks) != 1 || gotStacks[0].ID != st.ID || !gotStacks[0].TryAllowed || len(gotStacks[0].Projects) != 2 {
		t.Fatalf("reloaded stacks = %+v, err=%v", gotStacks, err)
	}
	gotSlots, err := s2.LiveSlots()
	if err != nil || len(gotSlots) != 1 || gotSlots[0].StackID != st.ID || gotSlots[0].WorkspaceID != slot.WorkspaceID || gotSlots[0].Heads["p_wm"] != "aaaa1111" {
		t.Fatalf("reloaded live slots = %+v, err=%v", gotSlots, err)
	}

	// Delete both and confirm empty.
	if _, err := s2.Write(func(tx *Tx) error {
		if err := tx.DeleteLiveSlot(st.ID); err != nil {
			return err
		}
		return tx.DeleteStack(st.ID)
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if ss, err := s2.Stacks(); err != nil || len(ss) != 0 {
		t.Fatalf("expected 0 stacks after delete, got %+v (%v)", ss, err)
	}
	if ls, err := s2.LiveSlots(); err != nil || len(ls) != 0 {
		t.Fatalf("expected 0 live slots after delete, got %+v (%v)", ls, err)
	}
}
