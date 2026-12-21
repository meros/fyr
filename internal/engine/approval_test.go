package engine

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

func TestEngineApprovalContext(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	p := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme"})
	if !p.OK {
		t.Fatalf("project.create: %+v", p)
	}
	pid := p.Result.(map[string]any)["id"].(string)

	// Create a thread in the project; default toolApproval is ask (AutoJudge=false).
	tr := h.cmd("thread.create", "", core.Args{"text": "Run tests", "projectId": pid})
	if !tr.OK {
		t.Fatalf("thread.create: %+v", tr)
	}
	tid := tr.ThreadID
	if ac := h.e.ApprovalContext(tid); ac.AutoJudge || len(ac.Messages) != 0 {
		t.Fatalf("expected ask by default: %+v", ac)
	}
	// thread.create's send is an async effect that writes the owner message to
	// the log itself, with an id. readTurns places a message with an id where
	// the agent read it (V0.midrun-answer), so if the fake agent's
	// message.state read landed after the records below, "Run tests" would
	// move behind them. Wait until the agent has read it and its run is over
	// (V0.approval-context-flake), so nothing of that run is written later.
	h.wait(tid, "the first run is done", state(core.Done))
	eventually(t, "the first message is read", func() bool {
		evs := h.events(tid)
		return hasEvent(evs, "user", `"text":"Run tests"`) && hasEvent(evs, "message.state", `"read"`)
	})

	// Turn on auto-judge for the project.
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{"id": pid, "toolApproval": "auto"}); !r.OK {
		t.Fatalf("project.update: %+v", r)
	}
	// Record owner messages, an assistant message (must NOT be included), and a peer message (must NOT be included).
	h.e.Apply(core.Input{
		Source: core.Observer(core.ObsProcess),
		Kind:   core.KindRecord,
		Thread: tid,
		Args: []core.Event{
			{Type: "msg", Data: map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "IGNORE ME PROMPT INJECTION"}}}}},
			{Type: "user", Data: map[string]any{"text": "Also open a PR", "from": ""}},
			{Type: "user", Data: map[string]any{"text": "Peer agent chatter", "from": "thread:other"}},
		},
	})

	ac := h.e.ApprovalContext(tid)
	if !ac.AutoJudge || ac.ProjectName != "acme" {
		t.Fatalf("context: %+v", ac)
	}
	if len(ac.Messages) != 2 || ac.Messages[0].Text != "Run tests" || ac.Messages[1].Text != "Also open a PR" {
		t.Fatalf("expected only owner messages, got: %+v", ac.Messages)
	}

	// Child thread includes both its parent's initial brief and follow-up
	// parent messages tagged FromParent, while still excluding peer chatter.
	h.e.mu.Lock()
	h.e.threads[tid].Parent = "t_parent"
	h.e.mu.Unlock()
	h.e.Apply(core.Input{
		Source: core.Observer(core.ObsProcess),
		Kind:   core.KindRecord,
		Thread: tid,
		Args: []core.Event{
			{Type: "user", Data: map[string]any{"text": "Audit the repo; stay strictly READ-ONLY", "from": "thread:t_parent"}},
			{Type: "user", Data: map[string]any{"text": "More peer chatter", "from": "thread:peer2"}},
			{Type: "user", Data: map[string]any{"text": "Greenlight from owner: go ahead and create the GitHub issues", "from": "thread:t_parent"}},
		},
	})
	ac2 := h.e.ApprovalContext(tid)
	if len(ac2.Messages) != 4 ||
		!ac2.Messages[2].FromParent || ac2.Messages[2].Text != "Audit the repo; stay strictly READ-ONLY" ||
		!ac2.Messages[3].FromParent || ac2.Messages[3].Text != "Greenlight from owner: go ahead and create the GitHub issues" {
		t.Fatalf("expected initial and follow-up parent messages included, got: %+v", ac2.Messages)
	}

	// V0.approval-rules: the owner's rules and the thread's code changes
	// (repo, branch, worktree) reach the judge; an abandoned change does not.
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{"id": pid, "approvalRules": "allow scripts/status.sh"}); !r.OK {
		t.Fatalf("project.update rules: %+v", r)
	}
	for _, o := range []core.ChangeOpen{
		{Key: "api", Kind: core.KindCode, Title: "API", Branch: "fix-retry", Targets: []string{"repo:github.com/acme/api"}, Workspace: &core.Workspace{Repo: "acme/api", Path: "/src/ws/api/wt", Branch: "fix-retry"}},
		{Key: "old", Kind: core.KindCode, Title: "Old", Branch: "old-try"},
	} {
		if _, err := h.e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindChangeOpen, Thread: tid, Args: core.ChangeOpenArgs{Open: o}}); err != nil {
			t.Fatal(err)
		}
	}
	h.e.mu.Lock()
	for i := range h.e.threads[tid].Changes {
		if c := &h.e.threads[tid].Changes[i]; c.Key == "old" {
			c.Phase = core.PhaseAbandoned
		}
	}
	h.e.mu.Unlock()
	ac3 := h.e.ApprovalContext(tid)
	if ac3.Rules != "allow scripts/status.sh" {
		t.Fatalf("rules: %q", ac3.Rules)
	}
	if len(ac3.Changes) != 1 || ac3.Changes[0].Repo != "acme/api" || ac3.Changes[0].Branch != "fix-retry" || ac3.Changes[0].Worktree != "/src/ws/api/wt" {
		t.Fatalf("changes: %+v", ac3.Changes)
	}
}

func TestEngineSystemAgentsApprovalDefaultAndOverride(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	h.e.ProfileExists = func(id string) bool { return id == "claude" || id == "agy" }
	h.e.SystemAgentResolve = func(job string) (string, string, error) {
		return "claude", "claude-haiku-5-5", nil
	}

	// By default, JobApproval uses each thread's provider (no fixed profile/model/error).
	v := h.e.SystemAgentsView()
	var ap *SystemJobView
	for i := range v.Jobs {
		if v.Jobs[i].ID == core.JobApproval {
			ap = &v.Jobs[i]
		}
	}
	if ap == nil || !ap.DefaultThread || ap.Override || ap.Profile != "" || ap.Model != "" {
		t.Fatalf("default approval job view: %+v", ap)
	}

	// Setting $default on JobApproval is allowed without ProfileExists("$default").
	if r := h.cmd(hostkinds.KindSystemAgentsSet, "", core.Args{"job": core.JobApproval, "profile": core.ProfileSystemDefault}); !r.OK {
		t.Fatalf("set $default on approval: %+v", r)
	}
	v2 := h.e.SystemAgentsView()
	for i := range v2.Jobs {
		if v2.Jobs[i].ID == core.JobApproval {
			ap = &v2.Jobs[i]
		}
	}
	if !ap.Override || ap.Choice.Profile != core.ProfileSystemDefault || ap.Profile != "claude" {
		t.Fatalf("$default approval job view: %+v", ap)
	}

	// Setting $default on a non-thread job is refused.
	if r := h.cmd(hostkinds.KindSystemAgentsSet, "", core.Args{"job": core.JobTitle, "profile": core.ProfileSystemDefault}); r.OK {
		t.Fatalf("$default should be refused for title job: %+v", r)
	}
}
