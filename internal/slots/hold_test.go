package slots

import (
	"sync/atomic"
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.sleep-hold: while the pool's Hold says why, no new job starts, not even
// on an empty pool; Fill after the hold grants the queue in its order.
func TestHoldKeepsTheQueue(t *testing.T) {
	p := New(2)
	var why atomic.Pointer[string]
	w := "the computer wakes up"
	why.Store(&w)
	p.Hold = func(resource.Holder) string { return *why.Load() }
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

// V0.quiet-turns: a held head does not hold a job behind it that may start,
// new or already waiting; the held ones keep their order.
func TestHoldOfSomeLetsTheOthersPass(t *testing.T) {
	p := New(2)
	on := true
	p.Hold = func(h resource.Holder) string {
		if on && h.Owner != "t_mine" && h.Owner != "t_owner" {
			return "t_mine has the quiet"
		}
		return ""
	}
	var granted []string
	p.OnGrant = func(owner, _ string) { granted = append(granted, owner) }
	for _, th := range []string{"t_a", "t_b"} {
		if held, _ := p.Acquire(th, "test"); held {
			t.Fatalf("%s started in the quiet", th)
		}
	}
	if held, _ := p.Acquire("t_mine", "test"); !held {
		t.Fatal("the thread that has the quiet was held")
	}
	if held, _ := p.Acquire("t_owner", "test"); !held {
		t.Fatal("a job the hold lets pass was held")
	}
	if got := p.Snapshot().Why; got != "t_mine has the quiet" {
		t.Fatalf("why %q", got)
	}
	p.Release("t_mine")
	p.Release("t_owner")
	on = false
	p.Fill()
	if len(granted) != 2 || granted[0] != "t_a" || granted[1] != "t_b" {
		t.Fatalf("granted %v after the quiet, want t_a then t_b", granted)
	}
}
