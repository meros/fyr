package sleephold

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 30, 22, 0, 0, 0, time.UTC)

func ptr(b bool) *bool { return &b }

func TestUnlockAndCalmMinuteThenOneByOne(t *testing.T) {
	var h Hold
	h.Sleep(t0)
	if !h.Holding() || h.Phase != Asleep {
		t.Fatalf("after sleep: %+v", h)
	}
	if n := h.Step(t0.Add(time.Hour), Seen{Left: 3, Calm: true}); n != 0 {
		t.Fatalf("asleep thawed %d", n)
	}
	wake := 10 * time.Hour
	h.Resume(t0.Add(wake))
	left := 3
	var thaws []time.Duration
	for at := wake; at <= wake+20*time.Minute; at += 10 * time.Second {
		s := Seen{Locked: ptr(at < wake+2*time.Minute), Calm: at >= wake+90*time.Second, Left: left}
		n := h.Step(t0.Add(at), s)
		for range n {
			thaws = append(thaws, at)
		}
		left -= n
	}
	want := []time.Duration{wake + 3*time.Minute, wake + 3*time.Minute + 20*time.Second, wake + 3*time.Minute + 40*time.Second}
	if len(thaws) != len(want) {
		t.Fatalf("thaws at %v, want %v", thaws, want)
	}
	for i := range want {
		if thaws[i] != want[i] {
			t.Fatalf("thaws at %v, want %v", thaws, want)
		}
	}
	if h.Holding() {
		t.Fatalf("hold still on after the last thaw: %+v", h)
	}
}

func TestNobodyUnlocksGoesOnAfterMaxAwake(t *testing.T) {
	var h Hold
	h.Sleep(t0)
	h.Resume(t0.Add(time.Hour))
	left := 2
	var thaws []time.Duration
	for at := time.Hour; at <= time.Hour+15*time.Minute; at += 10 * time.Second {
		n := h.Step(t0.Add(at), Seen{Locked: ptr(true), Calm: false, Left: left})
		for range n {
			thaws = append(thaws, at)
		}
		left -= n
	}
	if len(thaws) != 2 || thaws[0] != time.Hour+MaxAwake || thaws[1] != thaws[0]+ReleaseMaxGap {
		t.Fatalf("thaws %v, want one at the wake + %s and the next %s later (never calm)", thaws, MaxAwake, ReleaseMaxGap)
	}
	if h.Why != "" || h.Holding() {
		t.Fatalf("hold %+v, want off", h)
	}
}

func TestNoSessionCountsAsUnlocked(t *testing.T) {
	var h Hold
	h.Sleep(t0)
	h.Resume(t0)
	var n int
	for at := time.Duration(0); at <= 2*time.Minute && n == 0; at += 10 * time.Second {
		n = h.Step(t0.Add(at), Seen{Locked: nil, Calm: true, Left: 1})
		if n > 0 && at != CalmFor {
			t.Fatalf("thawed at %s, want %s", at, CalmFor)
		}
	}
	if n != 1 || h.Why != "unlocked" {
		t.Fatalf("n=%d hold=%+v", n, h)
	}
}

func TestLockAgainRestartsTheMinute(t *testing.T) {
	var h Hold
	h.Sleep(t0)
	h.Resume(t0)
	s := func(locked bool) Seen { return Seen{Locked: ptr(locked), Calm: true, Left: 1} }
	h.Step(t0, s(false))
	h.Step(t0.Add(50*time.Second), s(true)) // locked again before the minute
	if n := h.Step(t0.Add(70*time.Second), s(false)); n != 0 {
		t.Fatal("thawed although the session was locked again")
	}
	if n := h.Step(t0.Add(130*time.Second), s(false)); n != 1 {
		t.Fatal("no thaw a calm minute after the second unlock")
	}
}

func TestGoOnThawsAllAtOnce(t *testing.T) {
	var h Hold
	h.Sleep(t0)
	h.GoOn(t0.Add(time.Second)) // even before the wake is seen
	if n := h.Step(t0.Add(2*time.Second), Seen{Locked: ptr(true), Left: 4}); n != 4 {
		t.Fatalf("go on thawed %d of 4", n)
	}
	if h.Step(t0.Add(3*time.Second), Seen{Left: 0}); h.Holding() {
		t.Fatal("still holding after everything thawed")
	}
}

func TestSleepAgainDuringReleaseWaitsAgain(t *testing.T) {
	var h Hold
	h.Sleep(t0)
	h.Resume(t0.Add(time.Hour))
	h.GoOn(t0.Add(time.Hour))
	h.Sleep(t0.Add(2 * time.Hour))
	if h.Phase != Asleep || !h.Since.Equal(t0) {
		t.Fatalf("after a second sleep: %+v, want asleep since the first", h)
	}
	h.Resume(t0.Add(3 * time.Hour))
	if n := h.Step(t0.Add(3*time.Hour), Seen{Locked: ptr(true), Left: 2}); n != 0 {
		t.Fatal("the owner's earlier Go on outlived the new sleep")
	}
}

func TestNothingLeftWhileWakingEnds(t *testing.T) {
	var h Hold
	h.Sleep(t0)
	h.Resume(t0)
	h.Step(t0, Seen{Left: 0}) // the jobs ended (killed, or their thread)
	if h.Holding() {
		t.Fatal("holds with nothing to hold")
	}
}

// V0.sleep-hold (3): the forced step waits while memory stalls; the
// owner's Go on does not.
func TestNoThawWhileMemoryStalls(t *testing.T) {
	var h Hold
	h.Sleep(t0)
	h.Resume(t0)
	short := Seen{Locked: ptr(true), MemShort: true, Left: 2}
	for at := time.Duration(0); at <= MaxAwake+5*time.Minute; at += 10 * time.Second {
		if n := h.Step(t0.Add(at), short); n != 0 {
			t.Fatalf("thawed at %s while memory stalls", at)
		}
	}
	short.MemShort = false
	if n := h.Step(t0.Add(MaxAwake+6*time.Minute), short); n != 1 {
		t.Fatal("no thaw once the stall ended")
	}
	h.GoOn(t0.Add(MaxAwake + 7*time.Minute))
	if n := h.Step(t0.Add(MaxAwake+7*time.Minute), Seen{MemShort: true, Left: 1}); n != 1 {
		t.Fatal("the owner's Go on waited for memory")
	}
}
