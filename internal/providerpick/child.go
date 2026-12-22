package providerpick

import (
	"errors"
	"fmt"
	"slices"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// ChildCase is what decides whether an agent's child thread runs Pick or
// keeps its parent's provider (decision 0046 §4.3).
type ChildCase struct {
	// TargetProject and ParentProject are the project ids, "" for none.
	TargetProject, ParentProject string
	// Policy is the target project's resolved provider policy.
	Policy core.ProviderPolicy
	// ParentDenied: the parent's provider may not run for the target.
	ParentDenied bool
	// ParentOut: the parent's account is out of quota.
	ParentOut bool
}

// ChildPicks reports whether the child runs Pick instead of inheriting: when
// it goes to another project that has a policy, when the parent's provider is
// not allowed there or out of quota, or when the target balances.
func ChildPicks(c ChildCase) bool {
	hasPolicy := len(c.Policy.Primary) > 0 || len(c.Policy.Fallback) > 0 || c.Policy.Strict
	return (c.TargetProject != c.ParentProject && hasPolicy) || c.ParentDenied || c.ParentOut || c.Policy.PickMode == core.PickModeBalance
}

// ChildPolicy is the policy a child's Pick runs on: policy itself, or every
// profile in order when policy names none and is not strict.
func ChildPolicy(policy core.ProviderPolicy, profiles []provider.Profile) core.ProviderPolicy {
	if policy.Strict || len(policy.Primary) > 0 || len(policy.Fallback) > 0 || len(profiles) == 0 {
		return policy
	}
	prim := make([]core.ProviderEntry, 0, len(profiles))
	for _, p := range profiles {
		prim = append(prim, core.ProviderEntry{Profile: p.ID})
	}
	policy.Primary = prim
	return policy
}

// ChildModel is the model a child starts on: the one the agent asked for when
// the provider offers it, else the picked entry's.
func ChildModel(p provider.Profile, requested, entryModel string) string {
	if requested != "" && (len(p.Models) == 0 || slices.Contains(p.Models, requested)) {
		return requested
	}
	return entryModel
}

// NoneError is the refusal when Pick finds no provider for project.
func NoneError(project *core.Project, reason string) error {
	where := "on this host"
	if project != nil && project.Name != "" {
		where = "for " + project.Name + " on this host"
	}
	if reason != "" {
		return fmt.Errorf("no allowed ready provider %s (%s)", where, reason)
	}
	return errors.New("no allowed ready provider " + where)
}
