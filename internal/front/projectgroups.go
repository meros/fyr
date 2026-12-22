package front

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/kvstore"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/stream"
)

// Decision 0047, V0.project-groups: cross-host replicated project groups.
// front.projectGroupSave and front.projectGroupDelete write to every online
// host via host.projectGroupsSet (per-group LWW merge on UpdatedAt, tombstones
// win over older live edits and are pruned after 90 days), persist a copy on
// the front, and catch up offline hosts on reconnect (following hostorder.go
// and hostmarks.go).

const (
	KindProjectGroupSave   = "front.projectGroupSave"
	KindProjectGroupDelete = "front.projectGroupDelete"
	projectGroupsKey       = "front.projectGroups"
)

// groupStore is the front's copy of the replicated project groups,
// tombstones included, and its KV record. Front.mu guards it: every use
// merges it with the hosts' copies, which that lock guards too.
type groupStore struct {
	store kvstore.Table
	logf  func(format string, args ...any)
	byID  map[string]core.ProjectGroup
}

func (s *groupStore) load() {
	if s.store == nil {
		return
	}
	raw, err := s.store.GetKV(projectGroupsKey)
	if err != nil || raw == "" {
		return
	}
	var list []core.ProjectGroup
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return
	}
	for _, g := range list {
		if core.ValidGroupID(g.ID) {
			s.set(*core.CloneProjectGroup(&g))
		}
	}
}

// set stores one group, live or deleted.
func (s *groupStore) set(g core.ProjectGroup) {
	if s.byID == nil {
		s.byID = map[string]core.ProjectGroup{}
	}
	s.byID[g.ID] = g
}

// save writes list, which the caller owns, to KV; it needs no lock.
func (s *groupStore) save(list []core.ProjectGroup) {
	if s.store == nil {
		return
	}
	b, _ := json.Marshal(list)
	if err := s.store.SetKV(projectGroupsKey, string(b)); err != nil {
		s.logf("front: project groups: %v", err)
	}
}

// projectGroupsOf reads a host's replicated groups from its state or stream frame.
func projectGroupsOf(v any) map[string]core.ProjectGroup {
	out := map[string]core.ProjectGroup{}
	if v == nil {
		return out
	}
	if m, ok := v.(map[string]any); ok {
		v = m["groups"]
	}
	if v == nil {
		return out
	}
	b, err := json.Marshal(v)
	if err != nil {
		return out
	}
	var list []core.ProjectGroup
	if err := json.Unmarshal(b, &list); err != nil {
		return out
	}
	for _, g := range list {
		if core.ValidGroupID(g.ID) {
			out[g.ID] = g
		}
	}
	return out
}

