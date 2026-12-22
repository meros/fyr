package providerpick

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
)

type pickFixtureFile struct {
	Now   time.Time         `json:"now"`
	Cases []pickFixtureCase `json:"cases"`
}

type pickFixtureThread struct {
	ID         string     `json:"id"`
	Profile    string     `json:"profile"`
	Running    bool       `json:"running"`
	Starting   *time.Time `json:"starting"`
	Handover   bool       `json:"handover"`
	RunEndedAt *time.Time `json:"runEndedAt"`
	ArchivedAt *time.Time `json:"archivedAt"`
}

type pickFixtureWant struct {
	Found         bool               `json:"found"`
	Entry         core.ProviderEntry `json:"entry"`
	ResolvedModel string             `json:"resolvedModel"`
	Reason        string             `json:"reason"`
}

type pickFixtureCase struct {
	Name     string              `json:"name"`
	Project  *core.Project       `json:"project"`
	Policy   core.ProviderPolicy `json:"policy"`
	Profiles []provider.Profile  `json:"profiles"`
	Quotas   []quota.Status      `json:"quotas"`
	Threads  []pickFixtureThread `json:"threads"`
	Want     pickFixtureWant     `json:"want"`
}

// Decision 0046, V0.provider-pick: Go/TypeScript parity fixture for PickProvider.
func TestPickProviderParityFixture(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "test", "fixtures", "provider-pick-cases.json"))
	if err != nil {
		t.Fatalf("read parity fixture: %v", err)
	}
	var doc pickFixtureFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse parity fixture: %v", err)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("parity fixture has no cases")
	}
	utcClock := func(at, now time.Time) string {
		a, n := at.UTC(), now.UTC()
		if a.Year() == n.Year() && a.YearDay() == n.YearDay() {
			return a.Format("15:04")
		}
		return a.Format("2 Jan 15:04")
	}
	for _, tc := range doc.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			threads := make([]Thread, 0, len(tc.Threads))
			for _, th := range tc.Threads {
				threads = append(threads, Thread{
					ID:         th.ID,
					Profile:    th.Profile,
					Running:    th.Running,
					Starting:   th.Starting,
					Handover:   th.Handover,
					RunEndedAt: th.RunEndedAt,
					ArchivedAt: th.ArchivedAt,
				})
			}
			got := Pick(Input{
				Policy:      tc.Policy,
				Project:     tc.Project,
				Profiles:    tc.Profiles,
				Quotas:      tc.Quotas,
				Threads:     threads,
				Now:         doc.Now,
				FormatClock: utcClock,
			})
			if got.Found != tc.Want.Found {
				t.Fatalf("Found = %v, want %v (got=%+v)", got.Found, tc.Want.Found, got)
			}
			if got.Entry != tc.Want.Entry {
				t.Fatalf("Entry = %+v, want %+v", got.Entry, tc.Want.Entry)
			}
			if got.ResolvedModel != tc.Want.ResolvedModel {
				t.Fatalf("ResolvedModel = %q, want %q", got.ResolvedModel, tc.Want.ResolvedModel)
			}
			if got.Reason != tc.Want.Reason {
				t.Fatalf("Reason = %q, want %q", got.Reason, tc.Want.Reason)
			}
		})
	}
}

