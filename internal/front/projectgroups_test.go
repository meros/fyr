package front

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

func waitProject(t *testing.T, base, hostID, projID string) {
	t.Helper()
	ref := hostID + "/" + projID
	// For an online host, /api/h/<id>/state is forwarded straight to the host,
	// whereas front.projectLink resolves refs in the front's own cached copy
	// (filled asynchronously by the host's project stream frame). Wait for
	// both (V0.old-routes-end, V0.flaky-project-groups-sync).
	eventually(t, fmt.Sprintf("front sees %s", ref), func() bool {
		if !frontKnows(base, ref) {
			return false
		}
		resp, err := http.Get(base + "/api/h/" + hostID + "/state")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		var st struct {
			Projects []map[string]any `json:"projects"`
		}
		if json.NewDecoder(resp.Body).Decode(&st) != nil {
			return false
		}
		for _, p := range st.Projects {
			if p["id"] == projID {
				return true
			}
		}
		return false
	})
}

func groupsOf(t *testing.T, base string) map[string]map[string]any {
	t.Helper()
	raw, _ := getStateRaw(t, base)["projectGroups"].([]any)
	out := map[string]map[string]any{}
	for _, x := range raw {
		if m, ok := x.(map[string]any); ok {
			if id, _ := m["id"].(string); id != "" {
				out[id] = m
			}
		}
	}
	return out
}

func projectByName(e interface{ Projects() []api.Project }, name string) (api.Project, bool) {
	for _, p := range e.Projects() {
		if p.Name == name {
			return p, true
		}
	}
	return api.Project{}, false
}

// Decision 0047, V0.project-groups: front.projectGroupSave replicates across
// hosts, catches up offline hosts on reconnect, preserves concurrent edits to
// different groups via per-group LWW, and keeps group_providers host-local.
func TestProjectGroupsMultiHostSyncAndHostLocalProviders(t *testing.T) {
	t.Parallel()
	a, b := newSettingsHost(t, "host-a"), newSettingsHost(t, "host-b")
	a.eng.InstallID, a.srv.ID = "HOST-AAAA", "HOST-AAAA"
	b.eng.InstallID, b.srv.ID = "HOST-BBBB", "HOST-BBBB"
	hosts := []HostConfig{{Name: "host-a", URL: a.hs.URL}, {Name: "host-b", URL: b.hs.URL}}
	fa, fb := newFront(t, hosts...), newFront(t, hosts...)
	online(t, fa.URL, 2)
	online(t, fb.URL, 2)

	// Save Personal group while both hosts are online.
	code, rep := post(t, fa.URL+"/api/front/command", `{"commandId":"g1","action":"front.projectGroupSave","args":{"id":"g_personal","name":"Personal","priority":"low","agentSettle":"auto"}}`)
	if code != 200 || rep["ok"] != true {
		t.Fatalf("save g_personal: %d %v", code, rep)
	}
	for _, u := range []string{fa.URL, fb.URL} {
		eventually(t, "g_personal on "+u, func() bool {
			g := groupsOf(t, u)["g_personal"]
			return g != nil && g["name"] == "Personal" && g["priority"] == "low" && g["agentSettle"] == "auto"
		})
	}

	// Take host-b offline; save Acme group with strictProviders=true on fa,
	// AND independently edit g_personal directly on host-b (simulating partition).
	b.setDown(true)
	eventually(t, "host-b offline", func() bool { return getState(t, fa.URL).Hosts[1]["online"] == false })

	code, rep = post(t, fa.URL+"/api/front/command", `{"commandId":"g2","action":"front.projectGroupSave","args":{"id":"g_acme","name":"Acme","priority":"high","strictProviders":true}}`)
	if code != 200 || rep["ok"] != true {
		t.Fatalf("save g_acme while b offline: %d %v", code, rep)
	}
	if r := b.eng.Command(api.Cmd{
		CommandID: "b-local-edit",
		Action:    hostkinds.KindProjectGroupsSet,
		Args: core.Args{"groups": []core.ProjectGroup{{
			ID:        "g_personal",
			Name:      "Personal Partitioned",
			Priority:  core.PriorityHigh,
			UpdatedAt: time.Now().UTC().Add(time.Second),
		}}},
	}); !r.OK {
		t.Fatalf("partitioned edit on host-b failed: %+v", r)
	}

	// Bring host-b back online: BOTH edits must converge on both hosts!
	b.setDown(false)
	eventually(t, "host-b gets g_acme", func() bool {
		for _, g := range b.eng.ProjectGroups() {
			if g.ID == "g_acme" && g.StrictProviders && g.Priority == core.PriorityHigh {
				return true
			}
		}
		return false
	})
	eventually(t, "host-a gets host-b's newer g_personal", func() bool {
		for _, g := range a.eng.ProjectGroups() {
			if g.ID == "g_personal" && g.Name == "Personal Partitioned" && g.Priority == core.PriorityHigh {
				return true
			}
		}
		return false
	})

	// Configure host-local group_providers ONLY on host-a via /api/h/HOST-AAAA/command.
	code, rep = post(t, fa.URL+"/api/h/HOST-AAAA/command", `{"commandId":"gp1","action":"projectGroup.setProviders","args":{"groupId":"g_acme","policy":{"primary":[{"profile":"claude-acme"}]}}}`)
	if code != 200 || rep["ok"] != true {
		t.Fatalf("projectGroup.setProviders on host-a: %d %v", code, rep)
	}
	if len(a.eng.GroupProviders()["g_acme"].Primary) != 1 || len(b.eng.GroupProviders()) != 0 {
		t.Fatalf("group_providers must stay host-local: a=%+v b=%+v", a.eng.GroupProviders(), b.eng.GroupProviders())
	}
	eventually(t, "front state exposes host-a groupProviders", func() bool {
		hs, _ := getStateRaw(t, fa.URL)["hosts"].([]any)
		for _, x := range hs {
			h, _ := x.(map[string]any)
			if h["id"] == "HOST-AAAA" {
				gp, _ := h["groupProviders"].(map[string]any)
				return gp != nil && gp["g_acme"] != nil
			}
		}
		return false
	})
}

