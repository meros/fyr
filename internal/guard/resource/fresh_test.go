package resource

import (
	"testing"
	"time"
)

// V0.trigger-confirmed: a trigger counts as a critical stall at once when
// memory is not roomy, and on a roomy host only when avg10 shows a stall too.
func TestATriggerOnARoomyHostNeedsAvg10(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 21, 17, 18, 0, time.UTC)
	unit := 80.0
	for _, c := range []struct {
		name     string
		headroom float64
		change   func(*Signals)
		want     bool
	}{
		{"a build's file reads, 63 % free", 0.63, nil, false},
		{"at the roomy edge", RoomyShare, nil, false},
		{"20 Nov: 64 % free, avg10 elevated", 0.64, func(s *Signals) { s.AgentsStall = StallElevated }, true},
		{"the host's avg10 elevated", 0.64, func(s *Signals) { s.Stall = StallElevated }, true},
		{"the agents' stall unread", 0.64, func(s *Signals) { s.AgentsStall = "" }, true},
		{"not roomy", 0.49, nil, true},
		{"roomy, but the swap is full", 0.63, func(s *Signals) { s.SwapFull = true }, true},
		{"roomy, but near oomd's limit", 0.63, func(s *Signals) { s.UnitStall, s.OomdLimit = &unit, 85 }, true},
	} {
		s := Signals{Provider: "cgroups", Headroom: &c.headroom, Stall: StallOK, AgentsStall: StallOK}
		if c.change != nil {
			c.change(&s)
		}
		got := s.Fresh(t0, t0.Add(time.Second))
		if crit, _ := got.Critical(); crit != c.want || got.Triggered != c.want {
			t.Errorf("%s: critical=%v triggered=%v, want %v", c.name, crit, got.Triggered, c.want)
		}
		if late := s.Fresh(t0, t0.Add(TriggerFresh)); late.Triggered {
			t.Errorf("%s: still triggered after TriggerFresh", c.name)
		}
	}
}

// A trigger that is no stall yet counts as soon as avg10 confirms it, on a
// later read within TriggerFresh.
func TestAStallThatGoesOnIsCaughtWithinTriggerFresh(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 21, 17, 18, 0, time.UTC)
	h := 0.7
	s := Signals{Provider: "cgroups", Headroom: &h, Stall: StallOK, AgentsStall: StallOK}
	if s.Fresh(t0, t0).Triggered {
		t.Fatal("critical at the trigger, before avg10 shows a stall")
	}
	s.AgentsStall = StallElevated // the guard's next tick, 10 s later
	if got := s.Fresh(t0, t0.Add(10*time.Second)); got.AgentsStall != StallCritical {
		t.Fatalf("10 s later with avg10 elevated: %+v", got)
	}
}
