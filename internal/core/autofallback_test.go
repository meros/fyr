package core

import (
	"slices"
	"testing"
	"time"
)

// Decision 0046 §5: KindAutoFallback is observed + Untouched, never unsnoozes,
// never advances SeenAt, never revives asleep threads, and enforces all guards.
func TestAutoFallbackGuardsAndSnoozePreservation(t *testing.T) {
	t.Parallel()
	now := at(10)
	reset := now.Add(2 * time.Hour)
	quotaFail := &Failure{Class: ClassQuota, Message: "Individual quota reached. Resets in 2h.", At: now}

	t.Run("preserves snooze and seenAt", func(t *testing.T) {
		th := &Thread{
			ID:      "t1",
			Profile: "claude-a",
			Conversation: Conversation{
				Failure: quotaFail,
			},
		}
		v := &View{User: Owner, Entity: "t1", SeenAt: at(1)}
		SnoozeWhenDone(v, at(2))

		in := Input{
			Source: Observer(ObsQuota),
			Kind:   KindAutoFallback,
			Thread: "t1",
			Args: AutoFallbackArgs{
				Profile:       "claude-b",
				Model:         "sonnet",
				SourceAccount: "acct-a",
				TargetAccount: "acct-b",
				Reason:        "Claude A is out of quota until 12:00",
				Until:         &reset,
			},
		}
		after, afterV, res, err := Reduce(th, v, in, now)
		if err != nil {
			t.Fatalf("autoFallback failed: %v", err)
		}
		if !afterV.SeenAt.Equal(at(1)) {
			t.Fatalf("SeenAt moved: got %v, want %v", afterV.SeenAt, at(1))
		}
		if until, _ := SnoozeOf(afterV); until == nil {
			t.Fatalf("KindAutoFallback unsnoozed the thread")
		}
		if after.Handover == nil || after.Handover.To != "claude-b" || !after.Handover.Auto {
			t.Fatalf("expected auto handover to claude-b, got %+v", after.Handover)
		}
		if !slices.Equal(after.FallbackVisited, []string{"acct-a"}) {
			t.Fatalf("FallbackVisited = %v, want [acct-a]", after.FallbackVisited)
		}
		if len(res.Effects) != 1 || res.Effects[0].Kind != EffectHandover || !res.Effects[0].AsHandover().AutoFallback || !res.Effects[0].AsHandover().NoBrief {
			t.Fatalf("expected AutoFallback+NoBrief EffectHandover, got %+v", res.Effects)
		}
		if res.Effects[0].AsHandover().FallbackReason != "Claude A is out of quota until 12:00" {
			t.Fatalf("FallbackReason = %q", res.Effects[0].AsHandover().FallbackReason)
		}
		if vs := CheckThread(after, afterV, now, nil); len(vs) > 0 {
			t.Fatalf("state violations: %+v", vs)
		}
		if vs := CheckTransition(th, v, after, afterV, in, res, now, nil); len(vs) > 0 {
			t.Fatalf("transition violations: %+v", vs)
		}
		if k := Kinds[KindAutoFallback]; k == nil || !k.Untouched || !slices.Equal(k.From, observed) {
			t.Fatalf("kind metadata: %+v", k)
		}
	})

	cases := []struct {
		name  string
		setup func(*Thread)
		args  AutoFallbackArgs
	}{
		{
			name:  "settled",
			setup: func(th *Thread) { th.Settle.At = ptr(at(5)) },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "archived",
			setup: func(th *Thread) { th.ArchivedAt = ptr(at(5)) },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "running",
			setup: func(th *Thread) { th.Running = true; th.RunStartedAt = ptr(now) },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "starting",
			setup: func(th *Thread) { th.Starting = ptr(now) },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "handover in progress",
			setup: func(th *Thread) { th.Handover = &Handover{To: "claude-c", At: now} },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "open decision",
			setup: func(th *Thread) { th.Decisions = []Decision{{ID: "d1", Kind: DecisionAsk, CreatedAt: now}} },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name: "pending run card",
			setup: func(th *Thread) {
				th.Offers = []ActionSpec{{ID: "r1", Label: "Run", Run: RunScript, Request: true, Why: "deploy"}}
			},
			args: AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "running background task",
			setup: func(th *Thread) { th.Tasks = []Task{{ID: "k1", Status: TaskRunning}} },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "idle bystander",
			setup: func(th *Thread) { th.Failure = nil; th.Held = nil },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name: "outbox without quota stop",
			setup: func(th *Thread) {
				th.Failure = nil
				th.Held = []HeldMsg{{ID: "h1", Text: "hi", At: now}}
				th.Outbox = []OutMsg{{ID: "m1", State: "sent", Text: "old"}}
			},
			args: AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "max auto fallbacks reached",
			setup: func(th *Thread) { th.FallbackVisited = []string{"acct-0", "acct-1"} },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "same profile",
			setup: func(th *Thread) {},
			args:  AutoFallbackArgs{Profile: "claude-a", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
		{
			name:  "same account",
			setup: func(th *Thread) {},
			args:  AutoFallbackArgs{Profile: "claude-a2", SourceAccount: "acct-a", TargetAccount: "acct-a"},
		},
		{
			name:  "target already in FallbackVisited",
			setup: func(th *Thread) { th.FallbackVisited = []string{"acct-b"} },
			args:  AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		},
	}

	for _, c := range cases {
		t.Run("rejects "+c.name, func(t *testing.T) {
			th := &Thread{
				ID:           "t1",
				Profile:      "claude-a",
				Conversation: Conversation{Failure: quotaFail},
			}
			c.setup(th)
			_, _, _, err := Reduce(th, &View{User: Owner, Entity: "t1"}, Input{
				Source: Observer(ObsQuota),
				Kind:   KindAutoFallback,
				Thread: "t1",
				Args:   c.args,
			}, now)
			if err == nil {
				t.Fatalf("expected rejection for %s, got nil", c.name)
			}
		})
	}

	t.Run("allows outbox when QuotaStopped", func(t *testing.T) {
		th := &Thread{
			ID:      "t1",
			Profile: "claude-a",
			Conversation: Conversation{
				Failure: quotaFail,
				Outbox:  []OutMsg{{ID: "m1", State: "sent", Text: "fix bug"}},
			},
		}
		after, _, _, err := Reduce(th, &View{User: Owner, Entity: "t1"}, Input{
			Source: Observer(ObsQuota),
			Kind:   KindAutoFallback,
			Thread: "t1",
			Args:   AutoFallbackArgs{Profile: "claude-b", SourceAccount: "acct-a", TargetAccount: "acct-b"},
		}, now)
		if err != nil {
			t.Fatalf("expected success when QuotaStopped with Outbox, got %v", err)
		}
		if after.Handover == nil || after.Handover.To != "claude-b" {
			t.Fatalf("handover: %+v", after.Handover)
		}
	})
}

// Decision 0046 §5: FallbackVisited is NEVER cleared in resetAutoResumes or
// KindHandoverDone, and IS cleared on non-quota RunEnded, revive(), owner
// thread.handover, thread.dismiss, and thread.settle.
func TestFallbackVisitedLifecycle(t *testing.T) {
	t.Parallel()
	now := at(10)

	// Not cleared by resetAutoResumes or KindHandoverDone.
	th := &Thread{
		ID:      "t1",
		Profile: "claude-a",
		Conversation: Conversation{
			Handover:        &Handover{To: "claude-b", At: now, Auto: true},
			FallbackVisited: []string{"acct-a"},
		},
	}
	resetAutoResumes(th)
	if !slices.Equal(th.FallbackVisited, []string{"acct-a"}) {
		t.Fatalf("resetAutoResumes cleared FallbackVisited: %v", th.FallbackVisited)
	}
	after, _, _, err := Reduce(th, &View{User: Owner, Entity: "t1"}, Input{
		Source: Observer(ObsProcess),
		Kind:   KindHandoverDone,
		Thread: "t1",
		Args:   HandoverDoneArgs{Profile: "claude-b", Model: "m", SessionID: "s1", FirstText: "[Fyr] continue"},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(after.FallbackVisited, []string{"acct-a"}) {
		t.Fatalf("KindHandoverDone cleared FallbackVisited: %v", after.FallbackVisited)
	}

	// Quota RunEnded keeps FallbackVisited; non-quota RunEnded clears it.
	qTh := CloneThread(after)
	qTh.Running = true
	qTh.Starting = nil
	qTh.RunStartedAt = ptr(now)
	RunEnded(qTh, &Failure{Class: ClassQuota, Message: "quota", At: now}, now)
	if !slices.Equal(qTh.FallbackVisited, []string{"acct-a"}) {
		t.Fatalf("quota RunEnded cleared FallbackVisited: %v", qTh.FallbackVisited)
	}
	okTh := CloneThread(after)
	okTh.Running = true
	okTh.Starting = nil
	okTh.RunStartedAt = ptr(now)
	RunEnded(okTh, nil, now)
	if len(okTh.FallbackVisited) != 0 {
		t.Fatalf("non-quota RunEnded kept FallbackVisited: %v", okTh.FallbackVisited)
	}

	// revive() clears FallbackVisited.
	rTh := &Thread{ID: "t1", Profile: "claude-b", Conversation: Conversation{FallbackVisited: []string{"acct-a"}}}
	revive(rTh, &View{User: Owner, Entity: "t1"}, now)
	if len(rTh.FallbackVisited) != 0 {
		t.Fatalf("revive kept FallbackVisited: %v", rTh.FallbackVisited)
	}

	// Owner thread.handover clears FallbackVisited.
	hTh := &Thread{ID: "t1", Profile: "claude-b", Conversation: Conversation{FallbackVisited: []string{"acct-a"}}}
	hAfter, _, _, err := Reduce(hTh, &View{User: Owner, Entity: "t1"}, Input{
		Source: FromOwner, Kind: "thread.handover", Thread: "t1", Args: Args{"profile": "claude-c"},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(hAfter.FallbackVisited) != 0 {
		t.Fatalf("owner thread.handover kept FallbackVisited: %v", hAfter.FallbackVisited)
	}

	// thread.dismiss clears FallbackVisited.
	dTh := &Thread{ID: "t1", Profile: "claude-b", Conversation: Conversation{
		Failure:         &Failure{Class: ClassQuota, Message: "quota", At: now},
		FallbackVisited: []string{"acct-a"},
	}}
	dAfter, _, _, err := Reduce(dTh, &View{User: Owner, Entity: "t1"}, Input{
		Source: FromOwner, Kind: "thread.dismiss", Thread: "t1",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(dAfter.FallbackVisited) != 0 {
		t.Fatalf("thread.dismiss kept FallbackVisited: %v", dAfter.FallbackVisited)
	}

	// thread.settle clears FallbackVisited.
	sTh := &Thread{ID: "t1", Profile: "claude-b", Conversation: Conversation{FallbackVisited: []string{"acct-a"}}}
	sAfter, _, _, err := Reduce(sTh, &View{User: Owner, Entity: "t1"}, Input{
		Source: FromOwner, Kind: "thread.settle", Thread: "t1",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(sAfter.FallbackVisited) != 0 {
		t.Fatalf("thread.settle kept FallbackVisited: %v", sAfter.FallbackVisited)
	}
}

// Decision 0046 §5: KindHandoverDone emits ONE ordered [FirstText, ...releaseHeld]
// slice, clears old Outbox entries cleanly, and marks Starting before afterSteps
// so both SnoozeWhenDone and SettleWhenDone are preserved (even on Rung 1).
func TestHandoverDoneAtomicOrderOutboxClearAndPreservesSnoozeSettle(t *testing.T) {
	t.Parallel()
	now := at(10)

	t.Run("ordered FirstText then releaseHeld and clears outbox", func(t *testing.T) {
		th := &Thread{
			ID:      "t1",
			Profile: "claude-a",
			Conversation: Conversation{
				Handover: &Handover{To: "claude-b", At: now},
				Outbox:   []OutMsg{{ID: "old-1", State: "sent", Text: "unread msg"}},
				QuotaOut: &QuotaOut{Profile: "claude-a", Until: now.Add(time.Hour)},
				Held:     []HeldMsg{{ID: "held-1", Text: "follow up", At: now}},
			},
		}
		v := &View{User: Owner, Entity: "t1"}
		SnoozeWhenDone(v, at(2))
		SettleWhenDone(th, ByOwner, at(2))

		in := Input{
			Source: Observer(ObsProcess),
			Kind:   KindHandoverDone,
			Thread: "t1",
			Args: HandoverDoneArgs{
				Profile:   "claude-b",
				Model:     "m",
				SessionID: "s2",
				FirstText: "[Fyr] Handover context",
				Data:      map[string]any{"from": "claude-a", "to": "claude-b", "rung": "adopt"},
			},
		}
		after, afterV, res, err := Reduce(th, v, in, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(after.Outbox) != 0 {
			t.Fatalf("Outbox not cleared: %+v", after.Outbox)
		}
		if len(res.Effects) != 2 {
			t.Fatalf("want 2 ordered effects [FirstText, held-1], got %+v", res.Effects)
		}
		if res.Effects[0].Kind != EffectSend || res.Effects[0].AsSend().Text != "[Fyr] Handover context" || res.Effects[0].AsSend().From != FromHandover {
			t.Fatalf("first effect = %+v", res.Effects[0])
		}
		if res.Effects[1].Kind != EffectSend || res.Effects[1].AsSend().MessageID != "held-1" || res.Effects[1].AsSend().Text != "follow up" {
			t.Fatalf("second effect = %+v", res.Effects[1])
		}
		if after.Starting == nil {
			t.Fatal("expected Starting to be set before afterSteps")
		}
		if after.Settle.At != nil {
			t.Fatalf("SettleWhenDone fired prematurely: %+v", after.Settle)
		}
		if until, _ := SnoozeOf(afterV); until == nil {
			t.Fatal("SnoozeWhenDone woke prematurely")
		}
		// Outbox message state event emitted cleanly.
		sawClear := false
		for _, ev := range res.Events {
			if ev.Type == "message.state" {
				if d, _ := ev.Data.(map[string]any); d["id"] == "old-1" && !Unread(str(d["state"])) {
					sawClear = true
				}
			}
		}
		if !sawClear {
			t.Fatalf("expected terminal message.state for old-1 in %+v", res.Events)
		}
		if vs := CheckThread(after, afterV, now, nil); len(vs) > 0 {
			t.Fatalf("state violations: %+v", vs)
		}
	})

	t.Run("rung 1 with releaseHeld only preserves SnoozeWhenDone and SettleWhenDone", func(t *testing.T) {
		th := &Thread{
			ID:      "t2",
			Profile: "claude-a",
			Conversation: Conversation{
				Handover: &Handover{To: "claude-b", At: now, Auto: true},
				QuotaOut: &QuotaOut{Profile: "claude-a", Until: now.Add(time.Hour)},
				Held:     []HeldMsg{{ID: "held-2", Text: "go on", At: now}},
			},
		}
		v := &View{User: Owner, Entity: "t2"}
		SnoozeWhenDone(v, at(2))
		SettleWhenDone(th, ByOwner, at(2))

		after, afterV, res, err := Reduce(th, v, Input{
			Source: Observer(ObsProcess),
			Kind:   KindHandoverDone,
			Thread: "t2",
			Args: HandoverDoneArgs{
				Profile:    "claude-b",
				Model:      "m",
				SessionID:  "s1",
				HostNotice: "Automatic fallback moved this thread.",
				Data:       map[string]any{"from": "claude-a", "to": "claude-b", "rung": "resume", "auto": true},
			},
		}, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Effects) != 1 || res.Effects[0].AsSend().MessageID != "held-2" {
			t.Fatalf("effects = %+v", res.Effects)
		}
		if after.Starting == nil || after.Settle.At != nil {
			t.Fatalf("expected Starting set and not settled: starting=%v settle=%v", after.Starting, after.Settle.At)
		}
		if until, _ := SnoozeOf(afterV); until == nil {
			t.Fatal("SnoozeWhenDone woke prematurely on Rung 1 releaseHeld")
		}
		if len(after.Feed.Queue) != 1 || after.Feed.Queue[0].Urgency != Next {
			t.Fatalf("expected HostNotice at Next, got %+v", after.Feed.Queue)
		}
	})
}

// Decision 0046 §5: QuotaResetUntil returns max(QuotaReset(Failure), QuotaOut.Until).
func TestQuotaResetUntil(t *testing.T) {
	t.Parallel()
	now := at(10)
	fail5m := &Failure{Class: ClassQuota, Message: "Individual quota reached. Resets in 5m.", At: now}
	t30 := now.Add(30 * time.Minute)
	t2 := now.Add(2 * time.Minute)

	// Failure only (5m)
	th1 := &Thread{Profile: "a", Conversation: Conversation{Failure: fail5m}}
	if got := QuotaResetUntil(th1); got == nil || !got.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("failure only: %v", got)
	}
	// QuotaOut later than Failure (30m > 5m)
	th2 := &Thread{Profile: "a", Conversation: Conversation{Failure: fail5m, QuotaOut: &QuotaOut{Profile: "a", Until: t30}}}
	if got := QuotaResetUntil(th2); got == nil || !got.Equal(t30) {
		t.Fatalf("quotaOut later: %v", got)
	}
	// holdSend cleared Failure, kept QuotaOut.Until (30m)
	th3 := &Thread{Profile: "a", Conversation: Conversation{QuotaOut: &QuotaOut{Profile: "a", Until: t30}}}
	if got := QuotaResetUntil(th3); got == nil || !got.Equal(t30) {
		t.Fatalf("holdSend quotaOut only: %v", got)
	}
	// QuotaOut earlier than Failure (2m < 5m)
	th4 := &Thread{Profile: "a", Conversation: Conversation{Failure: fail5m, QuotaOut: &QuotaOut{Profile: "a", Until: t2}}}
	if got := QuotaResetUntil(th4); got == nil || !got.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("failure later: %v", got)
	}
	// Reset nil
	th5 := &Thread{Profile: "a", Conversation: Conversation{Failure: &Failure{Class: ClassQuota, Message: "Individual quota reached.", At: now}}}
	if got := QuotaResetUntil(th5); got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
}