// Decision 0047, V0.project-groups: deleting a group while host-b is offline
// catches up host-b on reconnect and atomically materializes host-b's member
// projects (including cross-host fields + host-b's local group_providers) AND
// replaces g.ID in host-b's local Provider.Groups with those member project IDs.
func TestProjectGroupOfflineDeleteMaterializationOnReconnect(t *testing.T) {
	t.Parallel()
	a, b := newSettingsHost(t, "host-a"), newSettingsHost(t, "host-b")
	a.eng.InstallID, a.srv.ID = "HOST-AAAA", "HOST-AAAA"
	b.eng.InstallID, b.srv.ID = "HOST-BBBB", "HOST-BBBB"
	hosts := []HostConfig{{Name: "host-a", URL: a.hs.URL}, {Name: "host-b", URL: b.hs.URL}}
	f := newFront(t, hosts...)
	online(t, f.URL, 2)

	// Create Acme group with strictProviders + policies.
	if code, rep := post(t, f.URL+"/api/front/command", `{"commandId":"g1","action":"front.projectGroupSave","args":{"id":"g_acme","name":"Acme","quiet":[{"from":"19:00","to":"08:00"}],"priority":"high","agentSettle":"auto","toolApproval":"auto","strictProviders":true}}`); code != 200 || rep["ok"] != true {
		t.Fatalf("save g_acme: %d %v", code, rep)
	}
	eventually(t, "g_acme on both hosts", func() bool {
		return len(a.eng.ProjectGroups()) == 1 && len(b.eng.ProjectGroups()) == 1
	})

	// Create a local provider on host-b scoped to g_acme, and configure host-b's local group_providers.
	if r := b.reg.Run(api.Cmd{
		CommandID: "prov-b",
		Action:    "provider.create",
		Args:      core.Args{"id": "claude-acme-b", "name": "Claude Acme B", "kind": "claude-account", "groups": []any{"g_acme"}},
	}); !r.OK {
		t.Fatalf("provider.create on b: %+v", r)
	}
	if code, rep := post(t, f.URL+"/api/h/HOST-BBBB/command", `{"commandId":"gp-b","action":"projectGroup.setProviders","args":{"groupId":"g_acme","policy":{"primary":[{"profile":"claude-acme-b"}]}}}`); code != 200 || rep["ok"] != true {
		t.Fatalf("setProviders on b: %d %v", code, rep)
	}

	// Create linked projects on host-a and host-b and put them in g_acme.
	if code, rep := post(t, f.URL+"/api/h/HOST-AAAA/command", `{"commandId":"pa","action":"project.create","args":{"name":"Acme App","groupId":"g_acme"}}`); code != 200 || rep["ok"] != true {
		t.Fatalf("create pa: %d %v", code, rep)
	}
	if code, rep := post(t, f.URL+"/api/h/HOST-BBBB/command", `{"commandId":"pb","action":"project.create","args":{"name":"Acme App","groupId":"g_acme"}}`); code != 200 || rep["ok"] != true {
		t.Fatalf("create pb: %d %v", code, rep)
	}
	pa, _ := projectByName(a.eng, "Acme App")
	pb, _ := projectByName(b.eng, "Acme App")
	waitProject(t, f.URL, "HOST-AAAA", pa.ID)
	waitProject(t, f.URL, "HOST-BBBB", pb.ID)
	if code, rep := post(t, f.URL+"/api/front/command", fmt.Sprintf(`{"commandId":"lnk","action":"front.projectLink","args":{"refs":["HOST-AAAA/%s","HOST-BBBB/%s"]}}`, pa.ID, pb.ID)); code != 200 || rep["ok"] != true {
		t.Fatalf("link projects: %d %v", code, rep)
	}

	// Take host-b offline, then delete g_acme from the front.
	b.setDown(true)
	eventually(t, "host-b offline", func() bool { return getState(t, f.URL).Hosts[1]["online"] == false })

	if code, rep := post(t, f.URL+"/api/front/command", `{"commandId":"gdel","action":"front.projectGroupDelete","args":{"id":"g_acme"}}`); code != 200 || rep["ok"] != true {
		t.Fatalf("delete g_acme: %d %v", code, rep)
	}
	// Host-a materialized immediately, and front no longer shows g_acme in live groups.
	paAfter, _ := projectByName(a.eng, "Acme App")
	if paAfter.GroupID != "" || paAfter.Priority != core.PriorityHigh || paAfter.Providers == nil || !paAfter.Providers.Strict {
		t.Fatalf("host-a did not materialize pa on delete: %+v", paAfter)
	}
	if _, exists := groupsOf(t, f.URL)["g_acme"]; exists {
		t.Fatal("deleted group should not appear in live /api/front/state projectGroups")
	}

	// Reconnect host-b: it must receive the tombstone, materialize pb with host-b's
	// local group_providers["g_acme"] + Strict, AND migrate claude-acme-b.Groups -> Projects!
	b.setDown(false)
	eventually(t, "host-b materializes pb on reconnect", func() bool {
		p, ok := projectByName(b.eng, "Acme App")
		return ok && p.GroupID == "" && p.Priority == core.PriorityHigh && p.AgentSettle == core.AgentSettleAuto &&
			p.ToolApproval == core.ToolApprovalAuto && len(p.Quiet) == 1 &&
			p.Providers != nil && p.Providers.Strict && len(p.Providers.Primary) == 1 && p.Providers.Primary[0].Profile == "claude-acme-b"
	})
	eventually(t, "host-b replaces g_acme in provider.Groups with pb.ID in provider.Projects", func() bool {
		list := b.reg.List()
		return len(list) == 1 && len(list[0].Groups) == 0 && slices.Contains(list[0].Projects, pb.ID)
	})
}

