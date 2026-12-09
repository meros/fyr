package core

import (
	"slices"
	"testing"
	"time"
)

// Decision 0046, V0.provider-policy: ProviderPolicy on Project, backward-compatible
// EffectiveProviders resolution, validation, and host-local storage.
func TestProviderPolicyEffectiveAndBackwardCompat(t *testing.T) {
	t.Parallel()
	// Nil project resolves to empty policy.
	var nilProj *Project
	if pol := nilProj.EffectiveProviders(); len(pol.Primary) != 0 || len(pol.Fallback) != 0 || pol.Strict {
		t.Fatalf("nil project policy = %+v, want empty", pol)
	}

	// Legacy single-provider project (Providers == nil, Profile != "") resolves as one Primary entry.
	legacy := &Project{ID: "p1", Name: "acme", Profile: "claude", Model: "opus", Effort: "high"}
	pol := legacy.EffectiveProviders()
	want := []ProviderEntry{{Profile: "claude", Model: "opus", Effort: "high"}}
	if !slices.Equal(pol.Primary, want) || len(pol.Fallback) != 0 || pol.Strict {
		t.Fatalf("legacy EffectiveProviders = %+v, want Primary=%+v", pol, want)
	}

	// Explicit Providers overrides legacy fields even when empty (e.g. Strict with empty lists).
	strictEmpty := &Project{
		ID:        "p2",
		Name:      "acme-strict",
		Profile:   "claude",
		Providers: &ProviderPolicy{Strict: true},
	}
	pol2 := strictEmpty.EffectiveProviders()
	if !pol2.Strict || len(pol2.Primary) != 0 || len(pol2.Fallback) != 0 {
		t.Fatalf("strict empty EffectiveProviders = %+v, want Strict=true empty lists", pol2)
	}
}

// Decision 0046, V0.provider-policy: project.update accepts providers, validates
// PickMode, QuotaFallback and duplicate (Profile, Model, Effort) tuples, and keeps
// legacy profile/model/effort edits working cleanly.
func TestProviderPolicyUpdateValidation(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	base := func() map[string]*Project {
		return map[string]*Project{
			"p1": {ID: "p1", Name: "acme", Color: "blue", Icon: Icon{Kind: "monogram"}, Profile: "claude", Model: "opus", Effort: "medium"},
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
	// Legacy fields sync to Primary[0] for backward compatibility.
	if after.Profile != "claude-work" || after.Model != "opus" || after.Effort != "high" {
		t.Fatalf("legacy sync = (%q, %q, %q), want (claude-work, opus, high)", after.Profile, after.Model, after.Effort)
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

	// Clearing with providers: null clears Providers and legacy defaults.
	psWithPol := map[string]*Project{"p1": after}
	_, cleared, _, err := ReduceProject(psWithPol, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "providers": nil},
	}, now)
	if err != nil {
		t.Fatalf("providers: null failed: %v", err)
	}
	if cleared.Providers != nil || cleared.Profile != "" || cleared.Model != "" || cleared.Effort != "" {
		t.Fatalf("expected cleared policy and legacy fields, got %+v", cleared)
	}

	// Legacy single-entry edit still works when Providers == nil.
	_, legAfter, _, err := ReduceProject(base(), nil, Input{
		Source: FromOwner,
		Kind:   KindProjectUpdate,
		Args:   Args{"id": "p1", "profile": "agy", "model": "gemini", "effort": ""},
	}, now)
	if err != nil {
		t.Fatalf("legacy edit failed: %v", err)
	}
	if legAfter.Profile != "agy" || legAfter.Model != "gemini" || legAfter.Providers != nil {
		t.Fatalf("legacy edit unexpected: %+v", legAfter)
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
