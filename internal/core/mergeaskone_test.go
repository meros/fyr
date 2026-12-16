package core

import (
	"testing"
	"time"
)

// V0.merge-ask-one-per-pr: a thread has at most one open or held merge ask
// per PR, and the owner never sees a second card for a PR and head another
// thread already asks about.

func mergeAskOf(th *Thread) []Decision {
	var out []Decision
	for _, d := range append(append([]Decision{}, th.Decisions...), th.HeldAsks...) {
		if isMergeAsk(d) {
			out = append(out, d)
		}
	}
	return out
}

// SPEC V0.merge-ask-one-per-pr (1): an ask whose head is the short SHA of the
// open ask's head is the same ask.
func TestMergeAskShortHeadReturnsTheOpenAsk(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	th, _ := heldAsk(t, now)
	th, _, res, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_short", Change: askURL, Ask: AskMerge, Args: map[string]any{"head": askHead[:7]}, After: "follow up"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := res.Reply.(ChangeRequestReply)
	if !r.Again || r.ID != "d_merge" || len(mergeAskOf(th)) != 1 {
		t.Fatalf("a short head made a second ask: %+v asks %+v", r, mergeAskOf(th))
	}
}

// SPEC V0.merge-ask-one-per-pr (2): a new ask on the same PR that differs
// (another head, another method) replaces the older one.
func TestMergeAskOnTheSamePRReplacesTheOlder(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	th, _ := heldAsk(t, now)
	th, _, res, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_rebase", Change: th.Changes[0].ID, Ask: AskMerge, Args: map[string]any{"method": "rebase"}, After: "follow up"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	asks := mergeAskOf(th)
	if len(asks) != 1 || asks[0].ID != "d_rebase" {
		t.Fatalf("two asks for one PR: %+v", asks)
	}
	d := hasEvent(res, "decision.closed")
	if d == nil || d["id"] != "d_merge" || d["replaced"] != "d_rebase" {
		t.Fatalf("the older ask was not closed as replaced: %+v", res.Events)
	}
	if ns := resultNotices(Reduced{Events: res.Events}); len(ns) != 0 {
		t.Fatalf("a replaced ask told the agent something: %+v", ns)
	}
}

// SPEC V0.merge-ask-one-per-pr (3): an ask by the URL of a PR Fyr has not read
// yet binds to the thread's change on that work, not to a new change
// titled "owner/repo#N".
func TestMergeAskByURLBindsToTheTrackingChange(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t1"}
	c, _, err := OpenChange(th, ChangeOpen{Key: "fix/tab-bar", Kind: KindCode, Title: "Tab bar moves once", Branch: "fix/tab-bar",
		Targets: []string{"repo:github.com/acme/web"}}, ByAgent, now)
	if err != nil {
		t.Fatal(err)
	}
	id := c.ID
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d1", Change: "https://github.com/acme/web/pull/12", Ask: AskMerge, Args: map[string]any{"head": "2b1353b0ab"}, After: "follow up"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Changes) != 1 || th.Changes[0].ID != id || th.Changes[0].PRURL() != "https://github.com/acme/web/pull/12" {
		t.Fatalf("the ask made a second change: %+v", th.Changes)
	}
	if a := mergeAskOf(th); len(a) != 1 || a[0].Effect.Args["change"] != id || a[0].Effect.Args["title"] != "Tab bar moves once" {
		t.Fatalf("the ask is not on the tracking change: %+v", a)
	}
}

// SPEC V0.merge-ask-one-per-pr (4): when Fyr folds the change it made for a
// PR into the change on its branch, the open ask moves with it, so the
// owner's answer reaches the agent about the change it knows.
func TestFoldMovesTheMergeAsk(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t1"}
	for _, b := range []string{"fix/a", "fix/b"} { // two candidates: the URL cannot pick one
		if _, _, err := OpenChange(th, ChangeOpen{Key: b, Kind: KindCode, Title: "Work on " + b, Branch: b,
			Targets: []string{"repo:github.com/acme/web"}}, ByAgent, now); err != nil {
			t.Fatal(err)
		}
	}
	url := "https://github.com/acme/web/pull/12"
	th, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d1", Change: url, Ask: AskMerge, Args: map[string]any{"head": "2b1353b0ab"}, After: "follow up"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Changes) != 3 {
		t.Fatalf("want the change made for the PR: %+v", th.Changes)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
		Args: PR{URL: url, Repo: "acme/web", Number: 12, State: PROpen, Head: "2b1353b0ab", Branch: "fix/b", Checks: ChecksPending, CheckedAt: &now}}, now)
	if err != nil {
		t.Fatal(err)
	}
	keep := FindChange(th, "fix/b")
	if len(th.Changes) != 2 || keep == nil || keep.PRURL() != url {
		t.Fatalf("the PR's change did not fold into fix/b: %+v", th.Changes)
	}
	if a := mergeAskOf(th); len(a) != 1 || a[0].Effect.Args["change"] != keep.ID || a[0].Effect.Args["title"] != keep.Title {
		t.Fatalf("the ask still names the folded change: %+v", a)
	}
}

// SPEC V0.merge-ask-one-per-pr (5): when another thread already asks to merge
// the same PR at the same head, the second thread is told so and no
// second card is made.
func TestMergeAskOfAnotherThreadIsNotRepeated(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	th, _, _, err := Reduce(&Thread{ID: "t1"}, &View{}, askPR(now, nil), now)
	if err != nil {
		t.Fatal(err)
	}
	other := []OtherAsk{{Thread: "t2", ID: "d_other", PR: askURL, Head: askHead[:7]}}
	th, _, res, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_mine", Change: th.Changes[0].ID, Ask: AskMerge, Elsewhere: other, After: "follow up"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := res.Reply.(ChangeRequestReply)
	if r.Elsewhere == nil || r.Elsewhere.Thread != "t2" || r.ID != "d_other" || len(mergeAskOf(th)) != 0 {
		t.Fatalf("a second card for the same PR and head: %+v asks %+v", r, mergeAskOf(th))
	}
	// Another head is another ask: the other thread's ask is about an older commit.
	other[0].Head = "0123456789"
	_, _, res, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_mine", Change: th.Changes[0].ID, Ask: AskMerge, Elsewhere: other, After: "follow up"}}, now)
	if r, _ := res.Reply.(ChangeRequestReply); err != nil || r.Elsewhere != nil || r.ID != "d_mine" {
		t.Fatalf("an ask on another head was taken for the other thread's: %v %+v", err, r)
	}
}
