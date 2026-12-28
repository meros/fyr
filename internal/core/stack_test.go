package core

import (
	"strings"
	"testing"
	"time"
)

func TestStackCreateUpdateDeleteAndSecurityInvariants(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	projects := map[string]*Project{
		"p_wm":  {ID: "p_wm", Name: "acme-wm", Folder: "/srv/acme/acme-wm"},
		"p_bar": {ID: "p_bar", Name: "acme_wm", Folder: "/srv/acme/acme-bar"}, // intentionally collides with acme-wm slug!
		"p_cfg": {ID: "p_cfg", Name: "123-host-config", Folder: "/srv/acme/acme-host-config"},
	}
	env := StackEnv{Projects: projects}
	stacks := map[string]*Stack{}

	// 1. Agent cannot create a stack (strictly ownerOnly).
	if _, _, _, err := ReduceStack(stacks, env, &Stack{ID: "stk_0000000000000001"}, Input{
		Source: FromAgent,
		Kind:   KindStackCreate,
		Args: Args{
			"name":     "acme stack",
			"projects": []any{map[string]any{"projectId": "p_wm"}},
		},
	}, now); err == nil {
		t.Fatal("expected agent stack.create to be rejected")
	}

	// 2. Auto-suggested EnvSlugs handle foo-bar vs foo_bar collisions and leading digits cleanly.
	_, s, _, err := ReduceStack(stacks, env, &Stack{ID: "stk_0000000000000001"}, Input{
		Source: FromOwner,
		Kind:   KindStackCreate,
		Args: Args{
			"name": "acme stack",
			"projects": []any{
				map[string]any{"projectId": "p_wm"},
				map[string]any{"projectId": "p_bar"},
				map[string]any{"projectId": "p_cfg"},
			},
			"tryCmd":          "make try",
			"tryAllowed":      true, // MUST start false on creation
			"rollbackCmd":     "make rollback",
			"rollbackAllowed": true, // MUST start false on creation
			"notes":           "Rebuild compositor before bar.",
		},
	}, now)
	if err != nil {
		t.Fatalf("stack.create: %v", err)
	}
	if s.TryAllowed || s.RollbackAllowed {
		t.Fatalf("commands must start unapproved on creation: tryAllowed=%v rollbackAllowed=%v", s.TryAllowed, s.RollbackAllowed)
	}
	wantSlugs := []string{"ACME_WM", "ACME_WM_2", "P_123_HOST_CONFIG"}
	for i, want := range wantSlugs {
		if s.Projects[i].EnvSlug != want {
			t.Fatalf("project[%d] envSlug = %q, want %q", i, s.Projects[i].EnvSlug, want)
		}
	}
	stacks[s.ID] = s

	// 3. Explicit owner approval on exact unchanged command text succeeds.
	_, s, _, err = ReduceStack(stacks, env, nil, Input{
		Source: FromOwner,
		Kind:   KindStackUpdate,
		Args:   Args{"id": s.ID, "tryAllowed": true, "rollbackAllowed": true},
	}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("approve commands: %v", err)
	}
	if !s.TryAllowed || !s.RollbackAllowed {
		t.Fatalf("expected tryAllowed and rollbackAllowed true, got %v / %v", s.TryAllowed, s.RollbackAllowed)
	}
	stacks[s.ID] = s

	// 4. Editing TryCmd ALWAYS resets TryAllowed = false (even if tryAllowed: true is sent alongside!).
	_, s, _, err = ReduceStack(stacks, env, nil, Input{
		Source: FromOwner,
		Kind:   KindStackUpdate,
		Args:   Args{"id": s.ID, "tryCmd": "make try-v2", "tryAllowed": true},
	}, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("edit tryCmd: %v", err)
	}
	if s.TryCmd != "make try-v2" || s.TryAllowed {
		t.Fatalf("editing tryCmd must reset tryAllowed=false: cmd=%q allowed=%v", s.TryCmd, s.TryAllowed)
	}
	if !s.RollbackAllowed {
		t.Fatal("editing tryCmd should not disturb rollbackAllowed")
	}
	stacks[s.ID] = s

	// 5. Editing RollbackCmd ALWAYS resets RollbackAllowed = false.
	_, s, _, err = ReduceStack(stacks, env, nil, Input{
		Source: FromOwner,
		Kind:   KindStackUpdate,
		Args:   Args{"id": s.ID, "rollbackCmd": "make rollback-v2", "rollbackAllowed": true},
	}, now.Add(3*time.Second))
	if err != nil {
		t.Fatalf("edit rollbackCmd: %v", err)
	}
	if s.RollbackCmd != "make rollback-v2" || s.RollbackAllowed {
		t.Fatalf("editing rollbackCmd must reset rollbackAllowed=false: cmd=%q allowed=%v", s.RollbackCmd, s.RollbackAllowed)
	}
	stacks[s.ID] = s

	// 6. Agent cannot update or delete a stack.
	for _, kind := range []string{KindStackUpdate, KindStackDelete} {
		if _, _, _, err := ReduceStack(stacks, env, nil, Input{
			Source: FromAgent,
			Kind:   kind,
			Args:   Args{"id": s.ID, "name": "hijack"},
		}, now); err == nil {
			t.Fatalf("expected agent %s to be rejected", kind)
		}
	}

	// 7. Invalid EnvSlug, duplicate EnvSlug, duplicate projectId, and >500-char notes are rejected.
	badCases := []Args{
		{"name": "bad slug lower", "projects": []any{map[string]any{"projectId": "p_wm", "envSlug": "acme_wm"}}},
		{"name": "bad slug dash", "projects": []any{map[string]any{"projectId": "p_wm", "envSlug": "ACME-WM"}}},
		{"name": "bad slug digit", "projects": []any{map[string]any{"projectId": "p_wm", "envSlug": "1ACME"}}},
		{"name": "dup slug", "projects": []any{
			map[string]any{"projectId": "p_wm", "envSlug": "SAME"},
			map[string]any{"projectId": "p_bar", "envSlug": "SAME"},
		}},
		{"name": "dup proj", "projects": []any{
			map[string]any{"projectId": "p_wm", "envSlug": "A"},
			map[string]any{"projectId": "p_wm", "envSlug": "B"},
		}},
		{"name": "long notes", "projects": []any{map[string]any{"projectId": "p_wm"}}, "notes": strings.Repeat("a", MaxStackNotes+1)},
	}
	for _, tc := range badCases {
		if _, _, _, err := ReduceStack(stacks, env, &Stack{ID: "stk_bad"}, Input{
			Source: FromOwner,
			Kind:   KindStackCreate,
			Args:   tc,
		}, now); err == nil {
			t.Fatalf("expected bad stack args %v to fail", tc["name"])
		}
	}

	// 8. PruneStackProject removes deleted project ID cleanly.
	pruned := PruneStackProject(stacks, "p_bar", now.Add(4*time.Second))
	if len(pruned) != 1 || len(pruned[s.ID].Projects) != 2 || pruned[s.ID].Projects[0].ProjectID != "p_wm" || pruned[s.ID].Projects[1].ProjectID != "p_cfg" {
		t.Fatalf("unexpected PruneStackProject result: %+v", pruned[s.ID])
	}

	// 9. Owner delete returns after == nil.
	before, after, _, err := ReduceStack(stacks, env, nil, Input{
		Source: FromOwner,
		Kind:   KindStackDelete,
		Args:   Args{"id": s.ID},
	}, now.Add(5*time.Second))
	if err != nil || before == nil || after != nil {
		t.Fatalf("stack.delete: before=%v after=%v err=%v", before, after, err)
	}
}

