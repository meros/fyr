// The pool's budget per resource is settable and shown in its snapshot; the guard's AIMD sets it.
package slots

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

func TestS4PoolBudgetIsSettableAndShown(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	p := New(2)
	p.Now = func() time.Time { return now }
	if p.Budget() != resource.Full {
		t.Fatal("the budget starts full")
	}
	p.SetBudget(resource.Factors{CPU: 1.25, Mem: 0.75}, "why")
	p.Acquire("a", resource.Test)
	s := p.Snapshot()
	if p.Budget() != (resource.Factors{CPU: 1.25, Mem: 0.75}) || s.Budget == nil || s.BudgetWhy != "why" {
		t.Fatalf("%+v", s)
	}
	if !p.LastGrant().Equal(now) {
		t.Fatalf("last grant %v", p.LastGrant())
	}
}
