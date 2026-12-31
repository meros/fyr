package engine

import (
	"errors"
	"slices"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/providerpick"
	"github.com/meros/fyr/internal/quota"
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

// pickForChild runs host providerpick.Pick for project (decision 0046 §3, §4.3;
// decision 0047 group policy resolution) when starting an agent child thread.
// Call without e.mu.
func (e *Engine) pickForChild(project *core.Project, reqModel string) (profileID, model, effort string, err error) {
	return e.pickIn(project, reqModel, providerpick.ChildPolicy)
}

// pickForOwner is the provider, model and effort of a thread the owner starts
// in project without choosing one (quick entry, V0.native-quick-entry), as the
// New thread form fills them in: the pick of the project's policy; its first
// entry when none can run now, and the thread then waits as any on an account
// that is out; all "" for a project with no provider of its own.
func (e *Engine) pickForOwner(project *core.Project) (profileID, model, effort string) {
	policy, _ := e.resolveProjectPolicy(project)
	if len(policy.Primary)+len(policy.Fallback) == 0 {
		return "", "", ""
	}
	whole := func(p core.ProviderPolicy, _ []provider.Profile) core.ProviderPolicy { return p }
	if profileID, model, effort, err := e.pickIn(project, "", whole); err == nil {
		return profileID, model, effort
	}
	first := policy.First()
	return first.Profile, first.Model, first.Effort
}

// pickIn runs providerpick.Pick for project on the part of its policy narrow
// keeps.
func (e *Engine) pickIn(project *core.Project, reqModel string, narrow func(core.ProviderPolicy, []provider.Profile) core.ProviderPolicy) (profileID, model, effort string, err error) {
	policy, group := e.resolveProjectPolicy(project)
	if policy.Strict && len(policy.Primary) == 0 && len(policy.Fallback) == 0 {
		return "", "", "", errors.New(providerpick.DeniedReason("", nil, project, group, policy))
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
	res := providerpick.Pick(providerpick.Input{
		Policy:   narrow(policy, ps),
		Project:  project,
		Profiles: ps,
		Quotas:   quotas,
		Threads:  threads,
		Now:      now,
		Accounts: accounts,
	})
	if !res.Found {
		return "", "", "", providerpick.NoneError(project, res.Reason)
	}
	return res.Entry.Profile, providerpick.ChildModel(byID[res.Entry.Profile], reqModel, res.Entry.Model), res.Entry.Effort, nil
}