// Decision 0046, V0.provider-policy: Allowed enforces both provider-side
// Projects limits and policy-side fail-closed Strict isolation.
func TestAllowedProvider(t *testing.T) {
	t.Parallel()
	workProj := &core.Project{ID: "p_work", Name: "acme-work"}
	otherProj := &core.Project{ID: "p_other", Name: "acme-other"}

	unlimited := provider.Profile{ID: "claude"}
	workOnly := provider.Profile{ID: "work-claude", Projects: []string{"p_work"}}

	// Unlimited provider on non-strict project or scratch thread is allowed.
	if !Allowed(unlimited, workProj, core.ProviderPolicy{}) {
		t.Fatal("unlimited provider should be allowed on non-strict project")
	}
	if !Allowed(unlimited, nil, core.ProviderPolicy{}) {
		t.Fatal("unlimited provider should be allowed on scratch thread")
	}

	// Project-restricted provider is allowed only on its projects, never scratch.
	if !Allowed(workOnly, workProj, core.ProviderPolicy{}) {
		t.Fatal("workOnly should be allowed on p_work")
	}
	if Allowed(workOnly, otherProj, core.ProviderPolicy{}) {
		t.Fatal("workOnly must be denied on p_other")
	}
	if Allowed(workOnly, nil, core.ProviderPolicy{}) {
		t.Fatal("workOnly must be denied on scratch thread")
	}

	// Strict policy with empty lists allows ZERO providers (fail-closed).
	strictEmpty := core.ProviderPolicy{Strict: true}
	if Allowed(unlimited, workProj, strictEmpty) {
		t.Fatal("strict empty policy must deny unlimited provider")
	}
	if Allowed(workOnly, workProj, strictEmpty) {
		t.Fatal("strict empty policy must deny even a project-scoped provider not listed")
	}

	// Strict policy allows only profiles in Primary or Fallback (and still respects p.Projects).
	strictListed := core.ProviderPolicy{
		Primary:  []core.ProviderEntry{{Profile: "work-claude"}},
		Fallback: []core.ProviderEntry{{Profile: "claude"}},
		Strict:   true,
	}
	if !Allowed(workOnly, workProj, strictListed) {
		t.Fatal("listed Primary provider should be allowed")
	}
	if !Allowed(unlimited, workProj, strictListed) {
		t.Fatal("listed Fallback provider should be allowed")
	}
	if Allowed(provider.Profile{ID: "personal"}, workProj, strictListed) {
		t.Fatal("unlisted provider must be denied under strict policy")
	}
	// Provider-side Projects restriction still wins even if listed in another project's policy.
	if Allowed(workOnly, otherProj, strictListed) {
		t.Fatal("provider-side Projects limit must still deny p_other even if listed in policy")
	}
}

// Decision 0047, V0.project-groups: Allowed checks Provider.Groups
// alongside Provider.Projects, and cross-host StrictProviders fails closed
// even when host-local group_providers is absent.
func TestAllowedProviderGroupsAndStrictFailClosed(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	acmeGroup := &core.ProjectGroup{
		ID:              "g_acme",
		Name:            "Acme",
		StrictProviders: true,
		UpdatedAt:       now,
	}
	personalGroup := &core.ProjectGroup{
		ID:        "g_personal",
		Name:      "Personal",
		UpdatedAt: now,
	}
	acmeProj := &core.Project{ID: "p_acme", Name: "Acme API", GroupID: "g_acme"}
	otherProj := &core.Project{ID: "p_other", Name: "Personal App", GroupID: "g_personal"}

	acmeOnly := provider.Profile{ID: "claude-acme", Name: "Claude Acme", Groups: []string{"g_acme"}}
	unlimited := provider.Profile{ID: "claude-personal", Name: "Claude Personal"}

	// Group-scoped provider matches grouped project, rejects other project and scratch threads.
	if !Allowed(acmeOnly, acmeProj, core.ProviderPolicy{}) {
		t.Fatal("group-scoped provider should be allowed on member project")
	}
	if Allowed(acmeOnly, otherProj, core.ProviderPolicy{}) {
		t.Fatal("group-scoped provider should be denied on non-member project")
	}
	if Allowed(acmeOnly, nil, core.ProviderPolicy{}) {
		t.Fatal("group-scoped provider should be denied on scratch threads")
	}

	// Cross-host StrictProviders fails closed even when host-local gp is nil.
	if allowedForGroup(acmeOnly, acmeProj, acmeGroup, nil) {
		t.Fatal("strict group with nil host-local policy must fail closed for all providers")
	}
	if allowedForGroup(unlimited, acmeProj, acmeGroup, nil) {
		t.Fatal("strict group with nil host-local policy must deny unlimited personal provider")
	}

	// Once host-local group_providers lists claude-acme, only claude-acme is allowed.
	gp := &core.ProviderPolicy{Primary: []core.ProviderEntry{{Profile: "claude-acme"}}}
	if !allowedForGroup(acmeOnly, acmeProj, acmeGroup, gp) {
		t.Fatal("listed group provider should be allowed")
	}
	if allowedForGroup(unlimited, acmeProj, acmeGroup, gp) {
		t.Fatal("unlisted provider should be denied under strict group")
	}

	// Non-strict group allows unlimited providers when gp is nil.
	if !allowedForGroup(unlimited, otherProj, personalGroup, nil) {
		t.Fatal("non-strict group should allow unlimited provider")
	}
}

// allowedForGroup resolves project's effective provider policy through
// core.ResolveProject (incorporating cross-host group.StrictProviders even when
// gp == nil) and checks Allowed (decision 0047).
func allowedForGroup(p provider.Profile, project *core.Project, group *core.ProjectGroup, gp *core.ProviderPolicy) bool {
	return Allowed(p, project, core.ResolveProject(project, group, gp).EffectiveProviderPolicy())
}
