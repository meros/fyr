package core

import (
	"strings"
	"testing"
	"time"
)

// V0.delivered: a thread is done when its purpose is delivered, wherever the
// work landed. On a project that settles, every kind of delivery settles the
// thread by itself once nothing waits; on a project that asks, every kind
// offers the chip; a word with no kind (open-ended work never calls) only
// ever offers it.

func deliverReq(kind DeliveryKind, ref, proof string, auto bool) Input {
	a := Args{"why": "done", "auto": auto}
	if kind != "" {
		a["kind"], a["ref"], a["proof"] = string(kind), ref, proof
	}
	return Input{Source: FromAgent, Kind: KindSettleRequest, Args: a}
}

// ranThread is a thread whose Run card ran with exit.
func ranThread(ok, running bool) *Thread {
	end := ct0
	return &Thread{ID: "t_1", Actions: Actions{Runs: []ActionRun{{On: OnThread, Action: "run-1", Label: "Run", By: ByOwner, At: ct0,
		Request: true, Running: running, OK: ok, Exit: map[bool]int{true: 0, false: 2}[ok], EndedAt: &end}}}}
}

func landed() []Change {
	return []Change{{ID: "c_1", Kind: KindCode, Title: "fix", Phase: PhaseLanded, PR: &PR{State: PRMerged, Number: 12}}}
}

func TestEveryDeliverySettlesOnAProjectThatSettles(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		th         *Thread
		kind       DeliveryKind
		ref, proof string
		wantRef    string
		wantProof  string
	}{
		"merged":    {&Thread{ID: "t_1", Changes: landed()}, DeliveredMerged, "", "", "PR #12", "landed"},
		"ran":       {ranThread(true, false), DeliveredRan, "", "", "run-1", "exit 0"},
		"pushed":    {&Thread{ID: "t_1"}, DeliveredPushed, "abc123", "on origin/main", "abc123", "on origin/main"},
		"wrote":     {&Thread{ID: "t_1"}, DeliveredWrote, "/w/notes.md", "12 B", "/w/notes.md", "12 B"},
		"handoff":   {&Thread{ID: "t_1"}, DeliveredHandoff, "t_2", "thread \"x\"", "t_2", "thread \"x\""},
		"sent":      {&Thread{ID: "t_1"}, DeliveredSent, "https://example.com/issue/1", "", "https://example.com/issue/1", ""},
		"cancelled": {&Thread{ID: "t_1"}, DeliveredCancelled, "", "", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			th, v := c.th, &View{}
			res := step(t, th, v, deliverReq(c.kind, c.ref, c.proof, true), ct0)
			if res.Reply != SettleAskAuto {
				t.Fatalf("reply %v", res.Reply)
			}
			if th.Settle.At == nil {
				t.Fatalf("not settled: ask %+v", th.SettleAsk)
			}
			d := th.Settle.Delivery
			if d == nil || d.Kind != c.kind || d.Ref != c.wantRef || d.Proof != c.wantProof {
				t.Fatalf("settle record: %+v", d)
			}
			if hasEvent(res, EventDelivered) == nil {
				t.Fatal("no settle.delivered event")
			}
		})
	}
}

// An answer settles only once the owner has read it.
func TestAnAnswerSettlesOnceTheOwnerReadIt(t *testing.T) {
	t.Parallel()
	th, v := &Thread{ID: "t_1", ActivityAt: ct0}, &View{SeenAt: ct0.Add(-time.Minute)}
	step(t, th, v, deliverReq(DeliveredAnswered, "", "", true), ct0)
	if th.Settle.At != nil {
		t.Fatal("an unread answer settled")
	}
	if !SettlesWhenDone(th) || hasClaim(Claims(th, ct0, nil), ClaimSettleOffer) {
		t.Fatalf("an auto delivery shows as an offer: %+v", th.SettleAsk)
	}
	step(t, th, v, Input{Source: FromOwner, Kind: "thread.markSeen"}, ct0.Add(time.Minute))
	if th.Settle.At == nil || th.Settle.Delivery.Kind != DeliveredAnswered {
		t.Fatalf("read answer did not settle: %+v", th.Settle)
	}
}

