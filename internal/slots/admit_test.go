// Decision 0029 slice S2 (#186): admission by a budget of costs, gated by the slowdown and memory; one job always
// runs; a host without a provider keeps the fixed count.
package slots

import (
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

func f(v float64) *float64 { return &v }

func TestS2ThePoolAsksAdmitAndKeepsItsOrder(t *testing.T) {
	p := New(2)
	open := false
	p.Admit = func(head resource.Holder, held []resource.Holder) (bool, string, string) {
		if len(held) == 0 || open {
			return true, "", ""
		}
		return false, "CPU: new jobs run 2.0× slower", resource.ResCPU
	}
	if held, _ := p.Acquire("a", resource.Test); !held {
		t.Fatal("progress: the first job is admitted")
	}
	if held, ahead := p.Acquire("b", resource.Test); held || ahead != 0 {
		t.Fatal("b should wait")
	}
	p.Acquire("c", resource.Build)
	if s := p.Snapshot(); s.Why != "CPU: new jobs run 2.0× slower" || len(s.Waiting) != 2 || s.Waiting[0].Owner != "b" {
		t.Fatalf("%+v", s)
	}
	var granted []string
	p.OnGrant = func(owner, _ string) { granted = append(granted, owner) }
	open = true
	p.Fill() // the host's tick: conditions changed, nothing was released
	if s := p.Snapshot(); len(s.Held) != 3 || s.Why != "" || len(granted) != 2 || granted[0] != "b" {
		t.Fatalf("after the fill %+v %v", s, granted)
	}
}

func TestS2SnapshotCarriesCostsAndUse(t *testing.T) {
	p := New(2)
	p.Host = func() resource.Signals { return resource.Signals{Provider: "cgroups", CPU: 4, Memory: 8 * gb} }
	p.Cost = func(h resource.Holder) resource.Need {
		if h.Owner == "idle" {
			return resource.Need{CPU: 0.2, Mem: gb / 2}
		}
		return resource.Need{CPU: 2, Mem: gb}
	}
	p.Acquire("busy", resource.Test)
	p.Acquire("idle", resource.E2E)
	s := p.Snapshot()
	if s.Held[0].CPUPct != 50 || s.Held[0].MemPct != 13 || s.Held[1].CPUPct != 5 || *s.CPUPct != 55 || *s.MemPct != 19 || s.Tight != resource.ResCPU {
		t.Fatalf("%+v %+v", s, s.Held)
	}
	// Older fronts read the one-number cost and use for one release.
	if s.Used == nil || *s.Used != 1.13 || s.Held[0].Cost != 1 {
		t.Fatalf("old fields %+v", s)
	}
}
