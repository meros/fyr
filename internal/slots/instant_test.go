package slots

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.admission-blips: an instant class (a `docker ps`, learned to cost about
// nothing) passes the head past the backfill cap and is no pass of it. On 9
// Dec one waited 20 min behind 18 jobs whose head had waited over 10 min.
func TestInstantClassBackfillsPastTheCap(t *testing.T) {
	now := time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC)
	p := New(2)
	p.Now = func() time.Time { return now }
	p.Admit = func(head resource.Holder, held []resource.Holder) (bool, string, string) {
		return len(held) == 0, "needs ≈ 50 % CPU, 10 % free", resource.ResCPU
	}
	p.Backfill = func(head, c resource.Holder, held []resource.Holder) bool { return true }
	p.Instant = func(c resource.Holder) bool { return strings.HasPrefix(c.Owner, "instant") }
	p.Acquire("a", resource.Test)
	p.Acquire("big", resource.Test)
	for i := 0; i < 5; i++ {
		if held, _ := p.Acquire(fmt.Sprintf("instant%d", i), resource.Test); !held {
			t.Fatalf("instant %d waited", i)
		}
		p.Release(fmt.Sprintf("instant%d", i))
	}
	if p.passes != 0 {
		t.Fatalf("instant jobs counted as %d passes", p.passes)
	}
	now = now.Add(28 * time.Minute) // the head waited past BackfillFor
	if held, _ := p.Acquire("other", resource.Test); held {
		t.Fatal("a job that is not instant backfilled past the cap")
	}
	if held, _ := p.Acquire("instant9", resource.Test); !held {
		t.Fatal("an instant job waited behind a head that waited 28 min")
	}
	if s := p.Snapshot(); s.Waiting[0].Owner != "big" || s.Waiting[1].Owner != "other" {
		t.Fatalf("the queue's order changed: %+v", s.Waiting)
	}
}