// A project that asks offers the chip for every kind, with the delivery.
func TestAProjectThatAsksOffersTheChip(t *testing.T) {
	t.Parallel()
	th, v := ranThread(true, false), &View{}
	res := step(t, th, v, deliverReq(DeliveredRan, "", "", false), ct0)
	if res.Reply != SettleAskShown || th.Settle.At != nil {
		t.Fatalf("reply %v settle %+v", res.Reply, th.Settle)
	}
	if th.SettleAsk == nil || th.SettleAsk.Delivery == nil || th.SettleAsk.Delivery.Kind != DeliveredRan || th.SettleAsk.Auto {
		t.Fatalf("chip: %+v", th.SettleAsk)
	}
	if !hasClaim(Claims(th, ct0, nil), ClaimSettleOffer) {
		t.Fatal("no settle offer on the row")
	}
	// The owner's press keeps what was delivered on the settled row.
	step(t, th, v, Input{Source: FromOwner, Kind: "thread.settle"}, ct0.Add(time.Minute))
	if th.Settle.At == nil || th.Settle.Delivery == nil || th.Settle.Delivery.Kind != DeliveredRan {
		t.Fatalf("owner's settle lost the delivery: %+v", th.Settle)
	}
	// Unsettle forgets it.
	step(t, th, v, Input{Source: FromOwner, Kind: "thread.unsettle"}, ct0.Add(2*time.Minute))
	if th.Settle.Delivery != nil || th.Settle.Why != "" {
		t.Fatalf("unsettle kept the record: %+v", th.Settle)
	}
}

// A word that names no delivery only ever offers the chip.
func TestAWordWithoutAKindOnlyOffers(t *testing.T) {
	t.Parallel()
	th, v := &Thread{ID: "t_1", Changes: landed()}, &View{}
	res := step(t, th, v, deliverReq("", "", "", true), ct0)
	if res.Reply != SettleAskShown || th.Settle.At != nil || th.SettleAsk == nil || th.SettleAsk.Auto {
		t.Fatalf("reply %v ask %+v", res.Reply, th.SettleAsk)
	}
}

