package slots

import (
	"slices"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// orderPool is a pool whose one slot is taken by "holder" and that orders its
// queue itself.
func orderPool(walls map[string]time.Duration, ranks map[string]int, groups map[string]string) (*Pool, *time.Time) {
	now := time.Unix(100000, 0)
	p := New(1)
	p.Now = func() time.Time { return now }
	p.Wall = func(h resource.Holder) time.Duration { return walls[h.Owner] }
	p.Rank = func(o string) int { return ranks[o] }
	p.Group = func(o string) string { return groups[o] }
	p.Acquire("holder", resource.Test)
	return p, &now
}

func wantOrder(t *testing.T, p *Pool, want ...string) {
	t.Helper()
	p.Fill()
	if got := waiting(p); !slices.Equal(got, want) {
		t.Fatalf("queue %v, want %v", got, want)
	}
}

func TestOrderAShortJobGoesAheadAndTheLongOneCatchesUp(t *testing.T) {
	p, now := orderPool(map[string]time.Duration{"suite": 10 * time.Minute, "check": 20 * time.Second, "late": 20 * time.Second}, nil, nil)
	p.Acquire("suite", resource.Test)
	*now = now.Add(time.Minute)
	p.Acquire("check", resource.Test)
	*now = now.Add(10 * time.Second)
	wantOrder(t, p, "check", "suite")
	// The suite has waited RankAfter: nothing newer goes ahead of it.
	*now = now.Add(RankAfter)
	p.Unqueue("check")
	p.Acquire("late", resource.Test)
	*now = now.Add(5 * time.Minute)
	wantOrder(t, p, "suite", "late")
}

func TestOrderSharesTheHostBetweenProjects(t *testing.T) {
	groups := map[string]string{"holder": "big", "big2": "big", "small": "small"}
	walls := map[string]time.Duration{"big2": time.Minute, "small": time.Minute}
	p, now := orderPool(walls, nil, groups)
	p.Acquire("big2", resource.Test)
	*now = now.Add(20 * time.Second)
	p.Acquire("small", resource.Test)
	*now = now.Add(20 * time.Second)
	wantOrder(t, p, "small", "big2") // big already runs one
}

func TestOrderKeepsProjectPriority(t *testing.T) {
	ranks := map[string]int{"hi": 1, "lo": -1}
	walls := map[string]time.Duration{"hi": 10 * time.Minute, "lo": time.Second, "n": time.Second}
	p, now := orderPool(walls, ranks, nil)
	p.Acquire("lo", resource.Test)
	*now = now.Add(2 * time.Hour)
	p.Acquire("n", resource.Test)
	*now = now.Add(time.Second)
	p.Acquire("hi", resource.Test)
	wantOrder(t, p, "hi", "lo", "n") // low waited long: level with normal, never with high
	*now = now.Add(RankAfter)
	p.Acquire("n2", resource.Test)
	wantOrder(t, p, "n", "hi", "lo", "n2") // normal waited long: level with high
}

func TestOrderTheOwnersOrderStands(t *testing.T) {
	ranks := map[string]int{"hi": 1, "hi2": 1}
	walls := map[string]time.Duration{"long": 10 * time.Minute, "short": time.Second, "new": time.Second, "hi": time.Second, "hi2": time.Second}
	p, now := orderPool(walls, ranks, nil)
	for _, o := range []string{"hi", "long", "short"} {
		p.Acquire(o, resource.Test)
	}
	*now = now.Add(time.Second)
	p.Reorder([]string{"long"}) // Run now: ahead of the high one that waits
	*now = now.Add(time.Minute)
	p.Acquire("new", resource.Test)
	wantOrder(t, p, "long", "hi", "short", "new")
	p.Acquire("hi2", resource.Test) // later and higher than what the owner ordered
	*now = now.Add(time.Second)
	wantOrder(t, p, "hi2", "long", "hi", "short", "new")
	p.Reorder([]string{"new"})
	if got := waiting(p); got[0] != "new" || got[1] != "long" {
		t.Fatalf("the newest order goes first and the earlier one stays: %v", got)
	}
}

func TestOrderTheGrantDropsTheOwnersPin(t *testing.T) {
	p, _ := orderPool(nil, nil, nil)
	p.Acquire("a", resource.Test)
	p.Acquire("b", resource.Test)
	p.Reorder([]string{"b"})
	p.Release("holder")
	if h, ok := p.Holding("b"); !ok || h.Pin != 0 || h.PinAt != 0 {
		t.Fatalf("b's hold %+v %v", h, ok)
	}
}
