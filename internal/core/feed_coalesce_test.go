package core

import (
	"testing"
	"time"
)

// SPEC V0.cond-ok-quiet: a coalesced condition notice takes the urgency of
// its last state, so one that ends ok rides along and never starts a turn.
func TestCondNoticeLastStateDecidesUrgency(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cond := func(state string, u Urgency) Notice {
		return Notice{About: "change:c1", Key: "cond:c1:mergeable", Subject: "Merge conflicts on PR #7", States: []string{state}, Urgency: u, Budget: true, At: now}
	}
	var f Feed
	f.Enqueue(cond("conflicting", Wake))
	f.Enqueue(cond("resolved", Next))
	if f.wakes(now) {
		t.Fatalf("conflicting → resolved wakes: %+v", f.Queue)
	}
	if len(f.Queue) != 1 || f.Queue[0].What != "Merge conflicts on PR #7: conflicting → resolved." {
		t.Fatalf("line dropped or wrong: %+v", f.Queue)
	}

	var g Feed
	g.Enqueue(Notice{About: "change:c1", Key: "cond:c1:ci", Subject: "CI on PR #7", States: []string{"passed"}, Urgency: Next, Budget: true, At: now})
	g.Enqueue(Notice{About: "change:c1", Key: "cond:c1:ci", Subject: "CI on PR #7", States: []string{"failed"}, Urgency: Wake, Budget: true, At: now})
	if !g.wakes(now) {
		t.Fatalf("passed → failed does not wake: %+v", g.Queue)
	}

	// Not a condition: a higher urgency still wins.
	var h Feed
	h.Enqueue(Notice{About: "thread", Key: "k", What: "a", Urgency: Wake, At: now})
	h.Enqueue(Notice{About: "thread", Key: "k", What: "b", Urgency: Next, At: now})
	if !h.wakes(now) {
		t.Fatalf("a plain notice lost its wake: %+v", h.Queue)
	}
}
