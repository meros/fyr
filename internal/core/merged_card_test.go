package core

import (
	"strings"
	"testing"
	"time"
)

// V0.merged-card-goes: an ask that names its PR in another case or with a
// page's tail is about the same PR: it opens on green, and goes when the PR
// merges on GitHub.
func TestMergeAskFindsItsPRHoweverTheURLIsWritten(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)
	url, head := "https://github.com/acme/app/pull/88", "abc1234def5678"
	seen := func(state PRState, at time.Time) Input {
		return Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
			Args: PR{URL: url, Repo: "acme/app", Number: 88, State: state, Checks: ChecksPass, Head: head, CheckedAt: &at}}
	}
	th, _, _, err := Reduce(prThread(t, url, now), &View{}, seen("OPEN", now), now)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, After: "follow up",
			Args: map[string]any{"head": head, "pr": "https://github.com/Acme/App/pull/88/files"}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 1 || len(th.HeldAsks) != 0 {
		t.Fatalf("the ask on a green PR did not open: open %d, held %d", len(th.Decisions), len(th.HeldAsks))
	}
	later := now.Add(time.Minute)
	th, _, res, err := Reduce(th, &View{}, seen("MERGED", later), later)
	if err != nil {
		t.Fatal(err)
	}
	if d := closedEvent(res, "d_merge"); len(th.Decisions) != 0 || d == nil || d["landed"] != true {
		t.Fatalf("the ask is still open: %+v", th.Decisions)
	}
	if why := prGuard(true)(th, map[string]any{"pr": url, "head": head}); why != AlreadyMergedPR {
		t.Fatalf("a press on a merged PR: %q", why)
	}
}

// The owner's press on a PR somebody merged first says so, not "You merged".
func TestOwnerLineOfAnAlreadyMergedPR(t *testing.T) {
	t.Parallel()
	req := EffectReq{Action: FyrMerge, Args: map[string]any{"pr": "https://github.com/acme/app/pull/88", "method": "squash"}}
	if got := ownerLine(req, true, AlreadyMerged); got != "#88 was already merged on GitHub." {
		t.Fatal(got)
	}
	if got := ownerLine(req, true, "✓ done"); !strings.HasPrefix(got, "You merged #88 (squash).") {
		t.Fatal(got)
	}
}
