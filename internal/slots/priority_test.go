// V0.project-priority: a new waiter goes ahead of the waiters of a lower
// project priority, never ahead of an equal or higher one, a priority wait,
// or a waiter that has waited RankAfter; the queued keep their order.
// V0.guard-priority: high goes ahead of low however long low waited.
package slots

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

func waiting(p *Pool) []string {
	var out []string
	for _, h := range p.Snapshot().Waiting {
		out = append(out, h.Owner)
	}
	return out
}

func TestVProjectPriorityPlacesNewWaiters(t *testing.T) {
	now := time.Unix(1000, 0)
	p := New(1)
	p.Now = func() time.Time { return now }
	ranks := map[string]int{"hi1": 1, "hi2": 1, "lo1": -1, "lo2": -1}
	p.Rank = func(o string) int { return ranks[o] }
	p.Acquire("holder", resource.Test)
	for _, o := range []string{"lo1", "n1", "hi1", "lo2", "n2", "hi2"} {
		p.Acquire(o, resource.Test)
	}
	if got, want := waiting(p), []string{"hi1", "hi2", "n1", "n2", "lo1", "lo2"}; !slices.Equal(got, want) {
		t.Fatalf("queue %v, want %v", got, want)
	}
	// The ahead count names the real place.
	if _, ahead := p.Acquire("n2", resource.Test); ahead != 3 {
		t.Fatalf("n2 ahead %d", ahead)
	}
}

func TestVProjectPriorityKeepsTheOwnersOrderAndPriorityWaits(t *testing.T) {
	now := time.Unix(1000, 0)
	p := New(1)
	p.Now = func() time.Time { return now }
	ranks := map[string]int{"hi": 1, "lo": -1}
	p.Rank = func(o string) int { return ranks[o] }
	p.Acquire("holder", resource.Test)
	p.Acquire("lo", resource.Test)
	p.Acquire("n", resource.Test)
	// The owner puts lo first (V0.137); it keeps its place ahead of n. A
	// later high one goes ahead of both, behind the deploy's priority wait;
	// a later normal one goes after n, the last waiter of its rank.
	p.Reorder([]string{"lo", "n"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Wait(ctx, "self-deploy", resource.Test)
	for len(waiting(p)) < 3 {
		time.Sleep(time.Millisecond)
	}
	p.Acquire("hi", resource.Test)
	p.Acquire("n2", resource.Test)
	if got, want := waiting(p), []string{"self-deploy", "hi", "lo", "n", "n2"}; !slices.Equal(got, want) {
		t.Fatalf("queue %v, want %v", got, want)
	}
}

func TestVProjectPriorityStarvesNoOne(t *testing.T) {
	now := time.Unix(1000, 0)
	p := New(1)
	p.Now = func() time.Time { return now }
	ranks := map[string]int{"hi1": 1, "hi2": 1, "lo": -1, "lo2": -1}
	p.Rank = func(o string) int { return ranks[o] }
	p.Acquire("holder", resource.Test)
	p.Acquire("lo", resource.Test)
	p.Acquire("n1", resource.Test)
	p.Acquire("hi1", resource.Test)
	now = now.Add(RankAfter)
	// Normal against low and high against normal keep RankAfter: n2 waits
	// behind lo, hi2 behind n1, both older than RankAfter.
	p.Acquire("n2", resource.Test)
	p.Acquire("hi2", resource.Test)
	if got, want := waiting(p), []string{"hi1", "n1", "hi2", "lo", "n2"}; !slices.Equal(got, want) {
		t.Fatalf("queue %v, want %v", got, want)
	}
	// A low job runs when no high or normal one waits ahead of it.
	p.Acquire("lo2", resource.Test)
	if got := waiting(p); got[len(got)-1] != "lo2" {
		t.Fatalf("queue %v", got)
	}
}

// V0.guard-priority: a new high waiter goes ahead of every low waiter however
// long they waited (a busy day queued a dozen low jobs for over an hour, and
// each new high job went behind all of them), and behind a priority wait and
// the high ones before it. Where an old normal waiter stands behind a low
// one, the high one goes ahead of both.
func TestGuardPriorityHighGoesAheadOfLowAlways(t *testing.T) {
	now := time.Unix(1000, 0)
	p := New(1)
	p.Now = func() time.Time { return now }
	ranks := map[string]int{"hi1": 1, "hi2": 1, "lo1": -1, "lo2": -1, "lo3": -1}
	p.Rank = func(o string) int { return ranks[o] }
	p.Acquire("holder", resource.Test)
	for _, o := range []string{"lo1", "lo2", "hi1"} {
		p.Acquire(o, resource.Test)
	}
	now = now.Add(2 * time.Hour)
	p.Acquire("n", resource.Test) // behind the low ones: they waited RankAfter
	p.Acquire("lo3", resource.Test)
	p.Acquire("hi2", resource.Test)
	if got, want := waiting(p), []string{"hi1", "hi2", "lo1", "lo2", "n", "lo3"}; !slices.Equal(got, want) {
		t.Fatalf("queue %v, want %v", got, want)
	}
}

// V0.guard-priority: a low job does not backfill past a high head, even under
// the cap; an instant one still does, and a normal one as before.
func TestGuardPriorityLowNeverPassesAHighHead(t *testing.T) {
	now := time.Unix(1000, 0)
	p := New(2)
	p.Now = func() time.Time { return now }
	ranks := map[string]int{"hi": 1, "lo": -1, "instant-lo": -1}
	p.Rank = func(o string) int { return ranks[o] }
	p.Admit = func(head resource.Holder, held []resource.Holder) (bool, string, string) {
		return len(held) == 0, "no room", resource.ResMem
	}
	p.Backfill = func(_, _ resource.Holder, _ []resource.Holder) bool { return true }
	p.Instant = func(c resource.Holder) bool { return c.Owner == "instant-lo" }
	p.Acquire("holder", resource.Test)
	if held, _ := p.Acquire("hi", resource.Test); held {
		t.Fatal("setup: hi was admitted")
	}
	if held, _ := p.Acquire("lo", resource.Test); held {
		t.Fatal("a low job backfilled past a high head")
	}
	if held, _ := p.Acquire("instant-lo", resource.Test); !held {
		t.Fatal("an instant job waited behind the high head")
	}
	if held, _ := p.Acquire("n", resource.Test); !held {
		t.Fatal("a normal job no longer backfills under the cap")
	}
}

func TestVProjectPriorityWithoutRankIsFirstComeFirstServed(t *testing.T) {
	p := New(1)
	for _, o := range []string{"holder", "a", "b", "c"} {
		p.Acquire(o, resource.Test)
	}
	if got := waiting(p); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("queue %v", got)
	}
}
