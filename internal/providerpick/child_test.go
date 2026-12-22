package providerpick

import (
	"slices"
	"testing"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// Decision 0046 §4.3: a child thread picks instead of inheriting when it goes
// to another project with a policy, when the parent's provider is denied or
// out there, or when the target balances; else it keeps the parent's.
func TestChildPicks(t *testing.T) {
	t.Parallel()
	pol := core.ProviderPolicy{Primary: []core.ProviderEntry{{Profile: "claude"}}}
	for _, c := range []struct {
		name string
		in   ChildCase
		want bool
	}{
		{"same project inherits", ChildCase{TargetProject: "p", ParentProject: "p", Policy: pol}, false},
		{"another project without a policy inherits", ChildCase{TargetProject: "p", ParentProject: "q"}, false},
		{"another project with a policy picks", ChildCase{TargetProject: "p", ParentProject: "q", Policy: pol}, true},
		{"strict alone is a policy", ChildCase{TargetProject: "p", Policy: core.ProviderPolicy{Strict: true}}, true},
		{"denied parent picks", ChildCase{TargetProject: "p", ParentProject: "p", ParentDenied: true}, true},
		{"out parent picks", ChildCase{ParentOut: true}, true},
		{"balance picks", ChildCase{TargetProject: "p", ParentProject: "p", Policy: core.ProviderPolicy{PickMode: core.PickModeBalance}}, true},
	} {
		if got := ChildPicks(c.in); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestChildPolicyModelAndNone(t *testing.T) {
	t.Parallel()
	ps := []provider.Profile{{ID: "claude", Models: []string{"opus", "sonnet"}}, {ID: "codex"}}
	if got := ChildPolicy(core.ProviderPolicy{}, ps).Primary; !slices.Equal(got, []core.ProviderEntry{{Profile: "claude"}, {Profile: "codex"}}) {
		t.Errorf("an empty policy runs on every profile: %+v", got)
	}
	if got := ChildPolicy(core.ProviderPolicy{Strict: true}, ps); len(got.Primary) != 0 {
		t.Errorf("strict stays empty: %+v", got)
	}
	if got := ChildModel(ps[0], "sonnet", "opus"); got != "sonnet" {
		t.Errorf("the asked model the provider has: %q", got)
	}
	if got := ChildModel(ps[0], "o3", "opus"); got != "opus" {
		t.Errorf("an asked model the provider lacks: %q", got)
	}
	if got := ChildModel(ps[1], "o3", ""); got != "o3" {
		t.Errorf("a provider without a model list takes the asked one: %q", got)
	}
	for _, c := range []struct {
		pr     *core.Project
		reason string
		want   string
	}{
		{&core.Project{Name: "Acme"}, "out until 14:00", "no allowed ready provider for Acme on this host (out until 14:00)"},
		{&core.Project{Name: "Acme"}, "", "no allowed ready provider for Acme on this host"},
		{nil, "out", "no allowed ready provider on this host (out)"},
		{nil, "", "no allowed ready provider on this host"},
	} {
		if got := NoneError(c.pr, c.reason).Error(); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}
