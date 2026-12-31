package engine

import (
	"slices"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/providerpick"
)

// cloneProject returns a shallow copy of p with its ProviderPolicy cloned so
// callers can inspect it after releasing e.mu.
func cloneProject(p *core.Project) *core.Project {
	if p == nil {
		return nil
	}
	cp := *p
	if p.Providers != nil {
		pol := *p.Providers
		pol.Primary = slices.Clone(p.Providers.Primary)
		pol.Fallback = slices.Clone(p.Providers.Fallback)
		cp.Providers = &pol
	}
	return &cp
}

// resolveProjectCopy resolves the target project by explicit projectID when
// present, else by MatchFolder(e.projects, cwd). Returns (nil, false) only when
// an explicit projectID does not exist. Call without e.mu.
func (e *Engine) resolveProjectCopy(projectID, cwd string) (*core.Project, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if projectID != "" {
		p := e.projects[projectID]
		if p == nil {
			return nil, false
		}
		return cloneProject(p), true
	}
	if dir := strings.TrimSpace(cwd); dir != "" {
		dir = hostfs.ExpandHome(dir, "")
		if pid := core.MatchFolder(e.projects, dir); pid != "" {
			return cloneProject(e.projects[pid]), true
		}
	}
	return nil, true
}

// projectForThread returns a copy of threadID's project (or nil for scratch or
// unknown thread). Call without e.mu.
func (e *Engine) projectForThread(threadID string) *core.Project {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.threads[threadID]
	if t == nil {
		return nil
	}
	pid := t.ProjectID
	if pid == "" && !t.ProjectManual && t.Cwd != "" {
		pid = core.MatchFolder(e.projects, t.Cwd)
	}
	if pid == "" {
		return nil
	}
	return cloneProject(e.projects[pid])
}

// lookupProfiles reads the host's profiles via ProfileList without e.mu.
func (e *Engine) lookupProfiles() ([]provider.Profile, bool) {
	if e.ProfileList == nil {
		return nil, false
	}
	return e.ProfileList(), true
}

// defaultProfile is the host's default provider (provider.DefaultProfile),
// "" without providers. It reads no engine state, so it may be called
// under e.mu.
func (e *Engine) defaultProfile() string {
	ps, _ := e.lookupProfiles()
	return provider.DefaultProfile(ps)
}

// resolveProjectPolicy resolves project's effective provider policy and active
// group through core.ResolveProject. Call without e.mu.
func (e *Engine) resolveProjectPolicy(project *core.Project) (core.ProviderPolicy, *core.ProjectGroup) {
	if project == nil {
		return core.ProviderPolicy{}, nil
	}
	e.mu.Lock()
	var g *core.ProjectGroup
	var gp *core.ProviderPolicy
	if project.GroupID != "" {
		g = core.CloneProjectGroup(e.groups[project.GroupID])
		gp = core.CloneProviderPolicy(e.groupProviders[project.GroupID])
	}
	e.mu.Unlock()
	return core.ResolveProject(project, g, gp).EffectiveProviderPolicy(), g
}

// checkProviderAllowed enforces providerpick.Allowed for profileID on project.
// Call without e.mu.
func (e *Engine) checkProviderAllowed(profileID string, project *core.Project) string {
	policy, group := e.resolveProjectPolicy(project)
	var prof *provider.Profile
	if ps, ok := e.lookupProfiles(); ok {
		for _, p := range ps {
			if p.ID == profileID {
				cp := p
				prof = &cp
				break
			}
		}
	}
	return providerpick.DeniedReason(profileID, prof, project, group, policy)
}

// threadPickSnapshots copies the minimal thread state providerpick.Pick needs for
// loadByAccount. Call without e.mu.
func (e *Engine) threadPickSnapshots() []providerpick.Thread {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]providerpick.Thread, 0, len(e.threads))
	for _, th := range e.threads {
		prof := th.Profile
		if th.Handover != nil && th.Handover.To != "" {
			// Decision 0046 §5: credit in-flight handovers to their target
			// account so simultaneous fallbacks spread cleanly across peers.
			prof = th.Handover.To
		}
		out = append(out, providerpick.Thread{
			ID:         th.ID,
			Profile:    prof,
			Running:    th.Running,
			Starting:   th.Starting,
			Handover:   th.Handover != nil,
			RunEndedAt: th.RunEndedAt,
			ArchivedAt: th.ArchivedAt,
		})
	}
	return out
}
