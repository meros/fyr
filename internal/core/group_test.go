package core

import (
	"slices"
	"testing"
	"time"
)

// Decision 0047, V0.project-groups: ResolveProject performs two-level resolution
// (explicit project override -> group value -> system default), composes
// per-project QuietNow/QuietLift over inherited standing Quiet, and enforces
// cross-host StrictProviders fail-closed even when host-local group policy is nil.
func TestResolveProjectTwoLevelAndStrictFailClosed(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	quiet := QuietHours{{From: "20:00", To: "08:00"}}
	grp := &ProjectGroup{
		ID:              "g_acme",
		Name:            "Acme",
		Quiet:           quiet,
		Priority:        PriorityHigh,
		AgentSettle:     AgentSettleAuto,
		ToolApproval:    ToolApprovalAuto,
		StrictProviders: true,
		UpdatedAt:       now,
	}
	gp := &ProviderPolicy{
		Primary: []ProviderEntry{{Profile: "claude-work", Model: "opus"}},
	}

	// Grouped project with no overrides inherits all group values and StrictProviders.
	p := &Project{ID: "p1", Name: "Acme API", GroupID: "g_acme"}
	r := ResolveProject(p, grp, gp)
	if !SameQuiet(r.Quiet, quiet) || r.Rank() != 1 || !r.SettlesOnRequest() || !r.AutoJudgesApprovals() {
		t.Fatalf("inherited resolve = %+v", r)
	}
	if _, ok := r.QuietAt(now); !ok {
		t.Fatalf("expected QuietAt to be active from inherited group schedule")
	}
	if !r.StrictProviders || !r.Providers.Strict || len(r.Providers.Primary) != 1 || r.Providers.Primary[0].Profile != "claude-work" {
		t.Fatalf("inherited providers = %+v", r.Providers)
	}

	// Cross-host StrictProviders fails closed even when host-local gp is nil.
	rNoGP := ResolveProject(p, grp, nil)
	if !rNoGP.StrictProviders || !rNoGP.Providers.Strict || len(rNoGP.Providers.Primary) != 0 || len(rNoGP.Providers.Fallback) != 0 {
		t.Fatalf("strict fail-closed with nil gp = %+v, want Strict=true and empty lists", rNoGP.Providers)
	}

	// Per-project QuietLift pauses inherited group standing quiet.
	lift := now.Add(time.Hour)
	pLifted := &Project{ID: "p1", Name: "Acme API", GroupID: "g_acme", QuietLift: &lift}
	if _, ok := ResolveProject(pLifted, grp, nil).QuietAt(now); ok {
		t.Fatal("expected per-project QuietLift to lift inherited group Quiet")
	}

	// Per-project QuietNow extends quiet even when group has no standing quiet.
	quietNow := now.Add(2 * time.Hour)
	pNow := &Project{ID: "p1", Name: "Personal App", GroupID: "g_personal", QuietNow: &quietNow}
	personal := &ProjectGroup{ID: "g_personal", Name: "Personal", UpdatedAt: now}
	if until, ok := ResolveProject(pNow, personal, nil).QuietAt(now); !ok || !until.Equal(quietNow) {
		t.Fatalf("QuietNow over empty group quiet = (%v, %v), want %v", until, ok, quietNow)
	}

	// Explicit overrides to system defaults ("normal", "ask", empty quiet) beat group values.
	pOverride := &Project{
		ID:           "p2",
		Name:         "Acme Override",
		GroupID:      "g_acme",
		Own:          ProjectOverrides{Quiet: true, Priority: true, AgentSettle: true, ToolApproval: true},
		OwnProviders: true,
		Providers:    &ProviderPolicy{Primary: []ProviderEntry{{Profile: "personal-claude"}}, Strict: false},
	}
	ro := ResolveProject(pOverride, grp, gp)
	if len(ro.Quiet) != 0 || ro.Rank() != 0 || ro.SettlesOnRequest() || ro.AutoJudgesApprovals() {
		t.Fatalf("explicit default overrides did not win: %+v", ro)
	}
	if ro.StrictProviders || ro.Providers.Strict || len(ro.Providers.Primary) != 1 || ro.Providers.Primary[0].Profile != "personal-claude" {
		t.Fatalf("OwnProviders did not override group policy: %+v", ro.Providers)
	}

	// Deleted group is not active in ResolveProject.
	del := now
	deletedGrp := CloneProjectGroup(grp)
	deletedGrp.DeletedAt = &del
	rd := ResolveProject(p, deletedGrp, gp)
	if rd.Rank() != 0 || rd.SettlesOnRequest() || rd.StrictProviders {
		t.Fatalf("deleted group should not apply in ResolveProject: %+v", rd)
	}
}

