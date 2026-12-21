package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/secrets"
	"github.com/meros/fyr/internal/store"
)

// Decision 0047, V0.project-groups: AllowedProvider checks Provider.Groups
// alongside Provider.Projects, and cross-host StrictProviders fails closed
// even when host-local group_providers is absent.
func TestAllowedProviderGroupsAndStrictFailClosed(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	acmeGroup := &core.ProjectGroup{
		ID:              "g_acme",
		Name:            "Acme",
		StrictProviders: true,
		UpdatedAt:       now,
	}
	personalGroup := &core.ProjectGroup{
		ID:        "g_personal",
		Name:      "Personal",
		UpdatedAt: now,
	}
	acmeProj := &core.Project{ID: "p_acme", Name: "Acme API", GroupID: "g_acme"}
	otherProj := &core.Project{ID: "p_other", Name: "Personal App", GroupID: "g_personal"}

	acmeOnly := provider.Profile{ID: "claude-acme", Name: "Claude Acme", Groups: []string{"g_acme"}}
	unlimited := provider.Profile{ID: "claude-personal", Name: "Claude Personal"}

	// Group-scoped provider matches grouped project, rejects other project and scratch threads.
	if !AllowedProvider(acmeOnly, acmeProj, core.ProviderPolicy{}) {
		t.Fatal("group-scoped provider should be allowed on member project")
	}
	if AllowedProvider(acmeOnly, otherProj, core.ProviderPolicy{}) {
		t.Fatal("group-scoped provider should be denied on non-member project")
	}
	if AllowedProvider(acmeOnly, nil, core.ProviderPolicy{}) {
		t.Fatal("group-scoped provider should be denied on scratch threads")
	}

	// Cross-host StrictProviders fails closed even when host-local gp is nil.
	if AllowedProviderForGroup(acmeOnly, acmeProj, acmeGroup, nil) {
		t.Fatal("strict group with nil host-local policy must fail closed for all providers")
	}
	if AllowedProviderForGroup(unlimited, acmeProj, acmeGroup, nil) {
		t.Fatal("strict group with nil host-local policy must deny unlimited personal provider")
	}

	// Once host-local group_providers lists claude-acme, only claude-acme is allowed.
	gp := &core.ProviderPolicy{Primary: []core.ProviderEntry{{Profile: "claude-acme"}}}
	if !AllowedProviderForGroup(acmeOnly, acmeProj, acmeGroup, gp) {
		t.Fatal("listed group provider should be allowed")
	}
	if AllowedProviderForGroup(unlimited, acmeProj, acmeGroup, gp) {
		t.Fatal("unlisted provider should be denied under strict group")
	}

	// Non-strict group allows unlimited providers when gp is nil.
	if !AllowedProviderForGroup(unlimited, otherProj, personalGroup, nil) {
		t.Fatal("non-strict group should allow unlimited provider")
	}
}

