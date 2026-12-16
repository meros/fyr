package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// V0.merge-post-intent, SPEC 5.12, 7.6: every merge ask requires exactly one
// post-merge intent (settle, then, or after). after is stored trimmed and
// bounded on the change, included in fyr_state and ChangeLine, wakes on merge
// success, and clears when the change lands, ends, is dismissed, or no longer
// has an open/held merge ask or merge in flight.

func afterAsk(t *testing.T, after string, now time.Time) *Thread {
	t.Helper()
	th := prThread(t, landURL, now)
	th, _, _, err := Reduce(th, &View{}, greenPR(landURL, landHead, now), now)
	if err != nil {
		t.Fatal(err)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d_merge", Change: th.Changes[0].ID, Ask: AskMerge, Args: map[string]any{"head": landHead},
			After: after}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Decisions) != 1 {
		t.Fatalf("setup: the ask is not open: %+v", th.Decisions)
	}
	return th
}

func TestMergeAskRequiresExactlyOnePostMergeIntent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	th := prThread(t, landURL, now)
	th, _, _, err := Reduce(th, &View{}, greenPR(landURL, landHead, now), now)
	if err != nil {
		t.Fatal(err)
	}
	cid := th.Changes[0].ID
	then := &ThenOnLand{Stage: "dev", Type: CondDeployTo("dev")}

	// Missing intent or whitespace-only after must be refused and name all three options.
	for _, tc := range []struct {
		name string
		req  ChangeRequest
	}{
		{"none", ChangeRequest{ID: "d1", Change: cid, Ask: AskMerge}},
		{"whitespace after", ChangeRequest{ID: "d2", Change: cid, Ask: AskMerge, After: "   \t\n  "}},
	} {
		_, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1", Args: tc.req}, now)
		if err == nil {
			t.Fatalf("%s: merge ask without intent was accepted", tc.name)
		}
		for _, word := range []string{"settle", "then", "after"} {
			if !strings.Contains(err.Error(), word) {
				t.Errorf("%s: error %q does not name %q", tc.name, err.Error(), word)
			}
		}
	}

	// Mutually exclusive combinations must be refused.
	for _, tc := range []struct {
		name string
		req  ChangeRequest
	}{
		{"settle+then", ChangeRequest{ID: "d3", Change: cid, Ask: AskMerge, Settle: true, Then: then}},
		{"settle+after", ChangeRequest{ID: "d4", Change: cid, Ask: AskMerge, Settle: true, After: "open cleanup PR"}},
		{"then+after", ChangeRequest{ID: "d5", Change: cid, Ask: AskMerge, Then: then, After: "open cleanup PR"}},
		{"all three", ChangeRequest{ID: "d6", Change: cid, Ask: AskMerge, Settle: true, Then: then, After: "open cleanup PR"}},
	} {
		if _, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1", Args: tc.req}, now); err == nil {
			t.Fatalf("%s: mutually exclusive intent was accepted", tc.name)
		}
	}

	// after on a non-merge ask must be refused.
	if _, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: "t1",
		Args: ChangeRequest{ID: "d7", Ask: AskFyrDeploy, FyrRepo: true, After: "verify build"}}, now); err == nil {
		t.Fatal("after with fyr.deploy was accepted")
	}
}

func TestMergeAskWithAfterStoresTrimsTruncatesAndShowsInState(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	th := afterAsk(t, "  cut release tag\n\tand verify next build  ", now)
	c := &th.Changes[0]
	if c.AfterOnLand != "cut release tag and verify next build" {
		t.Fatalf("AfterOnLand = %q", c.AfterOnLand)
	}
	if c.SettleOnLand != nil || c.ThenOnLand != nil {
		t.Fatalf("unexpected settle/then: %+v %+v", c.SettleOnLand, c.ThenOnLand)
	}
	st, err := StateText(th, "changes", now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st, "after merge: cut release tag and verify next build") {
		t.Fatalf("StateText missing after merge: %q", st)
	}
	line := ChangeLine(c)
	if !strings.Contains(line, "after merge: cut release tag and verify next build") {
		t.Fatalf("ChangeLine missing after merge: %q", line)
	}

	// Long after note is truncated cleanly like Why (<= 200 bytes, ends with ellipsis).
	long := strings.Repeat("a", 260)
	th2 := afterAsk(t, long, now)
	got := th2.Changes[0].AfterOnLand
	if len(got) > 200 || !strings.HasSuffix(got, "…") {
		t.Fatalf("long AfterOnLand not cleanly truncated: len=%d %q", len(got), got)
	}
}