// Decision 0047, V0.project-groups: linked project group membership and overrides
// replicate via dedicated GroupAt / project.sharedGroup without touching SharedAt.
func TestLinkedProjectSharedGroupSync(t *testing.T) {
	t.Parallel()
	a, b := newSettingsHost(t, "host-a"), newSettingsHost(t, "host-b")
	a.eng.InstallID, a.srv.ID = "HOST-AAAA", "HOST-AAAA"
	b.eng.InstallID, b.srv.ID = "HOST-BBBB", "HOST-BBBB"
	hosts := []HostConfig{{Name: "host-a", URL: a.hs.URL}, {Name: "host-b", URL: b.hs.URL}}
	f := newFront(t, hosts...)
	online(t, f.URL, 2)

	if code, rep := post(t, f.URL+"/api/front/command", `{"commandId":"g1","action":"front.projectGroupSave","args":{"id":"g_acme","name":"Acme","priority":"high","agentSettle":"auto"}}`); code != 200 || rep["ok"] != true {
		t.Fatalf("save g_acme: %d %v", code, rep)
	}
	eventually(t, "g_acme on both hosts", func() bool {
		return len(a.eng.ProjectGroups()) == 1 && len(b.eng.ProjectGroups()) == 1
	})

	// Create and link two projects.
	post(t, f.URL+"/api/h/HOST-AAAA/command", `{"commandId":"pa","action":"project.create","args":{"name":"Acme Core"}}`)
	post(t, f.URL+"/api/h/HOST-BBBB/command", `{"commandId":"pb","action":"project.create","args":{"name":"Acme Core"}}`)
	pa, _ := projectByName(a.eng, "Acme Core")
	pb, _ := projectByName(b.eng, "Acme Core")
	waitProject(t, f.URL, "HOST-AAAA", pa.ID)
	waitProject(t, f.URL, "HOST-BBBB", pb.ID)
	code, rep := post(t, f.URL+"/api/front/command", fmt.Sprintf(`{"commandId":"lnk","action":"front.projectLink","args":{"refs":["HOST-AAAA/%s","HOST-BBBB/%s"]}}`, pa.ID, pb.ID))
	if code != 200 || rep["ok"] != true {
		t.Fatalf("link: %d %v", code, rep)
	}
	link := rep["result"].(map[string]any)["link"].(string)

	// Join g_acme on host-a -> must propagate via project.sharedGroup to host-b!
	if code, rep := post(t, f.URL+"/api/h/HOST-AAAA/command", fmt.Sprintf(`{"commandId":"join","action":"project.update","args":{"id":%q,"groupId":"g_acme"}}`, pa.ID)); code != 200 || rep["ok"] != true {
		t.Fatalf("join group on a: %d %v", code, rep)
	}
	eventually(t, "host-b receives groupId via project.sharedGroup", func() bool {
		p, ok := projectByName(b.eng, "Acme Core")
		return ok && p.GroupID == "g_acme" && p.Effective != nil && p.Effective.Priority == core.PriorityHigh
	})

	// Editing name via front.projectShared must not clobber groupId or own.
	if code, rep := post(t, f.URL+"/api/front/command", fmt.Sprintf(`{"commandId":"ren","action":"front.projectShared","args":{"link":%q,"name":"Acme Platform"}}`, link)); code != 200 || rep["ok"] != true {
		t.Fatalf("front.projectShared rename: %d %v", code, rep)
	}
	eventually(t, "both hosts renamed with groupId intact", func() bool {
		p1, ok1 := projectByName(a.eng, "Acme Platform")
		p2, ok2 := projectByName(b.eng, "Acme Platform")
		return ok1 && ok2 && p1.GroupID == "g_acme" && p2.GroupID == "g_acme" && p1.Own.IsZero() && p2.Own.IsZero()
	})

	// Editing priority via front.projectShared on grouped linked project marks own.priority=true on both hosts.
	if code, rep := post(t, f.URL+"/api/front/command", fmt.Sprintf(`{"commandId":"prio","action":"front.projectShared","args":{"link":%q,"priority":"low"}}`, link)); code != 200 || rep["ok"] != true {
		t.Fatalf("front.projectShared priority: %d %v", code, rep)
	}
	eventually(t, "both hosts mark own.priority=true", func() bool {
		p1, ok1 := projectByName(a.eng, "Acme Platform")
		p2, ok2 := projectByName(b.eng, "Acme Platform")
		return ok1 && ok2 && p1.Own.Priority && p2.Own.Priority && p1.Effective.Priority == core.PriorityLow && p2.Effective.Priority == core.PriorityLow
	})

	// Configure host-b local group_providers, then ungroup on host-a -> host-b must materialize its own local group_providers!
	if code, rep := post(t, f.URL+"/api/h/HOST-BBBB/command", `{"commandId":"gp-b2","action":"projectGroup.setProviders","args":{"groupId":"g_acme","policy":{"primary":[{"profile":"claude-b"}]}}}`); code != 200 || rep["ok"] != true {
		t.Fatalf("setProviders b: %d %v", code, rep)
	}
	if code, rep := post(t, f.URL+"/api/h/HOST-AAAA/command", fmt.Sprintf(`{"commandId":"ungroup","action":"project.update","args":{"id":%q,"groupId":""}}`, pa.ID)); code != 200 || rep["ok"] != true {
		t.Fatalf("ungroup on a: %d %v", code, rep)
	}
	eventually(t, "host-b ungroups via project.sharedGroup and materializes local group_providers", func() bool {
		p2, ok := projectByName(b.eng, "Acme Platform")
		return ok && p2.GroupID == "" && p2.AgentSettle == core.AgentSettleAuto && p2.Priority == core.PriorityLow &&
			p2.Providers != nil && len(p2.Providers.Primary) == 1 && p2.Providers.Primary[0].Profile == "claude-b"
	})
}

