package core

import (
	"testing"
	"time"
)

func TestProjectToolApproval(t *testing.T) {
	t.Parallel()
	var nilProj *Project
	if nilProj.AutoJudgesApprovals() {
		t.Fatal("nil project should not auto-judge")
	}
	p := &Project{ID: "p_1", Name: "acme", Folder: "/src/acme"}
	if p.AutoJudgesApprovals() {
		t.Fatal("default project should ask")
	}
	after, _, err := reduceP(t, p, FromOwner, KindProjectUpdate, Args{"toolApproval": "auto"})
	if err != nil || !after.AutoJudgesApprovals() || after.ToolApproval != ToolApprovalAuto {
		t.Fatalf("auto: %v %+v", err, after)
	}
	ask, _, err := reduceP(t, after, FromOwner, KindProjectUpdate, Args{"toolApproval": "ask"})
	if err != nil || ask.AutoJudgesApprovals() || ask.ToolApproval != "" {
		t.Fatalf("ask: %v %+v", err, ask)
	}
	cleared, _, err := reduceP(t, after, FromOwner, KindProjectUpdate, Args{"toolApproval": nil})
	if err != nil || cleared.AutoJudgesApprovals() || cleared.ToolApproval != "" {
		t.Fatalf("nil clear: %v %+v", err, cleared)
	}
	if _, _, err := reduceP(t, p, FromOwner, KindProjectUpdate, Args{"toolApproval": "allow-all"}); err == nil {
		t.Fatal("invalid toolApproval should be rejected")
	}

	// Linked project shared sync carries toolApproval.
	t0 := time.Unix(100, 0).UTC()
	const link = "l_0123456789abcdef"
	ps := map[string]*Project{"p1": {ID: "p1", Name: "acme", Link: link, SharedAt: t0}}
	_, synced, _, err := ReduceProject(ps, nil, Input{
		Source: FromOwner,
		Kind:   KindProjectShared,
		Args:   Args{"id": "p1", "link": link, "at": t0.Add(time.Second).Format(time.RFC3339Nano), "toolApproval": "auto"},
	}, t0)
	if err != nil || !synced.AutoJudgesApprovals() {
		t.Fatalf("shared sync: %v %+v", err, synced)
	}
}

func TestSystemAgentsApprovalJob(t *testing.T) {
	t.Parallel()
	if !IsSystemJob(JobApproval) || !JobUsesThread(JobApproval) {
		t.Fatal("approval should be a thread-defaulting system job")
	}
	if JobUsesThread(JobTitle) {
		t.Fatal("title should not default to thread provider")
	}
	s := SystemAgents{Default: SystemAgentChoice{Profile: "claude", Model: "claude-haiku-5-5"}}
	if !s.UsesThread(JobApproval) {
		t.Fatal("unset approval job should use thread provider")
	}
	// Overriding to $default follows SystemAgents.Default.
	s.Jobs = map[string]SystemAgentChoice{JobApproval: {Profile: ProfileSystemDefault}}
	if s.UsesThread(JobApproval) {
		t.Fatal("$default override should not use thread provider")
	}
	if got := s.For(JobApproval); got != s.Default {
		t.Fatalf("$default resolved to %+v want %+v", got, s.Default)
	}
	// Explicit provider/model override.
	s.Jobs[JobApproval] = SystemAgentChoice{Profile: "agy", Model: "gemini-4-hydrogen"}
	if got := s.For(JobApproval); got.Profile != "agy" || got.Model != "gemini-4-hydrogen" {
		t.Fatalf("explicit override: %+v", got)
	}
}
