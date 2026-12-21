package core

import (
	"testing"
)

// V0.115 (2): a job's choice is its override, else the default, field by field.
func TestSystemAgentsFor(t *testing.T) {
	t.Parallel()
	var s SystemAgents
	if c := s.For(JobTitle); c != (SystemAgentChoice{}) {
		t.Fatalf("empty setting: %+v", c)
	}
	s.Default = SystemAgentChoice{Profile: "claude", Model: "claude-haiku-5-5"}
	s.Jobs = map[string]SystemAgentChoice{JobSetup: {Model: "claude-sonnet-5-5"}}
	if c := s.For(JobTitle); c != s.Default {
		t.Fatalf("title: %+v", c)
	}
	if c := s.For(JobSetup); c.Profile != "claude" || c.Model != "claude-sonnet-5-5" {
		t.Fatalf("setup: %+v", c)
	}
	// An override that names a provider takes its own model, or that provider's Haiku: the default's model may not
	// be on it.
	s.Jobs[JobTitle] = SystemAgentChoice{Profile: "zai"}
	if c := s.For(JobTitle); c.Profile != "zai" || c.Model != "" {
		t.Fatalf("title on zai: %+v", c)
	}
	if len(SystemJobs) < 2 || SystemJobs[0].ID != JobTitle || SystemJobs[1].ID != JobSetup {
		t.Fatalf("jobs %+v", SystemJobs)
	}
}
