package engine

import (
	"errors"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/providerpick"
	"github.com/meros/fyr/internal/quota"
)

// providerPicker chooses the provider of a thread that names none, by its
// project's policy.
type providerPicker struct{ *Engine }

// forChild runs host providerpick.Pick for project (decision 0046 §3, §4.3;
// decision 0047 group policy resolution) when starting an agent child thread.
// Call without e.mu.
func (e providerPicker) forChild(project *core.Project, reqModel string) (profileID, model, effort string, err error) {
	return e.pick(project, reqModel, providerpick.ChildPolicy)
}

// forOwner is the provider, model and effort of a thread the owner starts
// in project without choosing one (quick entry, V0.native-quick-entry), as the
// New thread form fills them in: the pick of the project's policy; its first
// entry when none can run now, and the thread then waits as any on an account
// that is out; all "" for a project with no provider of its own.
func (e providerPicker) forOwner(project *core.Project) (profileID, model, effort string) {
	policy, _ := e.resolveProjectPolicy(project)
	if len(policy.Primary)+len(policy.Fallback) == 0 {
		return "", "", ""
	}
	whole := func(p core.ProviderPolicy, _ []provider.Profile) core.ProviderPolicy { return p }
	if profileID, model, effort, err := e.pick(project, "", whole); err == nil {
		return profileID, model, effort
	}
	first := policy.First()
	return first.Profile, first.Model, first.Effort
}

// pick runs providerpick.Pick for project on the part of its policy narrow
// keeps.
func (e providerPicker) pick(project *core.Project, reqModel string, narrow func(core.ProviderPolicy, []provider.Profile) core.ProviderPolicy) (profileID, model, effort string, err error) {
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
