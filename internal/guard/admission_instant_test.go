package guard

import (
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// V0.admission-blips: a class that learned it costs about nothing (every run
// instant) is admitted at once, whatever the budget and the holders; on 9 Dec
// `docker ps` waited at the prior's "50 % CPU, 50 % memory" behind 18 jobs.
func TestInstantClassIsAdmittedWithoutWaiting(t *testing.T) {
	a, h, j := setup(2)
	a.Pool.(*slots.Pool).SetBudget(resource.Factors{CPU: 0.5, Mem: 0.5}, "memory is short: the memory budget shrinks")
	slow := 1.6
	h.sig.Slowdown = &slow
	held := []resource.Holder{holderOf("a"), holderOf("b")}
	j.live["a"] = use{cores: 4, grew: 4 * gb}
	j.live["b"] = use{cores: 4, grew: 4 * gb}
	head := holderOf("ps")
	if ok, _, _ := a.Admit(head, held); ok {
		t.Fatal("an unlearned class was admitted past a full budget")
	}
	j.learned["ps/"+resource.Test] = resource.Learned{Demand: resource.InstantDemand, Walls: []float64{0.4}, Runs: 1}
	if !a.Instant(head) {
		t.Fatal("not instant")
	}
	if ok, why, _ := a.Admit(head, held); !ok {
		t.Fatalf("an instant class waited: %s", why)
	}
	if !a.Backfill(holderOf("big"), head, held) {
		t.Fatal("an instant class did not backfill")
	}
	// A critical stall still holds it.
	h.sig.AgentsStall = resource.StallCritical
	if ok, _, _ := a.Admit(head, held); ok {
		t.Fatal("admitted on a critical stall")
	}
	h.sig.AgentsStall = resource.StallOK
	// A class with a long run is not instant: the prior under LearnRuns.
	j.learned["ps/"+resource.Test] = resource.Learned{Demand: resource.InstantDemand, Walls: []float64{0.4, 40}, Runs: 2}
	if a.Instant(head) {
		t.Fatal("a class with a 40 s run read as instant")
	}
	if ok, _, _ := a.Admit(head, held); ok {
		t.Fatal("a class that is not instant was admitted past a full budget")
	}
	// A priority hold is never instant.
	p := head
	p.Priority = true
	if a.Instant(p) {
		t.Fatal("a priority hold read as instant")
	}
}