func TestMergeAskWithAfterWakesOnSuccessAndClearsOnLand(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	th := afterAsk(t, "open cleanup PR", now)
	th, _ = landMerge(t, th, true, now.Add(time.Minute))
	if n := mergeNotice(th); n == nil || n.Urgency != Wake {
		t.Fatalf("merge with after must wake on success: %+v", th.Feed.Queue)
	}
	// Still in flight until PR is observed merged.
	if th.Changes[0].AfterOnLand != "open cleanup PR" {
		t.Fatalf("AfterOnLand dropped while merge in flight: %q", th.Changes[0].AfterOnLand)
	}
	at := now.Add(2 * time.Minute)
	th, _, _, err := Reduce(th, &View{}, mergedPR(at), at)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].AfterOnLand != "" {
		t.Fatalf("AfterOnLand outlived landing: %q", th.Changes[0].AfterOnLand)
	}
	if th.Settle.At != nil || th.SettleAsk != nil || SettlesWhenDone(th) {
		t.Fatal("merge with after settled the thread")
	}
}

func TestMergeAskWithAfterClearsWhenAskEnds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

	// Failed merge drops it and wakes.
	th := afterAsk(t, "cut release tag", now)
	th, _ = landMerge(t, th, false, now.Add(time.Minute))
	if th.Changes[0].AfterOnLand != "" {
		t.Fatalf("failed merge kept AfterOnLand: %q", th.Changes[0].AfterOnLand)
	}
	if !th.Feed.wakes(now.Add(time.Minute)) {
		t.Fatalf("failed merge did not wake: %+v", th.Feed.Queue)
	}

	// Owner decline drops it.
	th = afterAsk(t, "cut release tag", now)
	th, _, _, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.answer", Thread: "t1",
		Args: Args{"decisionId": "d_merge", "allow": false}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].AfterOnLand != "" {
		t.Fatalf("declined merge kept AfterOnLand: %q", th.Changes[0].AfterOnLand)
	}

	// CI turns red (ask closed by gate) drops it.
	th = afterAsk(t, "cut release tag", now)
	red := now.Add(time.Minute)
	th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Thread: "t1",
		Args: PR{URL: landURL, Repo: "acme/app", Number: 88, State: "OPEN", Checks: ChecksFail, Head: "0123456789abcd", CheckedAt: &red}}, red)
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].AfterOnLand != "" {
		t.Fatalf("red CI kept AfterOnLand: %q", th.Changes[0].AfterOnLand)
	}

	// Ending the change drops it.
	th = afterAsk(t, "cut release tag", now)
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromOwner, Kind: "change.end", Thread: "t1",
		Args: Args{"change": th.Changes[0].ID}}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].AfterOnLand != "" {
		t.Fatalf("ended change kept AfterOnLand: %q", th.Changes[0].AfterOnLand)
	}

	// Dismissing the change drops it on next reduce.
	th = afterAsk(t, "cut release tag", now)
	th.Changes[0].Dismissed = true
	th, _, _, err = Reduce(th, &View{}, Input{Source: Observer(ObsClock), Kind: KindClock, Thread: "t1"}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].AfterOnLand != "" {
		t.Fatalf("dismissed change kept AfterOnLand: %q", th.Changes[0].AfterOnLand)
	}
}

func TestChangeAfterOnLandBackwardCompatibleJSON(t *testing.T) {
	t.Parallel()
	raw := `{"id":"t1","changes":[{"id":"c_1","key":"k","kind":"code","title":"PR","phase":"review","phaseBy":"observed","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}]}`
	var th Thread
	if err := json.Unmarshal([]byte(raw), &th); err != nil {
		t.Fatal(err)
	}
	if th.Changes[0].AfterOnLand != "" {
		t.Fatalf("stored thread without afterOnLand got %q", th.Changes[0].AfterOnLand)
	}
	out, err := json.Marshal(th.Changes[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "afterOnLand") {
		t.Fatalf("empty afterOnLand was not omitted: %s", out)
	}
}
