package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// V0.workflow-scope: a PR that edits .github/workflows/ cannot be merged
// by a gh login without the workflow scope; GitHub refuses it. Three merge
// asks on 8 Dec each got a Merge button whose press always failed. The
// ask still reaches the owner, whose decision it is, but no press, yes or
// auto-approval of Fyr runs gh pr merge: the card says why and links the
// PR on GitHub.
func TestNoWorkflowScopeNeverRunsFyrsMerge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	green := func(p *PR) {
		p.Checks, p.MergeState, p.ChecksDone, p.ChecksTotal, p.MissingScope = ChecksPass, "CLEAN", 5, 5, "workflow"
	}
	th, _, _, err := Reduce(&Thread{ID: "t1"}, &View{}, askPR(now, green), now)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge}}, now)
	if err != nil {
		t.Fatalf("the ask must reach the owner, whose decision it is: %v", err)
	}
	if len(th.Decisions) != 1 || len(th.HeldAsks) != 0 {
		t.Fatalf("the ask is not on a card: decisions %+v held %+v", th.Decisions, th.HeldAsks)
	}
	if n := ChangeNeed(th, &th.Changes[0]); n == nil || n.Cause != CauseAsk {
		t.Fatalf("need %+v", n)
	}
	// Fyr's merge never runs: not the owner's press, not the yes, not auto-merge.
	why := FyrEffects[FyrMerge].Blocked(th, map[string]any{"pr": askURL, "head": askHead})
	if !strings.Contains(why, "workflow scope") || !strings.Contains(why, "on GitHub") {
		t.Fatalf("Merge is not blocked with the reason: %q", why)
	}
	_, _, _, err = Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.answer", Thread: "t1", Args: Args{"decisionId": "d_merge", "allow": true}}, now)
	var rej *Rejection
	if !errors.As(err, &rej) || !strings.Contains(rej.Reason, "workflow scope") {
		t.Fatalf("the owner's yes ran gh pr merge: %v", err)
	}
	if asks := AutoMergeAsks(th); len(asks) != 0 {
		t.Fatalf("auto-merge would run gh pr merge: %+v", asks)
	}
	// The decline stays the owner's: Not yet closes the ask.
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.answer", Thread: "t1", Args: Args{"decisionId": "d_merge", "allow": false, "reason": DeclineNotYet}}, now)
	if err != nil || len(th.Decisions) != 0 {
		t.Fatalf("decline: %v %+v", err, th.Decisions)
	}
}

// A merge GitHub refused for the scope tells the agent the owner's way:
// merge it on GitHub; no rebase or push fixes it.
func TestRefusedForWorkflowScopeNamesGitHub(t *testing.T) {
	t.Parallel()
	text := "GraphQL: refusing to allow an OAuth App to create or update workflow `.github/workflows/pr.yml` without `workflow` scope (mergePullRequest)"
	if got := refusedNext(nil, text); !strings.Contains(got, "on GitHub") || !strings.Contains(got, "workflow") {
		t.Fatalf("next %q", got)
	}
}