// groupProvidersOf reads a host's host-local group provider policies from its state.
func groupProvidersOf(v any) map[string]core.ProviderPolicy {
	if v == nil {
		return nil
	}
	if m, ok := v.(map[string]any); ok {
		if inner, has := m["groupProviders"]; has {
			v = inner
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out map[string]core.ProviderPolicy
	if err := json.Unmarshal(b, &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}

func sortedGroups(m map[string]core.ProjectGroup, includeDeleted bool) []core.ProjectGroup {
	out := make([]core.ProjectGroup, 0, len(m))
	for _, g := range m {
		if !includeDeleted && g.DeletedAt != nil {
			continue
		}
		out = append(out, *core.CloneProjectGroup(&g))
	}
	sort.Slice(out, func(i, j int) bool {
		if includeDeleted {
			return out[i].ID < out[j].ID
		}
		ni, nj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// mergedGroupsLocked merges the front's stored groups with every followed
// host's copy using per-group LWW rules and prunes >90d tombstones.
// The caller holds f.mu.
func (f *Front) mergedGroupsLocked(now time.Time) map[string]core.ProjectGroup {
	acc := map[string]*core.ProjectGroup{}
	for id, g := range f.groups.byID {
		cp := g
		acc[id] = core.CloneProjectGroup(&cp)
	}
	for _, l := range f.all() {
		hm := projectGroupsOf(l.env["projectGroups"])
		if len(hm) == 0 {
			continue
		}
		inc := make(map[string]*core.ProjectGroup, len(hm))
		for id, g := range hm {
			cp := g
			inc[id] = &cp
		}
		acc, _, _, _ = core.MergeProjectGroups(acc, inc, now)
	}
	// Prune tombstones older than 90 days even if no host brought updates.
	acc, _, _, _ = core.MergeProjectGroups(acc, nil, now)
	out := make(map[string]core.ProjectGroup, len(acc))
	for id, g := range acc {
		out[id] = *g
	}
	return out
}

// shownGroupsLocked returns live project groups for browsers, sorted by name.
func (f *Front) shownGroupsLocked() []core.ProjectGroup {
	return sortedGroups(f.mergedGroupsLocked(time.Now()), false)
}

// publishGroupsLocked sends the live groups to browsers; the caller holds f.mu.
func (f *Front) publishGroupsLocked() {
	if b, err := json.Marshal(map[string]any{"groups": f.shownGroupsLocked()}); err == nil {
		f.publishFront(stream.FrameProjectGroups, b)
	}
}

func groupsDigest(gs []core.ProjectGroup) string {
	b, _ := json.Marshal(gs)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func (f *Front) pushGroups(ctx context.Context, l *link, actor principal.Principal, origin string, gs []core.ProjectGroup, commandID string) error {
	body, _ := json.Marshal(map[string]any{
		"commandId": commandID,
		"action":    hostkinds.KindProjectGroupsSet,
		"args":      map[string]any{"groups": gs},
	})
	ctx, cancel := context.WithTimeout(ctx, hostCallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", l.base.String()+"/api/command", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.doHost(l, req, actor, origin)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: %s", l.name(), resp.Status)
	}
	return nil
}

// hostNeedsGroups reports whether merged contains any group that wins over
// hostMap (missing, newer UpdatedAt, or tombstone beating equal-time live).
func hostNeedsGroups(merged, hostMap map[string]core.ProjectGroup) []core.ProjectGroup {
	var diff []core.ProjectGroup
	for id, mg := range merged {
		mCopy := mg
		var local *core.ProjectGroup
		if hg, ok := hostMap[id]; ok {
			hCopy := hg
			local = &hCopy
		}
		if core.GroupWins(local, &mCopy) {
			diff = append(diff, *core.CloneProjectGroup(&mCopy))
		}
	}
	sort.Slice(diff, func(i, j int) bool { return diff[i].ID < diff[j].ID })
	return diff
}

// catchUpGroupsLocked pushes newer groups (and tombstones) to l and any other
// online host that is behind the merged view, and updates f.groups if l brought
// newer entries. The caller holds f.mu.
func (f *Front) catchUpGroupsLocked(l *link) {
	now := time.Now()
	merged := f.mergedGroupsLocked(now)
	if len(merged) == 0 {
		return
	}
	// Persist any newer groups learned from l into f.groups.
	frontChanged := len(hostNeedsGroups(merged, f.groups.byID)) > 0
	if frontChanged {
		f.groups.byID = merged
		list := sortedGroups(merged, true)
		f.goSync(func(context.Context) {
			f.groups.save(list)
		})
	}
	for _, target := range f.all() {
		if !target.online {
			continue
		}
		hostMap := projectGroupsOf(target.env["projectGroups"])
		diff := hostNeedsGroups(merged, hostMap)
		if len(diff) == 0 {
			continue
		}
		cmdID := "projectGroups:" + groupsDigest(diff) + ":" + target.name()
		t, gs, id := target, diff, cmdID
		f.goSync(func(ctx context.Context) {
			if err := f.pushGroups(ctx, t, principal.Principal{}, "", gs, id); err != nil {
				f.opt.Logf("front: project groups to %s: %v", t.name(), err)
			}
		})
	}
}

// projectGroupSaveCommand runs front.projectGroupSave {id?, name, quiet?,
// priority?, agentSettle?, toolApproval?, strictProviders?}.
func (f *Front) projectGroupSaveCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	actor, origin := f.principalOf(r), originOf(r)
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		f.mu.Lock()
		merged := f.mergedGroupsLocked(time.Now())
		id, _ := args["id"].(string)
		id = strings.TrimSpace(id)
		var g core.ProjectGroup
		var existing core.ProjectGroup
		hasExisting := false
		if id == "" {
			g = core.ProjectGroup{ID: core.NewGroupID()}
		} else {
			if !core.ValidGroupID(id) {
				f.mu.Unlock()
				return 400, api.Reply{Error: "group id must start with g_ and use lowercase letters, digits, - or _", Status: 400}
			}
			if cur, ok := merged[id]; ok {
				if cur.DeletedAt != nil {
					f.mu.Unlock()
					return 409, api.Reply{Error: "project group " + id + " was deleted", Status: 409}
				}
				existing = cur
				hasExisting = true
				g = *core.CloneProjectGroup(&cur)
			} else {
				g = core.ProjectGroup{ID: id}
			}
		}
		f.mu.Unlock()

		if v, ok := args["name"]; ok {
			s, ok := v.(string)
			if !ok {
				return 400, api.Reply{Error: "name must be a string", Status: 400}
			}
			g.Name = strings.TrimSpace(s)
		}
		if raw, ok := args["quiet"]; ok {
			var qs core.QuietHours
			if raw != nil {
				b, _ := json.Marshal(raw)
				if err := json.Unmarshal(b, &qs); err != nil {
					return 400, api.Reply{Error: "quiet must be a list of {from, to, days?}", Status: 400}
				}
			}
			g.Quiet = qs
		}
		if raw, ok := args["priority"]; ok {
			if raw == nil {
				g.Priority = ""
			} else if s, ok := raw.(string); ok {
				g.Priority = s
			} else {
				return 400, api.Reply{Error: "priority must be high, normal or low", Status: 400}
			}
		}
		if raw, ok := args["agentSettle"]; ok {
			if raw == nil {
				g.AgentSettle = ""
			} else if s, ok := raw.(string); ok {
				g.AgentSettle = s
			} else {
				return 400, api.Reply{Error: "agentSettle must be ask or auto", Status: 400}
			}
		}
		if raw, ok := args["toolApproval"]; ok {
			if raw == nil {
				g.ToolApproval = ""
			} else if s, ok := raw.(string); ok {
				g.ToolApproval = s
			} else {
				return 400, api.Reply{Error: "toolApproval must be ask or auto", Status: 400}
			}
		}
		if raw, ok := args["strictProviders"]; ok {
			b, ok := raw.(bool)
			if !ok {
				return 400, api.Reply{Error: "strictProviders must be a boolean", Status: 400}
			}
			g.StrictProviders = b
		}

		now := time.Now().UTC()
		if hasExisting && !now.After(existing.UpdatedAt) {
			now = existing.UpdatedAt.Add(time.Millisecond)
		}
		g.UpdatedAt = now
		g.DeletedAt = nil
		if err := g.Validate(); err != nil {
			return 400, api.Reply{Error: err.Error(), Status: 400}
		}

		f.mu.Lock()
		f.groups.set(g)
		var on []*link
		for _, l := range f.all() {
			if l.online {
				on = append(on, l)
			}
		}
		snapshot := f.mergedGroupsLocked(time.Now())
		f.groups.byID = snapshot
		list := sortedGroups(snapshot, true)
		f.publishGroupsLocked()
		f.mu.Unlock()

		f.groups.save(list)

		stored := []string{}
		for _, l := range on {
			if err := f.pushGroups(context.Background(), l, actor, origin, []core.ProjectGroup{g}, commandID+":"+l.name()); err != nil {
				f.opt.Logf("front: project groups to %s: %v", l.name(), err)
				continue
			}
			stored = append(stored, l.name())
		}
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"id": g.ID, "group": g, "stored": stored}}
	})
}

// projectGroupDeleteCommand runs front.projectGroupDelete {id}: stamps a
// tombstone (preserving the group's last live fields for offline materialization)
// and pushes it to every online host; offline hosts catch up on reconnect.
func (f *Front) projectGroupDeleteCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	actor, origin := f.principalOf(r), originOf(r)
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		id, _ := args["id"].(string)
		id = strings.TrimSpace(id)
		if !core.ValidGroupID(id) {
			return 400, api.Reply{Error: "group id must start with g_ and use lowercase letters, digits, - or _", Status: 400}
		}
		f.mu.Lock()
		merged := f.mergedGroupsLocked(time.Now())
		cur, ok := merged[id]
		if !ok {
			f.mu.Unlock()
			return 404, api.Reply{Error: "no project group " + id, Status: 404}
		}
		var delAt time.Time
		if cur.DeletedAt != nil {
			delAt = *cur.DeletedAt
		} else {
			delAt = time.Now().UTC()
			if !delAt.After(cur.UpdatedAt) {
				delAt = cur.UpdatedAt.Add(time.Millisecond)
			}
			cur.DeletedAt = &delAt
			cur.UpdatedAt = delAt
		}
		f.groups.set(cur)
		var on []*link
		for _, l := range f.all() {
			if l.online {
				on = append(on, l)
			}
		}
		snapshot := f.mergedGroupsLocked(time.Now())
		f.groups.byID = snapshot
		list := sortedGroups(snapshot, true)
		f.publishGroupsLocked()
		f.mu.Unlock()

		f.groups.save(list)

		stored := []string{}
		for _, l := range on {
			if err := f.pushGroups(context.Background(), l, actor, origin, []core.ProjectGroup{cur}, commandID+":"+l.name()); err != nil {
				f.opt.Logf("front: project group delete to %s: %v", l.name(), err)
				continue
			}
			stored = append(stored, l.name())
		}
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"id": id, "deletedAt": delAt, "stored": stored}}
	})
}
