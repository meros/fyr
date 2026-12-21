package core

// The forge's part of done (decision 0053): a stacked PR merged into a
// branch that is not the default one is done once its merge commit reaches
// the default branch.

import (
	"slices"
	"strings"
)

// stackedWaits reports a PR merged into a branch that is not the default
// one, whose merge commit is not in the default branch yet. When the poller
// could not tell, the change of its base branch decides.
func stackedWaits(t *Thread, c *Change) bool {
	p := c.PR
	if !p.Merged() || !p.Stacked {
		return false
	}
	if p.InDefault != nil {
		return !*p.InDefault
	}
	return !slices.ContainsFunc(t.Changes, func(x Change) bool {
		return x.ID != c.ID && x.Branch == p.Base && x.IsDone() && sameRepo(x.Targets, repoTargets(prTargetRepo(p.Repo)))
	})
}

// stackedOpen reports a merged stacked PR that is not done: the poller keeps
// reading it until its merge commit is in the default branch.
func stackedOpen(c *Change) bool {
	return !c.IsDone() && c.Phase == PhaseLanded && c.PR.Merged() && c.PR.Stacked
}

// prTargetRepo is a PR's owner/name in the git observer's form.
func prTargetRepo(repo string) string {
	if repo != "" && strings.Count(repo, "/") == 1 {
		return "github.com/" + repo
	}
	return repo
}

// forgeStripRead drops when the forge was last read from a copy of a
// change, which moved does not count.
func forgeStripRead(x *Change) {
	if x.PR != nil {
		p := *x.PR
		p.CheckedAt = nil
		x.PR = &p
	}
}