// Decision 0047, V0.project-groups: server-side enforcement of StrictProviders
// fail-closed on an unconfigured host (gp == nil) blocks thread.create and
// agent thread_new, and unlocks once projectGroup.setProviders configures one.
func TestEngineStrictGroupFailClosedOnUnconfiguredHost(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 0)
	h.e.ProfileList = func() []provider.Profile {
		return []provider.Profile{
			{ID: "claude-personal", Name: "Claude Personal"},
			{ID: "claude-acme", Name: "Claude Acme", Groups: []string{"g_acme"}},
		}
	}
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	h.e.SetNow(func() time.Time { return now })

	// Replicate strict group g_acme without configuring local group_providers.
	if r := h.e.Command(api.Cmd{
		CommandID: "g1",
		Action:    hostkinds.KindProjectGroupsSet,
		Args: core.Args{"groups": []core.ProjectGroup{{
			ID:              "g_acme",
			Name:            "Acme",
			StrictProviders: true,
			UpdatedAt:       now,
		}}},
	}); !r.OK {
		t.Fatalf("host.projectGroupsSet failed: %+v", r)
	}

	acmeDir := filepath.Join(t.TempDir(), "acme-api")
	os.MkdirAll(acmeDir, 0o755)
	pr := h.cmd("project.create", "", core.Args{"name": "Acme API", "folder": acmeDir, "groupId": "g_acme"})
	if !pr.OK {
		t.Fatalf("project.create failed: %+v", pr)
	}
	pid := pr.Result.(map[string]any)["id"].(string)

	// Attempt to start a thread on Acme API while host-local group_providers is empty -> 403 fail closed!
	r := h.cmd("thread.create", "", core.Args{"projectId": pid, "profile": "claude-personal", "text": "hello"})
	if r.OK || r.Status != 403 || !strings.Contains(r.Error, "No providers configured for Acme on this host") {
		t.Fatalf("expected 403 fail-closed for unconfigured strict group, got %+v", r)
	}
	r2 := h.cmd("thread.create", "", core.Args{"projectId": pid, "profile": "claude-acme", "text": "hello"})
	if r2.OK || r2.Status != 403 {
		t.Fatalf("expected 403 even for group-scoped provider when not in strict policy, got %+v", r2)
	}

	// Configure host-local group_providers for g_acme.
	if r := h.e.Command(api.Cmd{
		CommandID: "gp1",
		Action:    hostkinds.KindProjectGroupSetProviders,
		Args: core.Args{
			"groupId": "g_acme",
			"policy":  map[string]any{"primary": []map[string]any{{"profile": "claude-acme"}}},
		},
	}); !r.OK {
		t.Fatalf("projectGroup.setProviders failed: %+v", r)
	}

	// Now claude-acme succeeds while claude-personal is still blocked!
	if r := h.cmd("thread.create", "", core.Args{"projectId": pid, "profile": "claude-personal", "text": "nope"}); r.OK || r.Status != 403 {
		t.Fatalf("expected personal provider to stay blocked, got %+v", r)
	}
	if r := h.cmd("thread.create", "", core.Args{"projectId": pid, "profile": "claude-acme", "text": "ok"}); !r.OK {
		t.Fatalf("expected listed group provider to succeed, got %+v", r)
	}
}

// Decision 0047, V0.project-groups: runtime consumers (SettlesOnRequest,
// ApprovalContext, ProjectRank, quietUntil) resolve through ResolveProject,
// and host.projectGroupsSet invalidates e.ranks, e.quietSent, FrameProject and
// affected FrameThreads.
func TestEngineGroupRuntimeConsumersAndInvalidation(t *testing.T) {
	h := newHarness(t, 0)
	// Fixed local time: Wednesday 2026-12-09 22:00 local.
	now := time.Date(2026, 12, 9, 22, 0, 0, 0, time.Local)
	h.e.SetNow(func() time.Time { return now })

	if r := h.e.Command(api.Cmd{
		CommandID: "g1",
		Action:    hostkinds.KindProjectGroupsSet,
		Args: core.Args{"groups": []core.ProjectGroup{{
			ID:           "g_personal",
			Name:         "Personal",
			Priority:     core.PriorityLow,
			AgentSettle:  core.AgentSettleAuto,
			ToolApproval: core.ToolApprovalAuto,
			UpdatedAt:    now,
		}}},
	}); !r.OK {
		t.Fatalf("group create failed: %+v", r)
	}

	dir := filepath.Join(t.TempDir(), "personal-app")
	os.MkdirAll(dir, 0o755)
	pr := h.cmd("project.create", "", core.Args{"name": "Personal App", "folder": dir, "groupId": "g_personal"})
	if !pr.OK {
		t.Fatalf("project.create failed: %+v", pr)
	}
	pid := pr.Result.(map[string]any)["id"].(string)

	tr := h.cmd("thread.create", "", core.Args{"projectId": pid, "text": "work"})
	if !tr.OK {
		t.Fatalf("thread.create failed: %+v", tr)
	}
	tid := tr.ThreadID

	// Verify all runtime consumers read inherited values through ResolveProject.
	if !h.e.SettlesOnRequest(tid) {
		t.Fatal("SettlesOnRequest should inherit auto from g_personal")
	}
	if !h.e.ApprovalContext(tid).AutoJudge {
		t.Fatal("ApprovalContext.AutoJudge should inherit auto from g_personal")
	}
	if got := h.e.ProjectRank(tid); got != -1 {
		t.Fatalf("ProjectRank = %d, want -1 (low)", got)
	}

	// Subscribe to stream, then update g_personal: priority -> high, add active quiet hours.
	ch := h.e.Hub.Subscribe()
	defer h.e.Hub.Unsubscribe(ch)

	if r := h.e.Command(api.Cmd{
		CommandID: "g2",
		Action:    hostkinds.KindProjectGroupsSet,
		Args: core.Args{"groups": []core.ProjectGroup{{
			ID:           "g_personal",
			Name:         "Personal",
			Priority:     core.PriorityHigh,
			Quiet:        core.QuietHours{{From: "20:00", To: "08:00"}},
			AgentSettle:  core.AgentSettleAsk,
			ToolApproval: core.ToolApprovalAsk,
			UpdatedAt:    now.Add(time.Minute),
		}}},
	}); !r.OK {
		t.Fatalf("group update failed: %+v", r)
	}

	// Ranks, SettlesOnRequest, ApprovalContext must update immediately.
	if got := h.e.ProjectRank(tid); got != 1 {
		t.Fatalf("ProjectRank after group update = %d, want 1 (high)", got)
	}
	if h.e.SettlesOnRequest(tid) {
		t.Fatal("SettlesOnRequest should reflect group change to ask")
	}
	if h.e.ApprovalContext(tid).AutoJudge {
		t.Fatal("ApprovalContext.AutoJudge should reflect group change to ask")
	}

	// Stream must have received projectGroups, FrameProject (with effective & quietUntil), and FrameThread (with quietUntil).
	var gotGroups, gotProject, gotThread bool
	for len(ch) > 0 {
		f := <-ch
		switch f.Event {
		case "projectGroups":
			gotGroups = true
		case "project":
			if strings.Contains(string(f.Data), `"quietUntil"`) && strings.Contains(string(f.Data), `"effective"`) {
				gotProject = true
			}
		case "thread":
			if strings.Contains(string(f.Data), tid) && strings.Contains(string(f.Data), `"quietUntil"`) {
				gotThread = true
			}
		}
	}
	if !gotGroups || !gotProject || !gotThread {
		t.Fatalf("expected invalidation frames: groups=%v project=%v thread=%v", gotGroups, gotProject, gotThread)
	}
}

