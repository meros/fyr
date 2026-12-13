package engine

import (
	"encoding/json"
	"log"
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/stream"
)

// providerReloader is implemented by *provider.Registry so the engine can
// refresh in-memory providers after an atomic SQLite transaction updates
// Provider.Groups on group deletion (decision 0047).
type providerReloader interface {
	Reload() error
}

// loadProjectGroups reads stored project groups (including tombstones).
// Call with e.mu held.
func (e *Engine) loadProjectGroups() error {
	gs, err := e.st.ProjectGroups()
	if err != nil {
		return err
	}
	for _, g := range gs {
		e.groups[g.ID] = g
	}
	return nil
}

// loadGroupProviders reads this host's host-local group provider policies.
// Call with e.mu held.
func (e *Engine) loadGroupProviders() error {
	gps, err := e.st.GroupProviders()
	if err != nil {
		return err
	}
	for id, pol := range gps {
		e.groupProviders[id] = pol
	}
	return nil
}

// projectEnvLocked returns a ProjectEnv view of e.groups and e.groupProviders.
// Call with e.mu held.
func (e *Engine) projectEnvLocked() core.ProjectEnv {
	return core.ProjectEnv{
		Groups:         e.groups,
		GroupProviders: e.groupProviders,
	}
}

// resolveProjectLocked resolves p through the single pure core.ResolveProject
// path using e.groups and e.groupProviders. Call with e.mu held.
func (e *Engine) resolveProjectLocked(p *core.Project) core.ResolvedProject {
	if p == nil {
		return core.ResolvedProject{}
	}
	return core.ResolveProject(p, e.groups[p.GroupID], e.groupProviders[p.GroupID])
}

// resolveProjectByIDLocked resolves project id through core.ResolveProject.
// Call with e.mu held.
func (e *Engine) resolveProjectByIDLocked(id string) core.ResolvedProject {
	if id == "" {
		return core.ResolvedProject{}
	}
	return e.resolveProjectLocked(e.projects[id])
}

// ProjectGroups returns a sorted copy of all stored project groups (including
// tombstones for cross-host replication, decision 0047).
func (e *Engine) ProjectGroups() []core.ProjectGroup {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.projectGroupsLocked()
}

