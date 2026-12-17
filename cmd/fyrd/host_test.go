package main

import (
	"testing"

	"github.com/meros/fyr/internal/provider"
)

func TestProfileOrDefaultEmptyDoesNotPanic(t *testing.T) {
	t.Parallel()
	h := &host{
		profiles: func() []provider.Profile { return nil },
	}
	if got := h.profileOrDefault(""); got.ID != "" {
		t.Fatalf("empty profiles lookup = %+v, want zero Profile", got)
	}
	if got := h.profileOrDefault("claude"); got.ID != "" {
		t.Fatalf("missing profile on empty install = %+v, want zero Profile", got)
	}

	h.profiles = func() []provider.Profile {
		return []provider.Profile{{ID: "first", Name: "First"}, {ID: "second", Name: "Second"}}
	}
	if got := h.profileOrDefault("second"); got.ID != "second" {
		t.Fatalf("exact match = %+v, want second", got)
	}
	if got := h.profileOrDefault("unknown"); got.ID != "first" {
		t.Fatalf("fallback = %+v, want first", got)
	}
}