// Decision 0047, V0.project-groups: joining a group auto-clears Own.<Field>
// when equal to system default or group value, and preserves Own.<Field>=true
// when genuinely differing; resetting individual or all overrides inherits.
func TestProjectJoinGroupOverridesAndReset(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	grp := &ProjectGroup{
		ID:              "g_acme",
		Name:            "Acme",
		Quiet:           QuietHours{{From: "18:00", To: "08:00"}},
		Priority:        PriorityHigh,
		AgentSettle:     AgentSettleAuto,
		ToolApproval:    ToolApprovalAuto,
		StrictProviders: true,
		UpdatedAt:       now,
	}
	gp := &ProviderPolicy{Primary: []ProviderEntry{{Profile: "claude-work"}}}
	env := ProjectEnv{
		Groups:         map[string]*ProjectGroup{"g_acme": grp},
		GroupProviders: map[string]*ProviderPolicy{"g_acme": gp},
	}
	// p1 has:
	// - Quiet matching group (auto-clear Own.Quiet)
	// - Priority "low" differing from group "high" (keep Own.Priority=true)
	// - AgentSettle "" (system default -> auto-clear Own.AgentSettle)
	// - ToolApproval "auto" matching group (auto-clear Own.ToolApproval)
	// - Custom provider differing from group (keep OwnProviders=true)
	ps := map[string]*Project{
		"p1": {
			ID:           "p1",
			Name:         "Acme Web",
			Color:        "blue",
			Icon:         Icon{Kind: "monogram"},
			Quiet:        QuietHours{{From: "18:00", To: "08:00"}},
			Priority:     PriorityLow,
			AgentSettle:  "",
			ToolApproval: ToolApprovalAuto,
			Providers:    &ProviderPolicy{Primary: []ProviderEntry{{Profile: "claude-personal"}}},
		},
	}

	_, after, _, err := ReduceProjectIn(ps, env, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "groupId": "g_acme"},
	}, now)
	if err != nil {
		t.Fatalf("join group failed: %v", err)
	}
	if after.GroupID != "g_acme" || after.GroupAt.IsZero() {
		t.Fatalf("groupId/groupAt not set: %+v", after)
	}
	wantOwn := ProjectOverrides{Priority: true}
	if after.Own != wantOwn || !after.OwnProviders {
		t.Fatalf("after.Own = %+v, OwnProviders = %v; want %+v, true", after.Own, after.OwnProviders, wantOwn)
	}
	if r := ResolveProject(after, grp, gp); r.Rank() != -1 || !r.SettlesOnRequest() || !r.AutoJudgesApprovals() {
		t.Fatalf("resolved after join = %+v", r)
	}

	// Resetting one override ("priority") inherits group priority and bumps GroupAt.
	ps["p1"] = after
	_, afterResetOne, _, err := ReduceProjectIn(ps, env, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "reset": []any{"priority"}},
	}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("reset priority failed: %v", err)
	}
	if afterResetOne.Own.Priority || !afterResetOne.GroupAt.After(after.GroupAt) {
		t.Fatalf("reset priority did not clear override or bump GroupAt: %+v", afterResetOne)
	}
	if !afterResetOne.OwnProviders {
		t.Fatalf("resetting priority should not touch OwnProviders")
	}
	if r := ResolveProject(afterResetOne, grp, gp); r.Rank() != 1 {
		t.Fatalf("resolved priority after reset = %d, want 1", r.Rank())
	}

	// Explicit edit to normal priority on a grouped project sets Own.Priority=true.
	ps["p1"] = afterResetOne
	_, afterOverride, _, err := ReduceProjectIn(ps, env, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "priority": "normal"},
	}, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("override priority to normal failed: %v", err)
	}
	if !afterOverride.Own.Priority || afterOverride.Priority != "" {
		t.Fatalf("expected Own.Priority=true and Priority=\"\", got %+v", afterOverride)
	}
	if r := ResolveProject(afterOverride, grp, gp); r.Rank() != 0 {
		t.Fatalf("resolved priority after override to normal = %d, want 0", r.Rank())
	}

	// Resetting all overrides ("all") clears Own and OwnProviders.
	ps["p1"] = afterOverride
	_, afterResetAll, _, err := ReduceProjectIn(ps, env, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "reset": "all"},
	}, now.Add(3*time.Second))
	if err != nil {
		t.Fatalf("reset all failed: %v", err)
	}
	if !afterResetAll.Own.IsZero() || afterResetAll.OwnProviders || afterResetAll.Providers != nil {
		t.Fatalf("reset all left overrides behind: %+v", afterResetAll)
	}
}

