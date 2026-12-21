package core

import (
	"time"
)

// watchMerge arms the watch when the PR merged and the change is not live.
// A change that already has a deploy condition was watched before.
func watchMerge(t *Thread, c *Change, p PR, now time.Time) {
	if !p.Merged() || p.MergeSHA == "" || p.Repo == "" || c.Phase != PhaseLanded || FindRule(t, deployRuleID(c.ID)) != nil || deploySeen(c) {
		return
	}
	at := now
	if p.MergedAt != nil {
		at = *p.MergedAt
	}
	if now.Sub(at) >= watchNoDeploy {
		return
	}
	ArmRule(t, Rule{ID: deployRuleID(c.ID), Purpose: PurposeDeploy, About: c.ID, When: deployWhen(c, at, false),
		Then: Then{Kind: KindRuleEnd}, After: AfterDisarm, CreatedBy: BySystem,
		Observe: &Observe{Observer: ObsDeploy, Repo: p.Repo, SHA: p.MergeSHA, Since: at}}, now)
}
