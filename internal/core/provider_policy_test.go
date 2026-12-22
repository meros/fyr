package core

import (
	"slices"
	"testing"
	"time"
)

// Decision 0046, V0.provider-policy: EffectiveProviders is the project's
// policy, and the zero policy without one.
func TestProviderPolicyEffective(t *testing.T) {
	t.Parallel()
	// Nil project resolves to empty policy.
	var nilProj *Project
	if pol := nilProj.EffectiveProviders(); len(pol.Primary) != 0 || len(pol.Fallback) != 0 || pol.Strict {
		t.Fatalf("nil project policy = %+v, want empty", pol)
	}

	one := &Project{ID: "p1", Name: "acme", Providers: &ProviderPolicy{Primary: []ProviderEntry{{Profile: "claude", Model: "opus", Effort: "high"}}}}
	pol := one.EffectiveProviders()
	want := []ProviderEntry{{Profile: "claude", Model: "opus", Effort: "high"}}
	if !slices.Equal(pol.Primary, want) || len(pol.Fallback) != 0 || pol.Strict || pol.First() != want[0] {
		t.Fatalf("EffectiveProviders = %+v, want Primary=%+v", pol, want)
	}

	// Strict with empty lists.
	strictEmpty := &Project{
		ID:        "p2",
		Name:      "acme-strict",
		Providers: &ProviderPolicy{Strict: true},
	}
	pol2 := strictEmpty.EffectiveProviders()
	if !pol2.Strict || len(pol2.Primary) != 0 || len(pol2.Fallback) != 0 {
		t.Fatalf("strict empty EffectiveProviders = %+v, want Strict=true empty lists", pol2)
	}
}

// Decision 0046, V0.provider-policy: project.update accepts providers, validates
// PickMode, QuotaFallback and duplicate (Profile, Model, Effort) tuples, and a
// client's top-level profile/model/effort edit the first Primary entry
// (V0.providers-one-form).
func TestProviderPolicyUpdateValidation(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	base := func() map[string]*Project {
		return map[string]*Project{
			"p1": {ID: "p1", Name: "acme", Color: "blue", Icon: Icon{Kind: "monogram"}, Providers: &ProviderPolicy{Primary: []ProviderEntry{{Profile: "claude", Model: "opus", Effort: "medium"}}}},
		}
	}

	// Valid Primary + Fallback + flags.
	_, after, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args: Args{
			"id": "p1",
			"providers": map[string]any{
				"primary": []map[string]any{
					{"profile": "claude-work", "model": "opus", "effort": "high"},
					{"profile": "claude-alt"},
				},
				"fallback": []map[string]any{
					{"profile": "agy", "model": "gemini-pro"},
					{"profile": "claude-work", "model": "sonnet"}, // same profile, different model: allowed
				},
				"pickMode":          "balance",
				"quotaFallback":     "auto",
				"allowPaidFallback": true,
				"strict":            true,
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("valid providers update failed: %v", err)
	}
	if after.Providers == nil || len(after.Providers.Primary) != 2 || len(after.Providers.Fallback) != 2 {
		t.Fatalf("providers not stored: %+v", after.Providers)
	}
	if after.Providers.PickMode != PickModeBalance || after.Providers.QuotaFallback != QuotaFallbackAuto || !after.Providers.AllowPaidFallback || !after.Providers.Strict {
		t.Fatalf("flags not stored: %+v", after.Providers)
	}

	// Reject duplicate (Profile, Model, Effort) within Primary.
	if _, _, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args: Args{
			"id": "p1",
			"providers": map[string]any{
				"primary": []map[string]any{
					{"profile": "claude", "model": "opus"},
					{"profile": "claude", "model": "opus"},
				},
			},
		},
	}, now); err == nil {
		t.Fatal("expected duplicate within Primary to be rejected")
	}

	// Reject duplicate (Profile, Model, Effort) across Primary and Fallback.
	if _, _, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args: Args{
			"id": "p1",
			"providers": map[string]any{
				"primary":  []map[string]any{{"profile": "claude", "model": "sonnet", "effort": "low"}},
				"fallback": []map[string]any{{"profile": "claude", "model": "sonnet", "effort": "low"}},
			},
		},
	}, now); err == nil {
		t.Fatal("expected duplicate across Primary and Fallback to be rejected")
	}

	// Reject empty profile in an entry.
	if _, _, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args: Args{
			"id": "p1",
			"providers": map[string]any{
				"primary": []map[string]any{{"profile": "  "}},
			},
		},
	}, now); err == nil {
		t.Fatal("expected empty profile entry to be rejected")
	}

	// Reject invalid PickMode.
	if _, _, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args: Args{
			"id":        "p1",
			"providers": map[string]any{"pickMode": "random"},
		},
	}, now); err == nil {
		t.Fatal("expected invalid pickMode to be rejected")
	}

	// Reject invalid QuotaFallback.
	if _, _, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args: Args{
			"id":        "p1",
			"providers": map[string]any{"quotaFallback": "always"},
		},
	}, now); err == nil {
		t.Fatal("expected invalid quotaFallback to be rejected")
	}

	// Accept explicit "order" and "off" as valid canonical defaults.
	_, afterDefault, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args: Args{
			"id": "p1",
			"providers": map[string]any{
				"primary":       []map[string]any{{"profile": "claude"}},
				"pickMode":      "order",
				"quotaFallback": "off",
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("order/off rejected: %v", err)
	}
	if afterDefault.Providers == nil || len(afterDefault.Providers.Primary) != 1 {
		t.Fatalf("afterDefault.Providers = %+v", afterDefault.Providers)
	}

	// Clearing with providers: null clears Providers.
	psWithPol := map[string]*Project{"p1": after}
	_, cleared, _, err := ReduceProject(psWithPol, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "providers": nil},
	}, now)
	if err != nil {
		t.Fatalf("providers: null failed: %v", err)
	}
	if cleared.Providers != nil {
		t.Fatalf("expected cleared policy, got %+v", cleared)
	}

	// The top-level args edit the first Primary entry.
	_, legAfter, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "profile": "agy", "model": "gemini", "effort": ""},
	}, now)
	if err != nil {
		t.Fatalf("legacy edit failed: %v", err)
	}
	if got, want := legAfter.EffectiveProviders().Primary, []ProviderEntry{{Profile: "agy", Model: "gemini"}}; !slices.Equal(got, want) {
		t.Fatalf("legacy edit = %+v, want %+v", got, want)
	}

	// Decision 0046: Providers is host-local and ignored by KindProjectShared.
	link := "l_0123456789abcdef"
	psLinked := map[string]*Project{"p1": {ID: "p1", Name: "acme", Link: link}}
	_, sharedAfter, _, err := ReduceProject(psLinked, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectShared,
		Args: Args{
			"id":        "p1",
			"link":      link,
			"at":        now.Format(time.RFC3339Nano),
			"name":      "acme-renamed",
			"providers": map[string]any{"strict": true},
		},
	}, now)
	if err != nil {
		t.Fatalf("project.shared failed: %v", err)
	}
	if sharedAfter.Providers != nil {
		t.Fatalf("providers must remain host-local, not synced via project.shared: %+v", sharedAfter.Providers)
	}
}
