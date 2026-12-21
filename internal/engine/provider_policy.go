package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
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

// threadPickSnapshots copies the minimal thread state PickProvider needs for
// loadByAccount. Call without e.mu.
func (e *Engine) threadPickSnapshots() []PickThread {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]PickThread, 0, len(e.threads))
	for _, th := range e.threads {
		prof := th.Profile
		if th.Handover != nil && th.Handover.To != "" {
			// Decision 0046 §5: credit in-flight handovers to their target
			// account so simultaneous fallbacks spread cleanly across peers.
			prof = th.Handover.To
		}
		out = append(out, PickThread{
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

// pickForChild runs host PickProvider for project (decision 0046 §3, §4.3;
// decision 0047 group policy resolution) when starting an agent child thread.
// Call without e.mu.
func (e *Engine) pickForChild(project *core.Project, reqModel string) (profileID, model, effort string, err error) {
	policy, group := e.resolveProjectPolicy(project)
	if policy.Strict && len(policy.Primary) == 0 && len(policy.Fallback) == 0 {
		return "", "", "", errors.New(providerDeniedReason("", nil, project, group, policy))
	}
	now := e.Now()
	ps, hasProfiles := e.lookupProfiles()
	if !hasProfiles {
		seen := map[string]bool{}
		for _, list := range [][]core.ProviderEntry{policy.Primary, policy.Fallback} {
			for _, entry := range list {
				if entry.Profile == "" || seen[entry.Profile] {
					continue
				}
				seen[entry.Profile] = true
				if e.ProfileExists != nil && !e.ProfileExists(entry.Profile) {
					continue
				}
				ps = append(ps, provider.Profile{ID: entry.Profile})
			}
		}
	}
	byID := make(map[string]provider.Profile, len(ps))
	for _, p := range ps {
		byID[p.ID] = p
	}
	var snap []quota.Status
	if e.QuotaSnapshot != nil {
		snap = e.QuotaSnapshot()
	}
	quotas := e.EnrichQuota(snap)
	inQuotas := make(map[string]bool, len(quotas))
	for _, q := range quotas {
		inQuotas[q.Profile] = true
	}
	for _, p := range ps {
		if inQuotas[p.ID] {
			continue
		}
		if out := e.knownOut(p.ID, now); out != nil {
			u := out.Until.UTC()
			quotas = append(quotas, quota.Status{
				Profile:  p.ID,
				Account:  e.accountOf(p.ID),
				OutUntil: &u,
			})
		}
	}
	threads := e.threadPickSnapshots()
	accounts := make(map[string]string, len(ps)+len(threads))
	for _, p := range ps {
		accounts[p.ID] = e.accountOf(p.ID)
	}
	for _, th := range threads {
		if th.Profile != "" {
			if _, ok := accounts[th.Profile]; !ok {
				accounts[th.Profile] = e.accountOf(th.Profile)
			}
		}
	}
	effPolicy := policy
	if !policy.Strict && len(policy.Primary) == 0 && len(policy.Fallback) == 0 && len(ps) > 0 {
		prim := make([]core.ProviderEntry, 0, len(ps))
		for _, p := range ps {
			prim = append(prim, core.ProviderEntry{Profile: p.ID})
		}
		effPolicy.Primary = prim
	}
	res := PickProvider(PickInput{
		Policy:   effPolicy,
		Project:  project,
		Profiles: ps,
		Quotas:   quotas,
		Threads:  threads,
		Now:      now,
		Accounts: accounts,
	})
	pickModel := func(p provider.Profile, entryModel string) string {
		if reqModel != "" && (len(p.Models) == 0 || slices.Contains(p.Models, reqModel)) {
			return reqModel
		}
		return entryModel
	}
	if res.Found {
		p := byID[res.Entry.Profile]
		return res.Entry.Profile, pickModel(p, res.Entry.Model), res.Entry.Effort, nil
	}
	if project != nil && project.Name != "" {
		if res.Reason != "" {
			return "", "", "", fmt.Errorf("no allowed ready provider for %s on this host (%s)", project.Name, res.Reason)
		}
		return "", "", "", fmt.Errorf("no allowed ready provider for %s on this host", project.Name)
	}
	if res.Reason != "" {
		return "", "", "", fmt.Errorf("no allowed ready provider on this host (%s)", res.Reason)
	}
	return "", "", "", errors.New("no allowed ready provider on this host")
}