// groupedLink is a project linked on host-a and host-b and grouped in g_acme
// on both, with its link.
func groupedLink(t *testing.T) (a, b *settingsHost, front, link string) {
	t.Helper()
	a, b = newSettingsHost(t, "host-a"), newSettingsHost(t, "host-b")
	a.eng.InstallID, a.srv.ID = "HOST-AAAA", "HOST-AAAA"
	b.eng.InstallID, b.srv.ID = "HOST-BBBB", "HOST-BBBB"
	f := newFront(t, HostConfig{Name: "host-a", URL: a.hs.URL}, HostConfig{Name: "host-b", URL: b.hs.URL})
	online(t, f.URL, 2)
	if code, rep := post(t, f.URL+"/api/front/command", `{"commandId":"g1","action":"front.projectGroupSave","args":{"id":"g_acme","name":"Acme","priority":"high"}}`); code != 200 || rep["ok"] != true {
		t.Fatalf("save g_acme: %d %v", code, rep)
	}
	eventually(t, "g_acme on both hosts", func() bool {
		return len(a.eng.ProjectGroups()) == 1 && len(b.eng.ProjectGroups()) == 1
	})
	post(t, f.URL+"/api/h/HOST-AAAA/command", `{"commandId":"pa","action":"project.create","args":{"name":"Acme Core"}}`)
	post(t, f.URL+"/api/h/HOST-BBBB/command", `{"commandId":"pb","action":"project.create","args":{"name":"Acme Core"}}`)
	pa, _ := projectByName(a.eng, "Acme Core")
	pb, _ := projectByName(b.eng, "Acme Core")
	waitProject(t, f.URL, "HOST-AAAA", pa.ID)
	waitProject(t, f.URL, "HOST-BBBB", pb.ID)
	code, rep := post(t, f.URL+"/api/front/command", fmt.Sprintf(`{"commandId":"lnk","action":"front.projectLink","args":{"refs":["HOST-AAAA/%s","HOST-BBBB/%s"]}}`, pa.ID, pb.ID))
	if code != 200 || rep["ok"] != true {
		t.Fatalf("link: %d %v", code, rep)
	}
	link = rep["result"].(map[string]any)["link"].(string)
	if code, rep := post(t, f.URL+"/api/h/HOST-AAAA/command", fmt.Sprintf(`{"commandId":"join","action":"project.update","args":{"id":%q,"groupId":"g_acme"}}`, pa.ID)); code != 200 || rep["ok"] != true {
		t.Fatalf("join group on a: %d %v", code, rep)
	}
	eventually(t, "both grouped, in the front's copy too", func() bool {
		p, ok := projectByName(b.eng, "Acme Core")
		if !ok || p.GroupID != "g_acme" {
			return false
		}
		fw := testFront(t, f.URL)
		fw.mu.Lock()
		defer fw.mu.Unlock()
		ms := fw.linksLocked()[link]
		for _, m := range ms {
			if gid, _ := m.p["groupId"].(string); gid != "g_acme" {
				return false
			}
		}
		return len(ms) == 2
	})
	return a, b, f.URL, link
}

