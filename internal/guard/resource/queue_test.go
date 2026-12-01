package resource

import (
	"testing"
	"time"
)

var q0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func places(q []QueueEntry) []string {
	out := []string{}
	for _, e := range q {
		out = append(out, e.Thread)
	}
	return out
}

func TestMergeQueueKeepsEachListsOrderAndInterleavesByRankThenArrival(t *testing.T) {
	pool := []QueueEntry{
		{Thread: "p1", State: QueueQueued, Since: q0.Add(3 * time.Second)},
		{Thread: "p2", State: QueueQueued, Since: q0.Add(1 * time.Second)}, // the owner's order put it second
	}
	gate := []QueueEntry{
		{Thread: "g1", State: QueueHeld, Since: q0.Add(2 * time.Second), Rank: 1},
		{Thread: "g2", State: QueueHeld, Since: q0.Add(4 * time.Second)},
	}
	got := MergeQueue(pool, gate)
	want := []string{"g1", "p1", "p2", "g2"}
	if p := places(got); len(p) != 4 || p[0] != want[0] || p[1] != want[1] || p[2] != want[2] || p[3] != want[3] {
		t.Fatalf("order %v, want %v", p, want)
	}
	for i, e := range got {
		if e.Place != i+1 {
			t.Fatalf("%s place %d", e.Thread, e.Place)
		}
	}
}

func TestMergeQueueRunNowAndFyrsOwnTestsGoFirst(t *testing.T) {
	pool := []QueueEntry{
		{Thread: "deploy", State: QueueQueued, Priority: true, Since: q0.Add(9 * time.Second)},
		{Thread: "p1", State: QueueQueued, Since: q0, Rank: 1},
	}
	gate := []QueueEntry{
		{Thread: "g1", State: QueueTurn, Since: q0.Add(5 * time.Second), Front: true, FrontSeq: 1},
		{Thread: "g2", State: QueueTurn, Since: q0.Add(6 * time.Second), Front: true, FrontSeq: 2},
	}
	// g2 was pressed last, so it goes first of the two; the gate's own order already says so.
	gate[0], gate[1] = gate[1], gate[0]
	if p := places(MergeQueue(pool, gate)); p[0] != "deploy" || p[1] != "g2" || p[2] != "g1" || p[3] != "p1" {
		t.Fatalf("order %v", p)
	}
}

func TestEstimateWaitsLanesAndUnknowns(t *testing.T) {
	walls := map[string]float64{"make test": 120, "go vet": 30}
	wall := func(c string) float64 { return walls[c] }
	q := []QueueEntry{
		{Thread: "r", State: QueueRunning, Class: "make test", Since: q0.Add(-60 * time.Second)},
		{Thread: "a", State: QueueQueued, Class: "go vet", Place: 1},
		{Thread: "b", State: QueueQueued, Class: "make test", Place: 2},
		{Thread: "c", State: QueueQueued, Class: "unknown", Place: 3},
		{Thread: "d", State: QueueQueued, Class: "go vet", Place: 4},
	}
	EstimateWaits(q, wall, 1, q0)
	if q[0].WallSec != 120 || q[0].WaitSec != 0 {
		t.Fatalf("running: %+v", q[0])
	}
	if q[1].WaitSec != 60 || q[2].WaitSec != 90 {
		t.Fatalf("a %v b %v, want 60 and 90", q[1].WaitSec, q[2].WaitSec)
	}
	if q[3].WaitSec != 0 || q[4].WaitSec != 0 {
		t.Fatalf("behind an unknown wall: %+v %+v", q[3], q[4])
	}
}

func TestEstimateWaitsNoTimeForAMemoryHold(t *testing.T) {
	q := []QueueEntry{
		{Thread: "h", State: QueueHeld, Class: "go vet", Place: 1},
		{Thread: "t", State: QueueTurn, Class: "go vet", Place: 2},
	}
	EstimateWaits(q, func(string) float64 { return 30 }, 1, q0)
	if q[0].WaitSec != 0 || q[1].WaitSec != 0 || q[0].WallSec != 30 {
		t.Fatalf("%+v", q)
	}
}

func TestQueueStateWaiting(t *testing.T) {
	for st, w := range map[QueueState]bool{QueueQueued: true, QueueHeld: true, QueueTurn: true, QueueKilled: true, QueueRunning: false, QueuePaused: false, QueueUnadmitted: false} {
		if st.Waiting() != w {
			t.Fatalf("%s waiting=%t", st, st.Waiting())
		}
	}
}