func TestGoalStackAutoPopulateAndLiveSlotView(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	projects := map[string]*Project{
		"p_wm":  {ID: "p_wm", Name: "acme-wm", Folder: "/srv/acme/acme-wm"},
		"p_bar": {ID: "p_bar", Name: "acme-bar", Folder: "/srv/acme/acme-bar"},
	}
	stack := &Stack{
		ID:   "stk_1111111111111111",
		Name: "acme desktop",
		Projects: []StackProject{
			{ProjectID: "p_wm", EnvSlug: "ACME_WM"},
			{ProjectID: "p_bar", EnvSlug: "ACME_BAR"},
		},
		Notes: "Run protocol tests first.",
	}
	t1 := &Thread{
		ID:        "t_1",
		Title:     "WM fix",
		ProjectID: "p_wm",
		Changes: []Change{{
			ID:        "c_1",
			Branch:    "feat/wm",
			Phase:     PhaseWorking,
			Revisions: []Revision{{ID: "aaa1111"}},
		}},
	}
	env := GoalEnv{
		Projects: projects,
		Stacks:   map[string]*Stack{stack.ID: stack},
		Look: func(id string) *GoalThread {
			if id == "t_1" {
				return &GoalThread{T: t1, Att: Compute(t1, nil, now)}
			}
			return nil
		},
	}

	// goal.create with stackId and omitted projects populates projects from Stack.Projects.
	wrote, _, err := ReduceGoal(map[string]*Goal{}, env, &Goal{ID: "goal_0001"}, Input{
		Source: FromOwner,
		Kind:   KindGoalCreate,
		Args:   Args{"title": "Desktop pass", "stackId": stack.ID, "threads": []any{"t_1"}},
	}, now)
	if err != nil {
		t.Fatalf("goal.create: %v", err)
	}
	g := wrote["goal_0001"]
	if len(g.Projects) != 2 || g.Projects[0] != "p_wm" || g.Projects[1] != "p_bar" {
		t.Fatalf("projects not auto-populated from stack: %v", g.Projects)
	}

	// LiveSlot matches recorded branch head -> MovedBranches == 0.
	env.LiveSlots = map[string]*HostLiveSlot{
		stack.ID: {
			StackID:     stack.ID,
			WorkspaceID: g.ID,
			Heads:       map[string]string{"p_wm": "aaa1111222233334444555566667777888899990"},
			BranchHeads: map[string]string{"t_1/c_1": "aaa1111222233334444555566667777888899990"},
			At:          now,
		},
	}
	v := ViewGoal(g, env)
	if v.LiveSlot == nil || v.LiveSlot.MovedBranches != 0 {
		t.Fatalf("expected LiveSlot with 0 moved branches, got %+v", v.LiveSlot)
	}

	// Branch advances -> MovedBranches == 1 and WorkspaceText mentions it.
	t1.Changes[0].Revisions = append(t1.Changes[0].Revisions, Revision{ID: "bbb2222"})
	v = ViewGoal(g, env)
	if v.LiveSlot == nil || v.LiveSlot.MovedBranches != 1 {
		t.Fatalf("expected MovedBranches=1 after commit, got %+v", v.LiveSlot)
	}
	manifest := WorkspaceText(g, "t_1", env)
	if !strings.Contains(manifest, "stack: acme desktop") || !strings.Contains(manifest, "1 branch moved since last try") {
		t.Fatalf("manifest missing stack/liveSlot info:\n%s", manifest)
	}
	if note := StackNotesPrompt(stack); !strings.Contains(note, "Run protocol tests first.") {
		t.Fatalf("StackNotesPrompt = %q", note)
	}
}
