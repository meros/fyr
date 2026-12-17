package core

import (
	"strings"
	"testing"
)

// V0.offer-new-settle: an in: "new" chip offered with settle: true settles the
// offering thread when its thread starts, as settle_request would (the
// project's setting picks auto or the Settle chip), and its result does not
// wake the agent. A failed start still wakes it; without settle nothing changes.
func TestOfferNewSettleSettlesOnStart(t *testing.T) {
	t.Parallel()
	start := func(t *testing.T, spec ActionSpec, ok bool) (*Thread, Result) {
		t.Helper()
		th := &Thread{ID: "t", Title: "x", Cwd: "/w"}
		th, _ = fstep(t, th, Input{Source: FromAgent, Kind: KindActionOffer, Args: OfferArgs{On: OnThread, Spec: spec}}, at(1))
		o := th.Offers[0]
		th, res := fstep(t, th, Input{Source: FromOwner, Kind: KindActionPress, Args: Args{"on": OnThread, "action": o.ID, "digest": o.Digest}}, at(2))
		if len(res.Effects) != 1 || res.Effects[0].Kind != EffectThread {
			t.Fatalf("press: %+v", res.Effects)
		}
		text := "Started thread t_child."
		if !ok {
			text = "too many threads"
		}
		return fstep(t, th, Input{Source: FromEffect("fx_1"), Kind: KindEffectResult, Args: EffectResult{Effect: res.Effects[0], OK: ok, Text: text}}, at(3))
	}
	chip := ActionSpec{ID: "fix", Label: "Fix it in a new thread", Run: RunAgent, Prompt: "fix it", In: "new"}

	t.Run("asks", func(t *testing.T) {
		s := chip
		s.Settle = true
		th, res := start(t, s, true)
		if wakes(res) {
			t.Fatal("a settling start woke the agent")
		}
		if th.SettleAsk == nil || !strings.Contains(th.SettleAsk.Why, "handed off") {
			t.Fatalf("no Settle chip: %+v", th.SettleAsk)
		}
		if n := queued(t, th, "result:thread:fix"); n.Urgency != Next {
			t.Fatalf("notice: %+v", n)
		}
	})
	t.Run("auto", func(t *testing.T) {
		s := chip
		s.Settle, s.SettleAuto = true, true
		th, res := start(t, s, true)
		if wakes(res) || th.SettleAsk != nil || (!SettlesWhenDone(th) && th.Settle.At == nil) {
			t.Fatalf("auto: wakes=%v ask=%+v settle=%+v", wakes(res), th.SettleAsk, th.Settle)
		}
	})
	t.Run("failed", func(t *testing.T) {
		s := chip
		s.Settle = true
		th, res := start(t, s, false)
		if !wakes(res) || th.SettleAsk != nil || SettlesWhenDone(th) {
			t.Fatalf("failed: wakes=%v ask=%+v", wakes(res), th.SettleAsk)
		}
	})
	t.Run("without", func(t *testing.T) {
		th, res := start(t, chip, true)
		if !wakes(res) || th.SettleAsk != nil || SettlesWhenDone(th) {
			t.Fatalf("without: wakes=%v ask=%+v", wakes(res), th.SettleAsk)
		}
	})
	t.Run("only new", func(t *testing.T) {
		s := chip
		s.In, s.Settle = "this", true
		th := &Thread{ID: "t", Title: "x"}
		if _, _, _, err := Reduce(th, nil, Input{Source: FromAgent, Kind: KindActionOffer, Thread: "t", Args: OfferArgs{On: OnThread, Spec: s}}, at(1)); err == nil {
			t.Fatal(`settle on an in: "this" chip was taken`)
		}
	})
}