// sharedPriority runs front.projectShared {priority: low} and returns its failed.
func sharedPriority(t *testing.T, front, link string) []any {
	t.Helper()
	code, rep := post(t, front+"/api/front/command", fmt.Sprintf(`{"commandId":%q,"action":"front.projectShared","args":{"link":%q,"priority":"low"}}`, probe(), link))
	if code != 200 || rep["ok"] != true {
		t.Fatalf("front.projectShared priority: %d %v", code, rep)
	}
	failed, _ := rep["result"].(map[string]any)["failed"].([]any)
	return failed
}

// An edit of a grouped linked project whose own mark no member stored is
// reported: nothing would heal it, and the value would snap back to the group's.
func TestProjectSharedOwnMarkFailsEverywhere(t *testing.T) {
	t.Parallel()
	a, b, front, link := groupedLink(t)
	for _, h := range []*settingsHost{a, b} {
		h.refuse.Store(&hostRefusal{core.KindProjectSharedGroup, 500, "disk full"})
	}
	failed := sharedPriority(t, front, link)
	hosts := map[any]string{}
	for _, e := range failed {
		m := e.(map[string]any)
		hosts[m["host"]], _ = m["error"].(string)
	}
	if len(failed) != 2 || hosts["HOST-AAAA"] != "host-a: disk full" || hosts["HOST-BBBB"] != "host-b: disk full" {
		t.Fatalf("failed: %v", failed)
	}
}