// Decision 0047, V0.project-groups: ungrouping via project.update or
// project.sharedGroup atomically materializes effective cross-host fields
// (including StrictProviders) and local group_providers onto the project.
func TestProjectUngroupMaterializesPolicies(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	grp := &ProjectGroup{
		ID:              "g_acme",
		Name:            "Acme",
		Quiet:           QuietHours{{From: "22:00", To: "07:00"}},
		Priority:        PriorityHigh,
		AgentSettle:     AgentSettleAuto,
		ToolApproval:    ToolApprovalAuto,
		StrictProviders: true,
		UpdatedAt:       now,
	}
	gp := &ProviderPolicy{
		Primary:  []ProviderEntry{{Profile: "claude-work", Model: "opus"}},
		PickMode: PickModeBalance,
	}
	env := ProjectEnv{
		Groups:         map[string]*ProjectGroup{"g_acme": grp},
		GroupProviders: map[string]*ProviderPolicy{"g_acme": gp},
	}

	// 1. Ungroup via project.update.
	ps := map[string]*Project{
		"p1": {ID: "p1", Name: "Acme API", Color: "blue", Icon: Icon{Kind: "monogram"}, GroupID: "g_acme", GroupAt: now},
	}
	_, after, _, err := ReduceProjectIn(ps, env, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "groupId": ""},
	}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("ungroup via project.update failed: %v", err)
	}
	if after.GroupID != "" || !after.Own.IsZero() || after.OwnProviders {
		t.Fatalf("ungroup did not clear group fields: %+v", after)
	}
	if after.Priority != PriorityHigh || after.AgentSettle != AgentSettleAuto || after.ToolApproval != ToolApprovalAuto || len(after.Quiet) != 1 {
		t.Fatalf("ungroup did not materialize cross-host fields: %+v", after)
	}
	if after.Providers == nil || !after.Providers.Strict || after.Providers.PickMode != PickModeBalance ||
		len(after.Providers.Primary) != 1 || after.Providers.Primary[0].Profile != "claude-work" || after.Profile != "claude-work" {
		t.Fatalf("ungroup did not materialize group providers + strict: %+v", after.Providers)
	}

	// 2. Ungroup via project.sharedGroup (on a host with gp == nil still preserves StrictProviders).
	envNoGP := ProjectEnv{Groups: map[string]*ProjectGroup{"g_acme": grp}}
	link := "l_0123456789abcdef"
	ps2 := map[string]*Project{
		"p2": {ID: "p2", Name: "Acme Mobile", Link: link, GroupID: "g_acme", GroupAt: now},
	}
	_, afterShared, _, err := ReduceProjectIn(ps2, envNoGP, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectSharedGroup,
		Args:   Args{"id": "p2", "link": link, "at": now.Add(2 * time.Second).Format(time.RFC3339Nano), "groupId": ""},
	}, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("ungroup via project.sharedGroup failed: %v", err)
	}
	if afterShared.GroupID != "" || afterShared.Priority != PriorityHigh || afterShared.Providers == nil || !afterShared.Providers.Strict {
		t.Fatalf("sharedGroup ungroup did not preserve strict fail-closed: %+v", afterShared)
	}
}

