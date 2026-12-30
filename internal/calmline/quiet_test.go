package calmline

import (
	"strings"
	"testing"
	"time"
)

func quiet(need time.Duration) Entry {
	return Entry{Thread: "q", Kind: Quiet, Need: need, Calm: 30 * time.Second}
}

// V0.quiet-turns: a quiet goes before a start, until the start has waited an
// hour longer.
func TestQuietGoesFirstAndStartsDoNotStarve(t *testing.T) {
	q := Entry{Thread: "q", Kind: Quiet, Since: t0}
	es := []Entry{{Thread: "young", Kind: Start, Since: t0.Add(-59 * time.Minute)}, q, {Thread: "old", Kind: Start, Since: t0.Add(-61 * time.Minute)}}
	Order(es)
	if es[0].Thread != "old" || es[1].Thread != "q" || es[2].Thread != "young" {
		t.Fatalf("order %+v", es)
	}
}

// V0.quiet-turns: a turn begins only when the running jobs will end in time,
// and never on battery, before a job that goes first, or on a busy host.
func TestWhenATurnMayBegin(t *testing.T) {
	calmSince := t0.Add(-time.Minute)
	for name, c := range map[string]struct {
		h    Host
		j    Jobs
		calm time.Time
		want string // "" may begin
	}{
		"calm":             {calm(), Jobs{}, calmSince, ""},
		"jobs end soon":    {calm(), Jobs{Others: 2, Left: 4 * time.Minute, Known: true}, time.Time{}, ""},
		"jobs run long":    {calm(), Jobs{Others: 1, Left: 9 * time.Minute, Known: true}, time.Time{}, "9 min more"},
		"no telling":       {calm(), Jobs{Others: 1}, time.Time{}, "cannot tell"},
		"busy with no job": {Host{Plugged: true, Busy: "60 % of the CPU is busy"}, Jobs{}, time.Time{}, "60 %"},
		"on battery":       {Host{}, Jobs{}, calmSince, "battery"},
		"a deploy waits":   {calm(), Jobs{First: true}, calmSince, "goes first"},
	} {
		var q Turns
		if got := q.Waits(quiet(5*time.Minute), c.h, c.j, c.calm, t0); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// V0.quiet-turns: a computer that does not become calm is let go, and left
// alone for a while.
func TestClearingGivesUp(t *testing.T) {
	var q Turns
	e := quiet(5 * time.Minute)
	q.Begin(e, t0)
	if q.Ready(e, Jobs{Others: 1}, t0, t0.Add(time.Minute)) || q.Ready(e, Jobs{}, t0.Add(50*time.Second), t0.Add(time.Minute)) {
		t.Fatal("ready while a job runs, or before the spell")
	}
	if q.GaveUp(t0.Add(ClearMax - time.Second)) {
		t.Fatal("gave up early")
	}
	at := t0.Add(ClearMax)
	if !q.GaveUp(at) || q.Phase != None {
		t.Fatalf("still clears after its time: %+v", q)
	}
	if q.Waits(e, calm(), Jobs{}, t0, at.Add(ClearRest-time.Second)) == "" {
		t.Fatal("tried again at once")
	}
	if w := q.Waits(e, calm(), Jobs{}, t0, at.Add(ClearRest)); w != "" {
		t.Fatalf("never tries again: %q", w)
	}
}

// V0.quiet-turns: whatever asks for quiet, and however often, jobs are never
// held for more than HoldMax of any hour.
func TestHoldsAreAShareOfTheHour(t *testing.T) {
	for _, need := range []time.Duration{time.Minute, 4 * time.Minute, QuietDefault, QuietMax} {
		var q Turns
		e := quiet(need)
		const step = 10 * time.Second
		const n = 4 * 360
		var held [n]bool
		turns := 0
		for i := range n {
			now := t0.Add(time.Duration(i) * step)
			switch q.Phase {
			case None:
				if q.Waits(e, calm(), Jobs{Others: 1, Left: 0, Known: true}, now, now) == "" {
					q.Begin(e, now)
				}
			case Clear: // the worst case: calm comes just before it gives up
				if now.Add(step).Before(q.Until) {
					break
				}
				q.Give(need, now)
				turns++
			case On:
				if !now.Before(q.Until) {
					q.End(now)
				}
			}
			held[i] = q.Phase != None
		}
		most := 0
		for i := range n - 360 {
			k := 0
			for _, h := range held[i : i+360] {
				if h {
					k++
				}
			}
			most = max(most, k)
		}
		// a look comes every 10 s, so each turn may run over by one.
		if got := time.Duration(most) * step; got > HoldMax+time.Duration(turns)*step {
			t.Errorf("need %s: held %s of an hour", need, got)
		}
		if turns < 4 {
			t.Errorf("need %s: only %d turns in 4 h", need, turns)
		}
	}
}