// One member that stored the own mark is enough: syncGroupsLocked copies it
// to the other, so a partial miss is not the owner's error.
func TestProjectSharedOwnMarkFailsOnOne(t *testing.T) {
	t.Parallel()
	a, b, front, link := groupedLink(t)
	b.refuse.Store(&hostRefusal{core.KindProjectSharedGroup, 500, "disk full"})
	if failed := sharedPriority(t, front, link); len(failed) != 0 {
		t.Fatalf("a partial miss reported: %v", failed)
	}
	if p, _ := projectByName(a.eng, "Acme Core"); !p.Own.Priority || p.Effective == nil || p.Effective.Priority != core.PriorityLow {
		t.Fatalf("host-a: own %v effective %v", p.Own, p.Effective)
	}
}

// A host too old for project.sharedGroup never takes the own mark, however
// often it is copied: it is reported though the other member has the mark.
func TestProjectSharedOwnMarkOldHost(t *testing.T) {
	t.Parallel()
	_, b, front, link := groupedLink(t)
	b.refuse.Store(&hostRefusal{core.KindProjectSharedGroup, 400, "unknown action " + core.KindProjectSharedGroup})
	failed := sharedPriority(t, front, link)
	if len(failed) != 1 {
		t.Fatalf("failed: %v", failed)
	}
	m := failed[0].(map[string]any)
	if m["host"] != "HOST-BBBB" || m["error"] != "host-b needs an update of Fyr to link projects" {
		t.Fatalf("failed: %v", failed)
	}
}
