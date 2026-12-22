package slots

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.short-class: a short job passes a head that has waited past the backfill
// cap and is no pass of it, but a low one never passes a high head.
func TestShortClassBackfillsPastTheCap(t *testing.T) {
	now := time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC)
	p := New(2)
	p.Now = func() time.Time { return now }
	p.Admit = func(_ resource.Holder, held []resource.Holder) (bool, string, string) {
		return len(held) == 0, "full", resource.ResCPU
	}
	p.Backfill = func(_, _ resource.Holder, _ []resource.Holder) bool { return true }
	p.Short = func(c resource.Holder, _ []resource.Holder) bool { return strings.HasPrefix(c.Owner, "short") }
	rank := map[string]int{"short-low": -1}
	p.Rank = func(o string) int { return rank[o] }
	p.Acquire("a", resource.Test)
	p.Acquire("big", resource.Test)
	now = now.Add(28 * time.Minute)
	if held, _ := p.Acquire("other", resource.Test); held {
		t.Fatal("a job that is not short backfilled past the cap")
	}
	if held, _ := p.Acquire("short", resource.Test); !held || p.passes != 0 {
		t.Fatalf("held=%v passes=%d", held, p.passes)
	}
	rank["big"] = 1
	if held, _ := p.Acquire("short-low", resource.Test); held {
		t.Fatal("a low short job passed a high head")
	}
}