// Facts beat claims: a delivery the records contradict is refused, and
// nothing changes.
func TestADeliveryTheFactsContradictIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		th   *Thread
		in   Input
		want string
	}{
		"merged, nothing landed": {&Thread{ID: "t_1"}, deliverReq(DeliveredMerged, "", "", true), "settle: true"},
		"merged, a PR open": {&Thread{ID: "t_1", Changes: append(landed(), Change{ID: "c_2", Kind: KindCode, Phase: PhaseReview, PR: &PR{State: PROpen}})},
			deliverReq(DeliveredMerged, "", "", true), "still open"},
		"ran, none ran":     {&Thread{ID: "t_1"}, deliverReq(DeliveredRan, "", "", true), "run_request settle: true"},
		"ran, it failed":    {ranThread(false, false), deliverReq(DeliveredRan, "", "", true), "exit 2"},
		"ran, still runs":   {ranThread(false, true), deliverReq(DeliveredRan, "", "", true), "still runs"},
		"pushed, unchecked": {&Thread{ID: "t_1"}, deliverReq(DeliveredPushed, "abc", "", true), "could not check"},
		"wrote, no path":    {&Thread{ID: "t_1"}, deliverReq(DeliveredWrote, "", "", true), "needs ref"},
		"handoff, nobody":   {&Thread{ID: "t_1"}, deliverReq(DeliveredHandoff, "", "", true), "needs ref"},
		"an unknown kind":   {&Thread{ID: "t_1"}, deliverReq("shipped", "", "", true), "kind must be one of"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, _, err := Reduce(c.th, &View{}, c.in, ct0)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

// An auto delivery waits while anything is open: an open PR, a question to
// the owner, a pin; unpin turns it into the owner's chip.
func TestAnAutoDeliveryWaitsForWhatIsOpen(t *testing.T) {
	t.Parallel()
	t.Run("open PR", func(t *testing.T) {
		th, v := &Thread{ID: "t_1", Changes: []Change{{ID: "c_1", Kind: KindCode, Phase: PhaseReview, PR: &PR{State: PROpen}}}}, &View{}
		step(t, th, v, deliverReq(DeliveredSent, "https://example.com/x", "", true), ct0)
		if th.Settle.At != nil {
			t.Fatal("settled with a PR open")
		}
	})
	t.Run("pinned", func(t *testing.T) {
		th, v := &Thread{ID: "t_1", PinnedAt: &ct0}, &View{}
		step(t, th, v, deliverReq(DeliveredCancelled, "", "", true), ct0)
		if th.Settle.At != nil {
			t.Fatal("a pinned thread settled")
		}
		step(t, th, v, Input{Source: FromOwner, Kind: "thread.unpin"}, ct0.Add(time.Minute))
		if th.Settle.At != nil || th.SettleAsk == nil || th.SettleAsk.Auto {
			t.Fatalf("unpin: settle %+v ask %+v", th.Settle, th.SettleAsk)
		}
	})
	t.Run("running", func(t *testing.T) {
		th, v := &Thread{ID: "t_1"}, &View{}
		th.Running = true
		step(t, th, v, deliverReq(DeliveredCancelled, "", "", true), ct0)
		if th.Settle.At != nil {
			t.Fatal("settled while the run is live")
		}
	})
}

// A Run card with settle: true delivers on exit 0 without waking the agent;
// a failure wakes it and delivers nothing.
func TestARunCardWithSettleDeliversOnExitZero(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, auto, ok bool) (*Thread, Result) {
		t.Helper()
		th := &Thread{ID: "t", Title: "x", Cwd: "/w"}
		th, _ = fstep(t, th, Input{Source: FromAgent, Kind: KindRunRequest, Args: RunRequestArgs{Command: "make install", Why: "install it", Settle: true, SettleAuto: auto}}, at(1))
		o := th.Offers[0]
		if !o.Settle || o.SettleAuto != auto {
			t.Fatalf("the card lost settle: %+v", o)
		}
		th, res := fstep(t, th, Input{Source: FromOwner, Kind: KindActionPress, Args: Args{"on": OnThread, "action": o.ID, "digest": o.Digest}}, at(2))
		if len(res.Effects) != 1 {
			t.Fatalf("press: %+v", res.Effects)
		}
		exit := 0
		if !ok {
			exit = 1
		}
		return fstep(t, th, Input{Source: FromEffect("fx_1"), Kind: KindEffectResult, Args: EffectResult{Effect: res.Effects[0], OK: ok, Exit: exit, Text: "out"}}, at(3))
	}
	t.Run("auto", func(t *testing.T) {
		th, res := run(t, true, true)
		if wakes(res) || th.Settle.At == nil || th.Settle.Delivery == nil || th.Settle.Delivery.Kind != DeliveredRan {
			t.Fatalf("wakes=%v settle=%+v", wakes(res), th.Settle)
		}
	})
	t.Run("asks", func(t *testing.T) {
		th, res := run(t, false, true)
		if wakes(res) || th.Settle.At != nil || th.SettleAsk == nil || !strings.Contains(th.SettleAsk.Why, "install it") {
			t.Fatalf("wakes=%v ask=%+v", wakes(res), th.SettleAsk)
		}
	})
	t.Run("failed", func(t *testing.T) {
		th, res := run(t, true, false)
		if !wakes(res) || th.Settle.At != nil || th.SettleAsk != nil {
			t.Fatalf("failed: wakes=%v ask=%+v settle=%+v", wakes(res), th.SettleAsk, th.Settle)
		}
	})
}

// The owner's message clears the agent's delivery, as it cleared its word.
func TestTheOwnersMessageClearsTheDelivery(t *testing.T) {
	t.Parallel()
	th, v := &Thread{ID: "t_1", ActivityAt: ct0}, &View{}
	step(t, th, v, deliverReq(DeliveredAnswered, "", "", true), ct0)
	revive(th, v, ct0.Add(time.Minute))
	if th.SettleAsk != nil {
		t.Fatalf("kept: %+v", th.SettleAsk)
	}
}
