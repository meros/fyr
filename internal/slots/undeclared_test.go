// V0.164 sections 6 and 12.4 (B1–B10): a flagged thread's use is one more Need in admission, beside the admitted jobs
// and not among them; a thread's own undeclared use does not count against its own request.
package slots

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

func extra(name string, cpu float64, mem uint64) resource.Extra {
	return resource.Extra{Owner: name, Name: name, Need: resource.Need{CPU: cpu, Mem: mem}}
}

func TestB7B8TheEpisodeEndsAndTheQueueMovesAtOnce(t *testing.T) {
	flagged := []resource.Extra{extra("Map perf", 3, gb)}
	p := New(2)
	p.Host = func() resource.Signals { return host6 }
	p.Cost = func(h resource.Holder) resource.Need { return resource.Need{CPU: 2.4, Mem: gb} }
	var granted []string
	p.OnGrant = func(o, k string) { granted = append(granted, o) }
	p.Admit = func(head resource.Holder, held []resource.Holder) (bool, string, string) {
		var needs []resource.Need
		for range held {
			needs = append(needs, resource.Need{CPU: 2.4, Mem: gb})
		}
		return guard.DecideWith(resource.DefaultPolicy, host6, resource.Full, 2, needs, flagged, head.Owner, resource.Need{CPU: 1.8, Mem: gb})
	}
	p.Acquire("a", resource.Test)
	if held, _ := p.Acquire("b", resource.Test); held {
		t.Fatal("b fits beside the flagged thread")
	}
	if s := p.Snapshot(); !strings.Contains(s.Why, "undeclared") {
		t.Fatalf("why %q", s.Why)
	}
	flagged = nil // dismissed or not, the counting went with the episode
	p.Fill()
	if len(granted) != 1 || granted[0] != "b" {
		t.Fatalf("granted %v", granted)
	}
}

func TestB9TheSnapshotListsThemAndTheUsedPercentagesIncludeThem(t *testing.T) {
	p := New(2)
	p.Host = func() resource.Signals { return host6 }
	p.Cost = func(h resource.Holder) resource.Need { return resource.Need{CPU: 1.2, Mem: gb} } // 20 % CPU, 7.7 % memory
	since := time.Date(2026, 11, 17, 14, 0, 0, 0, time.UTC)
	p.Undeclared = func() []resource.Undeclared {
		return []resource.Undeclared{{Thread: "t_a", CPU: 3, Mem: 5 * gb, Since: since, Command: "yarn pre-push:check", OverCPU: true, OverMem: true}}
	}
	p.Acquire("t_job", resource.Test)
	s := p.Snapshot()
	if len(s.Undeclared) != 1 {
		t.Fatalf("%+v", s.Undeclared)
	}
	u := s.Undeclared[0]
	if u.Thread != "t_a" || u.CPUPct != 50 || u.MemPct != 38 || u.Command != "yarn pre-push:check" {
		t.Fatalf("%+v", u)
	}
	if s.UndeclaredCPUPct == nil || *s.UndeclaredCPUPct != 50 || *s.UndeclaredMemPct != 38 {
		t.Fatalf("shares %v %v", s.UndeclaredCPUPct, s.UndeclaredMemPct)
	}
	if *s.CPUPct != 70 || *s.MemPct != 46 || *s.UsedPct != 70 || s.Tight != resource.ResCPU || *s.CPUFreePct != 30 {
		t.Fatalf("used %v %v %v %q", *s.CPUPct, *s.MemPct, *s.UsedPct, s.Tight)
	}
	// It is not one of the held jobs.
	if len(s.Held) != 1 {
		t.Fatal("held")
	}
}

func TestB10AHostWithoutAProviderListsNothingAndCountsJobs(t *testing.T) {
	p := New(2)
	p.Host = func() resource.Signals { return resource.Signals{} }
	p.Cost = func(resource.Holder) resource.Need { return resource.Need{} }
	p.Undeclared = func() []resource.Undeclared { return []resource.Undeclared{{Thread: "t_a", CPU: 3}} }
	p.Acquire("a", resource.Test)
	s := p.Snapshot()
	if len(s.Undeclared) != 0 || s.UndeclaredCPUPct != nil || *s.UsedPct != 50 {
		t.Fatalf("%+v", s)
	}
}