// Decision 0047, V0.project-groups: rolling-upgrade safety — project.shared
// (SharedAt) never clobbers GroupID, Own, OwnProviders, or GroupAt, while
// project.sharedGroup syncs GroupID and Own independently via GroupAt.
func TestRollingUpgradeSharedNeverClobbersGroupAt(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	link := "l_0123456789abcdef"
	ps := map[string]*Project{
		"p1": {
			ID:           "p1",
			Name:         "Acme",
			Color:        "blue",
			Icon:         Icon{Kind: "monogram"},
			Link:         link,
			SharedAt:     t0,
			GroupID:      "g_acme",
			Own:          ProjectOverrides{Priority: true},
			OwnProviders: true,
			GroupAt:      t0,
		},
	}

	// An older host advances SharedAt without knowing about groupId/own.
	_, afterShared, _, err := ReduceProject(ps, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectShared,
		Args: Args{
			"id":           "p1",
			"link":         link,
			"at":           t0.Add(time.Minute).Format(time.RFC3339Nano),
			"name":         "Acme Renamed",
			"priority":     "low",
			"agentSettle":  nil,
			"toolApproval": nil,
		},
	}, t0.Add(time.Minute))
	if err != nil {
		t.Fatalf("project.shared failed: %v", err)
	}
	if afterShared.Name != "Acme Renamed" || afterShared.Priority != PriorityLow {
		t.Fatalf("project.shared did not update shared fields: %+v", afterShared)
	}
	if afterShared.GroupID != "g_acme" || afterShared.Own != (ProjectOverrides{Priority: true}) || !afterShared.OwnProviders || !afterShared.GroupAt.Equal(t0) {
		t.Fatalf("project.shared clobbered group fields: groupId=%q own=%+v ownProviders=%v groupAt=%v",
			afterShared.GroupID, afterShared.Own, afterShared.OwnProviders, afterShared.GroupAt)
	}

	// Older GroupAt stamp is ignored by project.sharedGroup.
	ps["p1"] = afterShared
	_, kept, res, err := ReduceProject(ps, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectSharedGroup,
		Args:   Args{"id": "p1", "link": link, "at": t0.Format(time.RFC3339Nano), "groupId": ""},
	}, t0.Add(2*time.Minute))
	if err != nil || kept.GroupID != "g_acme" || res.Reply.(map[string]any)["kept"] != true {
		t.Fatalf("older GroupAt should be ignored: err=%v groupId=%q reply=%+v", err, kept.GroupID, res.Reply)
	}
}

// Decision 0047, V0.project-groups: per-group LWW merge keeps concurrent edits
// to distinct groups, lets tombstones win over older live edits, and prunes
// tombstones after 90 days.
func TestMergeProjectGroupsLWWAndTombstones(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	delAt := t0.Add(2 * time.Minute)
	oldDel := t0.Add(-91 * 24 * time.Hour)

	local := map[string]*ProjectGroup{
		"g_personal": {ID: "g_personal", Name: "Personal Local", UpdatedAt: t0.Add(5 * time.Minute)},
		"g_acme":     {ID: "g_acme", Name: "Acme Old", Priority: PriorityHigh, UpdatedAt: t0},
		"g_beta":     {ID: "g_beta", Name: "Beta", UpdatedAt: t0.Add(time.Minute)},
		"g_ancient":  {ID: "g_ancient", Name: "Ancient", UpdatedAt: oldDel, DeletedAt: &oldDel},
	}
	incoming := map[string]*ProjectGroup{
		// Older edit to Personal must not clobber local newer edit.
		"g_personal": {ID: "g_personal", Name: "Personal Stale", UpdatedAt: t0},
		// Newer edit to Acme wins.
		"g_acme": {ID: "g_acme", Name: "Acme New", Priority: PriorityLow, UpdatedAt: t0.Add(3 * time.Minute)},
		// Tombstone for Beta beats older live edit.
		"g_beta": {ID: "g_beta", Name: "Beta", UpdatedAt: delAt, DeletedAt: &delAt},
	}

	merged, changed, newlyDeleted, pruned := MergeProjectGroups(local, incoming, t0.Add(10*time.Minute))
	if merged["g_personal"].Name != "Personal Local" {
		t.Fatalf("stale incoming overwrote g_personal: %+v", merged["g_personal"])
	}
	if merged["g_acme"].Name != "Acme New" || merged["g_acme"].Priority != PriorityLow {
		t.Fatalf("newer g_acme did not win: %+v", merged["g_acme"])
	}
	if merged["g_beta"].DeletedAt == nil {
		t.Fatalf("tombstone for g_beta did not win: %+v", merged["g_beta"])
	}
	if _, ok := newlyDeleted["g_beta"]; !ok {
		t.Fatalf("g_beta not reported in newlyDeleted: %+v", newlyDeleted)
	}
	if _, exists := merged["g_ancient"]; exists || !slices.Equal(pruned, []string{"g_ancient"}) {
		t.Fatalf("90-day tombstone not pruned: exists=%v pruned=%v", exists, pruned)
	}
	if !slices.Equal(changed, []string{"g_acme", "g_beta"}) {
		t.Fatalf("changed = %v, want [g_acme g_beta]", changed)
	}
}
