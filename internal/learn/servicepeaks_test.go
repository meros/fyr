package learn

import (
	"testing"
	"time"
)

// V0.services-not-jobs: a service's reservation is the higher of what it
// holds and its peak halved every 48 h; a kept table reads back the same.
func TestServicePeakDecaysByHalfEvery48h(t *testing.T) {
	t0 := time.Date(2026, 11, 17, 14, 0, 0, 0, time.UTC)
	var p ServicePeaks
	if got := p.Learn("compose x", 4<<30, t0); got != 4<<30 || !p.Dirty() {
		t.Fatalf("first %d dirty %t", got, p.Dirty())
	}
	raw := p.Marshal()
	if p.Dirty() {
		t.Fatal("still dirty after Marshal")
	}
	var q ServicePeaks
	q.Load(string(raw))
	if got := q.Learn("compose x", 1<<30, t0.Add(48*time.Hour)); got != 2<<30 {
		t.Fatalf("after 48 h %d, want %d", got, 2<<30)
	}
	if got := q.Learn("compose x", 3<<30, t0.Add(48*time.Hour)); got != 3<<30 {
		t.Fatalf("a higher hold %d", got)
	}
}
