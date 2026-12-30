package core

import (
	"strings"
	"testing"
	"time"
)

// V0.quiet-turns: the watch's bounds, the line the agent gets with the turn,
// and its end.
func TestQuietWatch(t *testing.T) {
	t0 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t_a", Title: "Bench", ActivityAt: t0}
	v := &View{User: Owner, Entity: "t_a", SeenAt: t0}
	arm := func(w When) error {
		nt, nv, _, err := Reduce(th, v, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_1", When: w, Then: "notify", Note: "measure"}}, t0)
		if err == nil {
			*th, *v = *nt, *nv
		}
		return err
	}
	for _, w := range []When{{For: CalmQuiet, Minutes: 11}, {For: CalmQuiet, Minutes: -1}, {For: CalmStart, Minutes: 5}, {Ms: 90_000, Minutes: 5}} {
		w.Kind = WhenHostIdle
		if arm(w) == nil {
			t.Fatalf("%+v is refused", w)
		}
	}
	if err := arm(When{Kind: WhenHostIdle, For: CalmQuiet}); err != nil {
		t.Fatal(err)
	}
	if w := HostIdleWaits(th); len(w) != 1 || w[0].Minutes != QuietMinutesDefault {
		t.Fatalf("waits %+v", w)
	}
	until := t0.Add(6 * time.Minute)
	step(t, th, v, Input{Source: Observer(ObsHost), Kind: KindHostCalm, Args: HostCalmFact{At: t0.Add(time.Minute), For: 30_000, Kind: CalmQuiet, Until: &until}}, t0.Add(time.Minute))
	if !th.Quiet.Open() || !strings.Contains(feedText(th), `watch {remove: "w_1"}`) {
		t.Fatalf("turn %+v, told %q", th.Quiet, feedText(th))
	}
	step(t, th, v, Input{Source: Observer(ObsHost), Kind: KindQuietEnd, Args: QuietEndArgs{Report: "The computer stayed calm.", Tell: true}}, until)
	if th.Quiet.Open() || th.Quiet.Report == "" || !strings.Contains(feedText(th), "Your quiet turn is over") {
		t.Fatalf("end %+v, told %q", th.Quiet, feedText(th))
	}
}

// V0.quiet-turns: a quiet asked for again soon after a disturbed one keeps the
// place that one had, twice in a row at most.
func TestDisturbedQuietKeepsItsPlace(t *testing.T) {
	t0 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t_a", Title: "Bench", ActivityAt: t0}
	v := &View{User: Owner, Entity: "t_a", SeenAt: t0}
	now := t0
	turn := func(disturbed bool, pause time.Duration) time.Time {
		t.Helper()
		now = now.Add(pause)
		step(t, th, v, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_" + now.Format("1504"), When: When{Kind: WhenHostIdle, For: CalmQuiet}, Then: "notify", Note: "measure"}}, now)
		since := HostIdleWaits(th)[0].Since
		now = now.Add(time.Minute)
		until := now.Add(5 * time.Minute)
		step(t, th, v, Input{Source: Observer(ObsHost), Kind: KindHostCalm, Args: HostCalmFact{At: now, For: 30_000, Kind: CalmQuiet, Until: &until}}, now)
		if !th.Quiet.Open() || !th.Quiet.Since.Equal(since) {
			t.Fatalf("turn %+v, waited since %s", th.Quiet, since)
		}
		now = until
		step(t, th, v, Input{Source: Observer(ObsHost), Kind: KindQuietEnd, Args: QuietEndArgs{Report: "r", Disturbed: disturbed}}, now)
		return since
	}
	for i, c := range []struct {
		disturbed bool
		pause     time.Duration
		keeps     bool
	}{
		{true, 0, true}, // the first: its own time
		{true, 5 * time.Minute, true},
		{true, 5 * time.Minute, true},
		{true, 5 * time.Minute, false}, // a third repeat begins anew
	} {
		if got := turn(c.disturbed, c.pause).Equal(t0); got != c.keeps {
			t.Fatalf("turn %d keeps its place: %t, want %t", i, got, c.keeps)
		}
	}
	// a calm turn, and a disturbed one long ago, give no place.
	at := turn(false, time.Hour)
	if !at.Equal(now.Add(-6 * time.Minute)) {
		t.Fatalf("asked an hour later, it waits since %s", at)
	}
	if at := turn(true, 5*time.Minute); !at.Equal(now.Add(-6 * time.Minute)) {
		t.Fatalf("after a calm turn it waits since %s", at)
	}
}