// Decision 0047, V0.project-groups: deleting a group via host.projectGroupsSet
// atomically materializes effective cross-host fields (including StrictProviders)
// and host-local group_providers onto every local member project AND replaces
// g.ID in local Provider.Groups with those member projects' IDs in Provider.Projects.
func TestEngineGroupDeleteAtomicMaterialization(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "fyr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	reg := &provider.Registry{
		DB:      st,
		Secrets: secrets.Files(filepath.Join(dir, "secrets")),
		Home:    dir,
	}
	if err := reg.Load(); err != nil {
		t.Fatal(err)
	}
	if r := reg.Run(api.Cmd{
		CommandID: "prov1",
		Action:    "provider.create",
		Args: core.Args{
			"id":     "claude-acme",
			"name":   "Claude Acme",
			"kind":   "claude-account",
			"groups": []any{"g_acme", "g_beta"},
		},
	}); !r.OK {
		t.Fatalf("provider.create failed: %+v", r)
	}

	e := New(st)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	e.SetNow(func() time.Time { return now })
	e.Providers = reg
	e.ProfileList = reg.Profiles
	if err := e.Load(); err != nil {
		t.Fatal(err)
	}

	// Create group g_acme with policies + StrictProviders + host-local group_providers.
	if r := e.Command(api.Cmd{
		CommandID: "g1",
		Action:    hostkinds.KindProjectGroupsSet,
		Args: core.Args{"groups": []core.ProjectGroup{{
			ID:              "g_acme",
			Name:            "Acme",
			Quiet:           core.QuietHours{{From: "19:00", To: "08:00"}},
			Priority:        core.PriorityHigh,
			AgentSettle:     core.AgentSettleAuto,
			ToolApproval:    core.ToolApprovalAuto,
			StrictProviders: true,
			UpdatedAt:       now,
		}}},
	}); !r.OK {
		t.Fatalf("group create failed: %+v", r)
	}
	if r := e.Command(api.Cmd{
		CommandID: "gp1",
		Action:    hostkinds.KindProjectGroupSetProviders,
		Args: core.Args{
			"groupId": "g_acme",
			"policy":  map[string]any{"primary": []map[string]any{{"profile": "claude-acme"}}},
		},
	}); !r.OK {
		t.Fatalf("setProviders failed: %+v", r)
	}

	// Create two member projects (one inheriting everything, one overriding priority to low).
	p1r := e.Command(api.Cmd{CommandID: "p1", Action: "project.create", Args: core.Args{"name": "Acme API", "groupId": "g_acme"}})
	p2r := e.Command(api.Cmd{CommandID: "p2", Action: "project.create", Args: core.Args{"name": "Acme Docs", "groupId": "g_acme"}})
	if !p1r.OK || !p2r.OK {
		t.Fatalf("project.create failed: %+v %+v", p1r, p2r)
	}
	p1ID := p1r.Result.(map[string]any)["id"].(string)
	p2ID := p2r.Result.(map[string]any)["id"].(string)
	if r := e.Command(api.Cmd{CommandID: "p2u", Action: "project.update", Args: core.Args{"id": p2ID, "priority": "low"}}); !r.OK {
		t.Fatalf("p2 priority override failed: %+v", r)
	}

	// Delete g_acme via tombstone.
	delAt := now.Add(time.Minute)
	if r := e.Command(api.Cmd{
		CommandID: "gdel",
		Action:    hostkinds.KindProjectGroupsSet,
		Args: core.Args{"groups": []core.ProjectGroup{{
			ID:        "g_acme",
			Name:      "Acme",
			UpdatedAt: delAt,
			DeletedAt: &delAt,
		}}},
	}); !r.OK {
		t.Fatalf("group delete failed: %+v", r)
	}

	// Verify projects materialized cleanly and cleared GroupID/Own/OwnProviders.
	byID := map[string]api.Project{}
	for _, p := range e.Projects() {
		byID[p.ID] = p
	}
	p1, p2 := byID[p1ID], byID[p2ID]
	if p1.GroupID != "" || !p1.Own.IsZero() || p1.OwnProviders || p1.Effective != nil {
		t.Fatalf("p1 still grouped after delete: %+v", p1)
	}
	if p1.Priority != core.PriorityHigh || p1.AgentSettle != core.AgentSettleAuto || p1.ToolApproval != core.ToolApprovalAuto || len(p1.Quiet) != 1 {
		t.Fatalf("p1 missing materialized cross-host policies: %+v", p1)
	}
	if p1.Providers == nil || !p1.Providers.Strict || len(p1.Providers.Primary) != 1 || p1.Providers.Primary[0].Profile != "claude-acme" {
		t.Fatalf("p1 missing materialized provider policy: %+v", p1.Providers)
	}
	if p2.Priority != core.PriorityLow || p2.AgentSettle != core.AgentSettleAuto {
		t.Fatalf("p2 did not preserve override + inherited fields: %+v", p2)
	}

	// Verify local group_providers[g_acme] was cleaned up.
	if len(e.GroupProviders()) != 0 {
		t.Fatalf("group_providers not cleaned on delete: %+v", e.GroupProviders())
	}

	// Verify local provider had g_acme replaced with [p1ID, p2ID] while keeping g_beta!
	provs := reg.List()
	if len(provs) != 1 {
		t.Fatalf("expected 1 provider, got %d", len(provs))
	}
	if !slices.Equal(provs[0].Groups, []string{"g_beta"}) {
		t.Fatalf("provider.Groups = %v, want [g_beta]", provs[0].Groups)
	}
	if !slices.Contains(provs[0].Projects, p1ID) || !slices.Contains(provs[0].Projects, p2ID) {
		t.Fatalf("provider.Projects = %v, want to contain %s and %s", provs[0].Projects, p1ID, p2ID)
	}

	// Verify former member p1 can STILL run on claude-acme (not bricked by deleted group ACL!).
	if msg := e.checkProviderAllowed("claude-acme", &p1.Project); msg != "" {
		t.Fatalf("former member p1 bricked on claude-acme: %s", msg)
	}

	// Reload engine from SQLite and verify persistence of tombstone and materialized state.
	e2 := New(st)
	e2.SetNow(func() time.Time { return delAt })
	if err := e2.Load(); err != nil {
		t.Fatal(err)
	}
	gs := e2.ProjectGroups()
	if len(gs) != 1 || gs[0].ID != "g_acme" || gs[0].DeletedAt == nil {
		t.Fatalf("reloaded groups = %+v, want deleted g_acme tombstone", gs)
	}
}

// AllowedProviderForGroup resolves project's effective provider policy through
// core.ResolveProject (incorporating cross-host group.StrictProviders even when
// gp == nil) and checks AllowedProvider (decision 0047).
func AllowedProviderForGroup(p provider.Profile, project *core.Project, group *core.ProjectGroup, gp *core.ProviderPolicy) bool {
	return AllowedProvider(p, project, core.ResolveProject(project, group, gp).EffectiveProviderPolicy())
}
