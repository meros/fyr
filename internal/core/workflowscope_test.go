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
		Args: ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, After: "follow up"}}, now)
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

// V0.github-merge-recheck: on a missingScope merge ask, change.refresh emits
// EffectChangeRefresh without marking merged on trust or dropping
// SettleOnLand / ThenOnLand; when the poller then observes the PR merged on
// GitHub, the ask closes as quiet void (done: true, no wake) and the land
// intent fires normally.
func TestWorkflowScopeRefreshObservesMergeAndFiresLandIntents(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	green := func(p *PR) {
		p.Checks, p.MergeState, p.ChecksDone, p.ChecksTotal, p.MissingScope = ChecksPass, "CLEAN", 5, 5, "workflow"
	}

	t.Run("settle on land", func(t *testing.T) {
		t.Parallel()
		th, _, _, err := Reduce(&Thread{ID: "t1"}, &View{}, askPR(now, green), now)
		if err != nil {
			t.Fatal(err)
		}
		cid := th.Changes[0].ID
		th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
			Args: ChangeRequest{ID: "d_merge", Change: cid, Ask: AskMerge, Settle: true, SettleAuto: true}}, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(th.Decisions) != 1 || th.Changes[0].SettleOnLand == nil {
			t.Fatalf("setup: decisions=%d settle=%+v", len(th.Decisions), th.Changes[0].SettleOnLand)
		}
		// Owner triggers Check now / return refresh: emits EffectChangeRefresh, keeps ask and settle intent intact.
		th, _, res, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: KindChangeRefresh, Thread: "t1",
			Args: Args{"change": cid}}, now.Add(5*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Effects) != 1 || res.Effects[0].Kind != EffectChangeRefresh {
			t.Fatalf("refresh effects = %+v, want [change.refresh]", res.Effects)
		}
		if len(th.Decisions) != 1 || th.Changes[0].SettleOnLand == nil {
			t.Fatalf("refresh must not close ask or drop settle intent: decisions=%d settle=%+v", len(th.Decisions), th.Changes[0].SettleOnLand)
		}
		// Poller observes the PR merged on GitHub: ask voids quietly (done: true, Next) and settle fires.
		mergedAt := now.Add(8 * time.Second)
		th, _, res, err = Reduce(th, &View{}, askPR(mergedAt, func(p *PR) {
			p.State, p.Checks = PRMerged, ChecksPass
		}), mergedAt)
		if err != nil {
			t.Fatal(err)
		}
		if len(th.Decisions) != 0 {
			t.Fatalf("ask stayed open after merge: %+v", th.Decisions)
		}
		var sawVoidDone, sawSettle bool
		for _, ev := range res.Events {
			if m, ok := ev.Data.(map[string]any); ok && ev.Type == "decision.closed" && m["void"] == true && m["done"] == true {
				sawVoidDone = true
			}
			if ev.Type == "settle.onLand" {
				sawSettle = true
			}
		}
		if !sawVoidDone {
			t.Fatalf("missing void done:true close event: %+v", res.Events)
		}
		if !sawSettle || th.Settle.At == nil {
			t.Fatalf("SettleOnLand did not fire: saw=%v settle=%+v", sawSettle, th.Settle)
		}
		if n := queuedWith(th, "is void"); n == nil || n.Urgency != Next {
			t.Fatalf("void notice = %+v, want Next (no wake)", n)
		}
	})

	t.Run("then on land", func(t *testing.T) {
		t.Parallel()
		th, _, _, err := Reduce(&Thread{ID: "t2"}, &View{}, askPR(now, green), now)
		if err != nil {
			t.Fatal(err)
		}
		cid := th.Changes[0].ID
		th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t2",
			Args: ChangeRequest{ID: "d_merge", Change: cid, Ask: AskMerge, Then: &ThenOnLand{Stage: "dev", Type: CondDeployTo("dev")}}}, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(th.Decisions) != 1 || th.Changes[0].ThenOnLand == nil {
			t.Fatalf("setup: decisions=%d then=%+v", len(th.Decisions), th.Changes[0].ThenOnLand)
		}
		// Refresh keeps ask and then intent intact.
		th, _, res, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: KindChangeRefresh, Thread: "t2",
			Args: Args{"change": cid}}, now.Add(5*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Effects) != 1 || res.Effects[0].Kind != EffectChangeRefresh {
			t.Fatalf("refresh effects = %+v, want [change.refresh]", res.Effects)
		}
		if len(th.Decisions) != 1 || th.Changes[0].ThenOnLand == nil {
			t.Fatalf("refresh dropped ask or then intent: decisions=%d then=%+v", len(th.Decisions), th.Changes[0].ThenOnLand)
		}
		// Poller observes merge: ask voids quietly and then watch arms.
		mergedAt := now.Add(8 * time.Second)
		th, _, res, err = Reduce(th, &View{}, askPR(mergedAt, func(p *PR) {
			p.State, p.Checks = PRMerged, ChecksPass
		}), mergedAt)
		if err != nil {
			t.Fatal(err)
		}
		if len(th.Decisions) != 0 {
			t.Fatalf("ask stayed open after merge: %+v", th.Decisions)
		}
		var sawThen bool
		for _, ev := range res.Events {
			if ev.Type == "then.onLand" {
				sawThen = true
			}
		}
		if !sawThen {
			t.Fatalf("ThenOnLand did not arm watch: %+v", res.Events)
		}
		if n := queuedWith(th, "is void"); n == nil || n.Urgency != Next {
			t.Fatalf("void notice = %+v, want Next (no wake)", n)
		}
	})
}
