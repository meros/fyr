package calmline

import (
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

func calm() Host { return Host{CalmSince: t0.Add(-time.Hour), Plugged: true} }

// V0.calm-line: the longest wait goes first, and only one is woken.
func TestLongestWaitFirst(t *testing.T) {
	es := []Entry{{Thread: "b", Kind: Start, Since: t0.Add(-time.Minute)}, {Thread: "a", Since: t0.Add(-time.Hour)}}
	Order(es)
	i, why := Pick(es, calm(), nil, t0)
	if i != 0 || es[0].Thread != "a" || why[0] != "" || why[1] == "" {
		t.Fatalf("picked %d of %+v, why %q", i, es, why)
	}
}

// V0.calm-line: on battery a start waits and holds nobody behind it; one that
// allows battery, and a watch without `for`, go.
func TestBatteryHoldsOnlyItsOwn(t *testing.T) {
	h := calm()
	h.Plugged = false
	es := []Entry{{Thread: "a", Kind: Start}, {Thread: "b", Kind: Start, OnBattery: true}, {Thread: "c"}}
	i, why := Pick(es, h, nil, t0)
	if i != 1 || !strings.Contains(why[0], "battery") {
		t.Fatalf("picked %d, why %q", i, why)
	}
	if i, _ := Pick(es[2:], h, nil, t0); i != 0 {
		t.Fatal("a watch without for waited for the charger")
	}
}

// V0.calm-line: the starts share one limit; a watch without `for` is not one.
func TestStartsShareOneLimit(t *testing.T) {
	h := calm()
	h.Starts = MaxStarts
	es := []Entry{{Thread: "a", Kind: Start}, {Thread: "b"}}
	i, why := Pick(es, h, nil, t0)
	if i != 1 || !strings.Contains(why[0], "2 of 2 threads") {
		t.Fatalf("picked %d, why %q", i, why)
	}
	h.Starts--
	if i, _ := Pick(es, h, nil, t0); i != 0 {
		t.Fatalf("a free start was not used: %d", i)
	}
}

// V0.calm-line: nobody is woken on a busy host, before its spell, or right
// after another.
func TestSpellAndGap(t *testing.T) {
	es := []Entry{{Thread: "a", Kind: Start, Calm: 90 * time.Second}}
	h := calm()
	h.CalmSince, h.Busy = time.Time{}, "a heavy job runs"
	if i, why := Pick(es, h, nil, t0); i != -1 || !strings.Contains(why[0], "a heavy job runs") {
		t.Fatalf("busy: %d %q", i, why)
	}
	h.CalmSince = t0.Add(-89 * time.Second)
	if i, _ := Pick(es, h, nil, t0); i != -1 {
		t.Fatal("woken before its spell")
	}
	h.CalmSince = t0.Add(-90 * time.Second)
	if i, _ := Pick(es, h, nil, t0); i != 0 {
		t.Fatal("not woken after its spell")
	}
	h.LastWake = t0.Add(-Gap + time.Second)
	if i, _ := Pick(es, h, nil, t0); i != -1 {
		t.Fatal("woken within the gap")
	}
}
