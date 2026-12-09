package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/provider"
)

// AllowedProvider reports whether profile p may run for project under policy
// (decision 0046, V0.provider-policy; decision 0047, V0.project-groups):
//   - Provider-side: (len(p.Projects) == 0 && len(p.Groups) == 0), or
//     project != nil and (p.Projects contains project.ID || (project.GroupID != ""
//     && p.Groups contains project.GroupID)). Scratch threads (project == nil)
//     allow only unlimited providers.
//   - Policy-side (fail-closed): when policy.Strict is true, p.ID must appear
//     in policy.Primary or policy.Fallback. When policy.Strict is true and both
//     lists are empty, zero providers are allowed.
func AllowedProvider(p provider.Profile, project *core.Project, policy core.ProviderPolicy) bool {
	if len(p.Projects) > 0 || len(p.Groups) > 0 {
		if project == nil {
			return false
		}
		inProject := slices.Contains(p.Projects, project.ID)
		inGroup := project.GroupID != "" && slices.Contains(p.Groups, project.GroupID)
		if !inProject && !inGroup {
			return false
		}
	}
	if policy.Strict && !policy.ContainsProfile(p.ID) {
		return false
	}
	return true
}

// AllowedProviderForGroup resolves project's effective provider policy through
// core.ResolveProject (incorporating cross-host group.StrictProviders even when
// gp == nil) and checks AllowedProvider (decision 0047).
func AllowedProviderForGroup(p provider.Profile, project *core.Project, group *core.ProjectGroup, gp *core.ProviderPolicy) bool {
	return AllowedProvider(p, project, core.ResolveProject(project, group, gp).EffectiveProviderPolicy())
}

// providerDeniedReason returns "" if profileID (with optional resolved prof) is
// allowed for project under policy, or a clear error message explaining why not.
func providerDeniedReason(profileID string, prof *provider.Profile, project *core.Project, group *core.ProjectGroup, policy core.ProviderPolicy) string {
	provName := profileID
	if prof != nil && prof.Name != "" {
		provName = prof.Name
	}
	projName := "this project"
	if project != nil && project.Name != "" {
		projName = project.Name
	}
	strictName := projName
	if project != nil && !project.OwnProviders && group != nil && group.ID == project.GroupID && group.DeletedAt == nil && group.Name != "" {
		strictName = group.Name
	}
	if policy.Strict {
		if len(policy.Primary) == 0 && len(policy.Fallback) == 0 {
			return fmt.Sprintf("No providers configured for %s on this host", strictName)
		}
		if !policy.ContainsProfile(profileID) {
			return fmt.Sprintf("provider %s is not allowed for %s", provName, projName)
		}
	}
	if prof != nil && (len(prof.Projects) > 0 || len(prof.Groups) > 0) {
		if project == nil {
			return fmt.Sprintf("provider %s is limited to specific projects and cannot run without a project", provName)
		}
		inProject := slices.Contains(prof.Projects, project.ID)
		inGroup := project.GroupID != "" && slices.Contains(prof.Groups, project.GroupID)
		if !inProject && !inGroup {
			return fmt.Sprintf("provider %s is not allowed for %s", provName, projName)
		}
	}
	return ""
}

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

// checkProviderAllowed enforces AllowedProvider for profileID on project.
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
	return providerDeniedReason(profileID, prof, project, group, policy)
}

// pickFallbackForChild selects the first allowed ready provider in project's
// Primary -> Fallback tiers (or first allowed ready host provider when non-strict
// and no policy entries are configured). Call without e.mu.
func (e *Engine) pickFallbackForChild(project *core.Project, reqModel string) (profileID, model, effort string, err error) {
	policy, group := e.resolveProjectPolicy(project)
	if policy.Strict && len(policy.Primary) == 0 && len(policy.Fallback) == 0 {
		return "", "", "", errors.New(providerDeniedReason("", nil, project, group, policy))
	}
	ps, hasProfiles := e.lookupProfiles()
	byID := map[string]provider.Profile{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	readyAllowed := func(id string) (provider.Profile, bool) {
		if hasProfiles {
			p, ok := byID[id]
			if !ok || p.Unavailable != "" {
				return provider.Profile{}, false
			}
			if !AllowedProvider(p, project, policy) {
				return provider.Profile{}, false
			}
			return p, true
		}
		if e.ProfileExists != nil && !e.ProfileExists(id) {
			return provider.Profile{}, false
		}
		p := provider.Profile{ID: id}
		if !AllowedProvider(p, project, policy) {
			return provider.Profile{}, false
		}
		return p, true
	}
	pickModel := func(p provider.Profile, entryModel string) string {
		if reqModel != "" && (len(p.Models) == 0 || slices.Contains(p.Models, reqModel)) {
			return reqModel
		}
		return entryModel
	}
	for _, list := range [][]core.ProviderEntry{policy.Primary, policy.Fallback} {
		for _, entry := range list {
			if p, ok := readyAllowed(entry.Profile); ok {
				return entry.Profile, pickModel(p, entry.Model), entry.Effort, nil
			}
		}
	}
	if !policy.Strict && len(policy.Primary) == 0 && len(policy.Fallback) == 0 && hasProfiles {
		for _, p := range ps {
			if p.Unavailable == "" && AllowedProvider(p, project, policy) {
				return p.ID, pickModel(p, ""), "", nil
			}
		}
	}
	if project != nil && project.Name != "" {
		return "", "", "", fmt.Errorf("no allowed ready provider for %s on this host", project.Name)
	}
	return "", "", "", errors.New("no allowed ready provider on this host")
}