func (e *Engine) projectGroupsLocked() []core.ProjectGroup {
	out := make([]core.ProjectGroup, 0, len(e.groups))
	for _, g := range e.groups {
		out = append(out, *core.CloneProjectGroup(g))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// GroupProviders returns a copy of this host's host-local group provider
// policies keyed by group id (decision 0047).
func (e *Engine) GroupProviders() map[string]core.ProviderPolicy {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.groupProvidersLocked()
}

func (e *Engine) groupProvidersLocked() map[string]core.ProviderPolicy {
	out := make(map[string]core.ProviderPolicy, len(e.groupProviders))
	for id, pol := range e.groupProviders {
		if pol != nil && !pol.IsEmpty() {
			out[id] = *core.CloneProviderPolicy(pol)
		}
	}
	return out
}

// setProjectGroups merges incoming groups per-ID (LWW, tombstones win over
// older live edits, pruned after 90 days), atomically materializes projects
// and Provider.Groups for any group transitioning to deleted, rebuilds engine
// ranks and quietSent, and broadcasts FrameProjectGroups, affected FrameProject
// and affected FrameThread frames (decision 0047 §2–§3).
func (e *Engine) setProjectGroups(incoming []core.ProjectGroup) ([]core.ProjectGroup, error) {
	incMap := make(map[string]*core.ProjectGroup, len(incoming))
	for i := range incoming {
		g := incoming[i]
		incMap[g.ID] = core.CloneProjectGroup(&g)
	}

	e.mu.Lock()
	now := e.Now()
	merged, changed, newlyDeleted, pruned := core.MergeProjectGroups(e.groups, incMap, now)
	if len(changed) == 0 && len(pruned) == 0 {
		kept := e.projectGroupsLocked()
		e.mu.Unlock()
		return kept, nil
	}

	changedSet := map[string]bool{}
	for _, id := range changed {
		changedSet[id] = true
	}

	// Prepare atomic materializations for any group transitioning to deleted.
	materialized := map[string]*core.Project{}
	membersByDeleted := map[string][]string{}
	deletedGroupProvs := map[string]bool{}
	for gid, preDelete := range newlyDeleted {
		var delAt time.Time
		if g := merged[gid]; g != nil && g.DeletedAt != nil {
			delAt = *g.DeletedAt
		} else if inc := incMap[gid]; inc != nil && inc.DeletedAt != nil {
			delAt = *inc.DeletedAt
		} else {
			delAt = now.UTC()
		}
		gp := e.groupProviders[gid]
		if gp != nil {
			deletedGroupProvs[gid] = true
		}
		for _, p := range e.projects {
			if p.GroupID != gid {
				continue
			}
			cp := cloneProject(p)
			core.MaterializeProject(cp, preDelete, gp)
			if !delAt.After(cp.GroupAt) {
				cp.GroupAt = cp.GroupAt.Add(time.Millisecond)
			} else {
				cp.GroupAt = delAt
			}
			materialized[cp.ID] = cp
			membersByDeleted[gid] = append(membersByDeleted[gid], cp.ID)
		}
		slices.Sort(membersByDeleted[gid])
	}

	// Capture before-state of every affected project for thread quiet diffs.
	affectedProjects := map[string]bool{}
	beforeQuiet := map[string]core.QuietHours{}
	beforeQuietKeys := map[string]string{}
	for pid, p := range e.projects {
		if materialized[pid] != nil || (p.GroupID != "" && changedSet[p.GroupID]) {
			affectedProjects[pid] = true
			beforeQuiet[pid] = e.resolveProjectLocked(p).Quiet
			beforeQuietKeys[pid] = quietKey(e.quietUntil(pid, now))
		}
	}

	providersMutated := false
	if _, err := e.st.Write(func(tx *store.Tx) error {
		for _, gid := range changed {
			if g := merged[gid]; g != nil {
				if err := tx.PutProjectGroup(g); err != nil {
					return err
				}
			}
		}
		for _, gid := range pruned {
			if err := tx.DeleteProjectGroup(gid); err != nil {
				return err
			}
		}
		for _, p := range materialized {
			if err := tx.PutProject(p); err != nil {
				return err
			}
		}
		for gid := range deletedGroupProvs {
			if err := tx.DeleteGroupProvider(gid); err != nil {
				return err
			}
		}
		if len(newlyDeleted) > 0 {
			rows, err := tx.Providers()
			if err != nil {
				return err
			}
			for _, sp := range rows {
				var prov provider.Provider
				if err := json.Unmarshal(sp.Data, &prov); err != nil {
					return err
				}
				if len(prov.Groups) == 0 {
					continue
				}
				mutated := false
				keptGroups := make([]string, 0, len(prov.Groups))
				for _, gid := range prov.Groups {
					if _, del := newlyDeleted[gid]; del {
						mutated = true
						for _, pid := range membersByDeleted[gid] {
							if !slices.Contains(prov.Projects, pid) {
								prov.Projects = append(prov.Projects, pid)
							}
						}
						continue
					}
					keptGroups = append(keptGroups, gid)
				}
				if mutated {
					if len(keptGroups) == 0 {
						prov.Groups = nil
					} else {
						prov.Groups = keptGroups
					}
					b, err := json.Marshal(prov)
					if err != nil {
						return err
					}
					if err := tx.PutProvider(sp.ID, sp.Pos, b); err != nil {
						return err
					}
					providersMutated = true
				}
			}
		}
		return nil
	}); err != nil {
		e.mu.Unlock()
		return nil, err
	}

	// Commit in-memory state.
	e.groups = merged
	if len(materialized) > 0 {
		e.projects = maps.Clone(e.projects)
		for pid, p := range materialized {
			e.projects[pid] = p
		}
	}
	for gid := range deletedGroupProvs {
		delete(e.groupProviders, gid)
	}

	// Engine cache invalidation: ranks, quietSent, affected thread DTOs.
	e.publishRanksLocked()
	var shows []api.Thread
	quietChangedProjects := map[string]bool{}
	for pid := range affectedProjects {
		afterKey := quietKey(e.quietUntil(pid, now))
		e.quietSent[pid] = afterKey
		afterQuiet := e.resolveProjectByIDLocked(pid).Quiet
		if beforeQuietKeys[pid] != afterKey || !sameJSON(beforeQuiet[pid], afterQuiet) {
			quietChangedProjects[pid] = true
		}
	}
	if len(quietChangedProjects) > 0 {
		for tid, t := range e.threads {
			if quietChangedProjects[t.ProjectID] {
				e.bump(tid)
				shows = append(shows, e.dto(t, now))
			}
		}
		for tid, r := range e.cold { // V0.cold-threads-engine: the row shows the quiet hours
			if quietChangedProjects[r.t.ProjectID] {
				e.bump(tid)
				shows = append(shows, e.coldDTO(tid, r, now))
			}
		}
	}
	kept := e.projectGroupsLocked()
	groupProvs := e.groupProvidersLocked()
	e.mu.Unlock()

	if providersMutated {
		if rel, ok := e.Providers.(providerReloader); ok {
			if err := rel.Reload(); err != nil {
				log.Printf("project groups: reload providers: %v", err)
			}
		}
	}
	if e.Hub != nil {
		e.Hub.Send(stream.FrameProjectGroups, map[string]any{"groups": kept})
		if len(deletedGroupProvs) > 0 {
			e.Hub.Send(stream.FrameGroupProviders, map[string]any{"groupProviders": groupProvs})
		}
		if len(affectedProjects) > 0 {
			for _, d := range e.Projects() {
				if affectedProjects[d.ID] {
					e.Hub.Send(stream.FrameProject, d)
				}
			}
		}
		for _, td := range shows {
			e.Hub.Send(stream.FrameThread, td)
		}
	}
	return kept, nil
}

// setGroupProviders updates this host's host-local ProviderPolicy for groupID
// and broadcasts FrameGroupProviders and affected FrameProject frames
// (decision 0047 §1).
func (e *Engine) setGroupProviders(groupID string, pol *core.ProviderPolicy) (map[string]any, int, error) {
	e.mu.Lock()
	g := e.groups[groupID]
	if g == nil || g.DeletedAt != nil {
		e.mu.Unlock()
		return nil, 404, &core.Rejection{Code: core.RejectNotFound, Reason: "no project group " + groupID}
	}
	if _, err := e.st.Write(func(tx *store.Tx) error {
		return tx.PutGroupProvider(groupID, pol)
	}); err != nil {
		e.mu.Unlock()
		return nil, 500, err
	}
	if pol == nil || pol.IsEmpty() {
		delete(e.groupProviders, groupID)
		pol = nil
	} else {
		e.groupProviders[groupID] = core.CloneProviderPolicy(pol)
	}
	affected := map[string]bool{}
	for pid, p := range e.projects {
		if p.GroupID == groupID && !p.OwnProviders {
			affected[pid] = true
		}
	}
	allProvs := e.groupProvidersLocked()
	e.mu.Unlock()

	if e.Hub != nil {
		e.Hub.Send(stream.FrameGroupProviders, map[string]any{"groupProviders": allProvs})
		if len(affected) > 0 {
			for _, d := range e.Projects() {
				if affected[d.ID] {
					e.Hub.Send(stream.FrameProject, d)
				}
			}
		}
	}
	res := map[string]any{"groupId": groupID}
	if pol != nil {
		res["policy"] = pol
	}
	return res, 200, nil
}
