package slots

import (
	"sync/atomic"
	"testing"
)

// V0.sleep-hold: while the pool's Hold says why, no new job starts, not even
// on an empty pool; Fill after the hold grants the queue in its order.
func TestHoldKeepsTheQueue(t *testing.T) {
	p := New(2)
	var why atomic.Pointer[string]
	w := "the computer wakes up"
	why.Store(&w)
	p.Hold = func() string { return *why.Load() }
	if held, ahead := p.Acquire("t_a", "test"); held || ahead != 0 {
		t.Fatalf("acquire during the hold: held=%t ahead=%d", held, ahead)
	}
	if p.TryAcquire("t_b", "lint") {
		t.Fatal("try-acquire during the hold")
	}
	if held, _ := p.Acquire("t_c", "build"); held {
		t.Fatal("a second job backfilled during the hold")
	}
	if got := p.Snapshot().Why; got != w {
		t.Fatalf("why %q, want %q", got, w)
	}
	var granted []string
	p.OnGrant = func(owner, _ string) { granted = append(granted, owner) }
	none := ""
	why.Store(&none)
	p.Fill()
	if len(granted) != 2 || granted[0] != "t_a" || granted[1] != "t_c" {
		t.Fatalf("granted %v after the hold, want t_a then t_c", granted)
	}
}
