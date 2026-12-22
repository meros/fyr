package leftovers

import (
	"testing"
	"time"
)

// V0.persist-runtime-state: when a leftover was first seen and since when a
// thread is idle survive a restart, so a restart does not start the grace
// and the idle limit again.
func TestLeftoverTimersSurviveRestart(t *testing.T) {
	t.Parallel()
	now := time.Now()
	db := kv{}
	l := &Leftovers{KV: db, Now: func() time.Time { return now }}
	l.loadLocked()
	l.seen = map[string]time.Time{"cg/1": now.Add(-10 * time.Minute)}
	l.idleSince = map[string]time.Time{"t_a": now.Add(-5 * time.Minute), "t_old": now.Add(-leftoverTimerTTL - time.Minute)}
	l.saveTimersLocked()

	l2 := &Leftovers{KV: db, Now: func() time.Time { return now }}
	l2.loadLocked()
	if !l2.seen["cg/1"].Equal(now.Add(-10*time.Minute)) || !l2.idleSince["t_a"].Equal(now.Add(-5*time.Minute)) {
		t.Fatalf("after restart: seen %v idle %v", l2.seen, l2.idleSince)
	}
	if _, ok := l2.idleSince["t_old"]; ok {
		t.Fatal("a stamp older than a day came back")
	}
}
