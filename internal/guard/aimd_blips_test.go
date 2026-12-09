package guard

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

func ptr(v float64) *float64 { return &v }

// V0.admission-blips: the 9 Dec replay on host-a (6 cores, 31 GB, N=2).
// From 11:07 to 12:00 the PSI trigger on the agents' memory fired about once
// a minute while their headroom was 68-77 % and new jobs ran 1.0-1.6× slower;
// each fire read as "memory short" and cut the memory budget to 1/N. A blip
// on a roomy host must not cut it.
func TestAIMDIgnoresAgentStallBlipsOnARoomyHost(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 11, 7, 0, 0, time.UTC)
	a := &AIMD{N: 2}
	a.Step(t0, resource.Signals{Provider: "cgroups"}, true, time.Time{}, resource.ResMem)
	var fires []time.Time
	for m := 0; m < 53; m++ { // one fire a minute, at a varying second
		fires = append(fires, t0.Add(time.Duration(m)*time.Minute+time.Duration(7*m%45)*time.Second))
	}
	var last time.Time
	f := resource.Full
	for now := t0.Add(5 * time.Second); now.Before(t0.Add(53 * time.Minute)); now = now.Add(5 * time.Second) {
		for _, at := range fires {
			if !at.After(now) {
				last = at
			}
		}
		s := resource.Signals{Provider: "cgroups", Headroom: ptr(0.68 + 0.09*float64(now.Second()%2)), Slowdown: ptr(1.0),
			Stall: resource.StallOK, AgentsStall: resource.StallOK, CPU: 6, Memory: 31e9}
		if now.Minute()%3 == 0 {
			s.Stall = resource.StallElevated // as at 11:59:45
		}
		s = s.Fresh(last, now)
		f, _ = a.Step(now, s, true, now.Add(-2*time.Minute), resource.ResMem)
		if f.Mem < 1 {
			t.Fatalf("%s: a blip cut the memory budget to %.3f (headroom %.0f %%)", now.Format("15:04:05"), f.Mem, *s.Headroom*100)
		}
	}
}

// A real squeeze still cuts at once: the 10:53 episode had 16 % headroom
// and new jobs 4.5× slower, the agents' stall critical.
func TestAIMDCutsOnARealSqueeze(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 10, 53, 0, 0, time.UTC)
	a := &AIMD{N: 2}
	a.Step(t0, resource.Signals{Provider: "cgroups"}, true, time.Time{}, resource.ResMem)
	s := resource.Signals{Provider: "cgroups", Headroom: ptr(0.16), Slowdown: ptr(4.5), Stall: resource.StallElevated, CPU: 6, Memory: 31e9}
	s = s.Fresh(t0.Add(25*time.Second), t0.Add(30*time.Second))
	f, why := a.Step(t0.Add(30*time.Second), s, true, time.Time{}, resource.ResMem)
	if f.Mem != 0.75 || why != "memory is short: the memory budget shrinks" {
		t.Fatalf("no cut on a squeeze: %+v %q", f, why)
	}
	// Headroom under the reserve cuts whatever the stall says.
	s = resource.Signals{Provider: "cgroups", Headroom: ptr(0.05), Slowdown: ptr(1), Stall: resource.StallOK, AgentsStall: resource.StallOK}
	if f, _ = a.Step(t0.Add(60*time.Second), s, true, time.Time{}, resource.ResMem); f.Mem != 0.563 {
		t.Fatalf("no cut under the reserve: %+v", f)
	}
}

// A stall that holds on a roomy host (critical across AIMDHold, not one
// fire) is real and cuts.
func TestAIMDCutsOnAHeldStallEvenWithRoom(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	a := &AIMD{N: 2}
	a.Step(t0, resource.Signals{Provider: "cgroups"}, true, time.Time{}, resource.ResMem)
	s := resource.Signals{Provider: "cgroups", Headroom: ptr(0.7), Slowdown: ptr(1), Stall: resource.StallOK, AgentsStall: resource.StallCritical}
	var f resource.Factors
	for i := 1; i <= 2; i++ {
		if f, _ = a.Step(t0.Add(time.Duration(30*i)*time.Second), s, true, time.Time{}, resource.ResMem); f.Mem != 1 {
			t.Fatalf("cut before the stall held %v: %+v", AIMDHold, f)
		}
	}
	if f, _ = a.Step(t0.Add(90*time.Second), s, true, time.Time{}, resource.ResMem); f.Mem != 0.75 {
		t.Fatalf("a held stall did not cut: %+v", f)
	}
}

// A cut budget grows back fast once the host is roomy and quiet: on 9 Dec it
// sat at 0.5-0.75 for about an hour (CPU, after the 11:41 burst of 4.9-6.6×).
func TestAIMDGrowsACutBudgetBackFast(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 11, 44, 0, 0, time.UTC)
	a := &AIMD{N: 2}
	a.Step(t0, resource.Signals{Provider: "cgroups"}, true, time.Time{}, "")
	a.f = resource.Factors{CPU: 0.5, Mem: 0.5}
	// 12:00 on host-a: headroom 60 %, new jobs 1.0×, the host's stall elevated.
	s := resource.Signals{Provider: "cgroups", Headroom: ptr(0.6), Slowdown: ptr(1.0), Stall: resource.StallElevated, AgentsStall: resource.StallOK}
	var f resource.Factors
	for i := 1; i <= 4; i++ {
		bind := resource.ResCPU
		if i%2 == 0 {
			bind = resource.ResMem
		}
		f, _ = a.Step(t0.Add(time.Duration(30*i)*time.Second), s, true, time.Time{}, bind)
	}
	if f != resource.Full {
		t.Fatalf("after 2 min roomy and quiet: %+v, want the full budget back", f)
	}
	// Past the full budget it grows only on the full calm (no elevated stall).
	if f, _ = a.Step(t0.Add(150*time.Second), s, true, time.Time{}, resource.ResCPU); f.CPU != 1 {
		t.Fatalf("grew past full with an elevated stall: %+v", f)
	}
	// A slow host is not quiet: nothing grows back.
	b := &AIMD{N: 2}
	b.Step(t0, resource.Signals{Provider: "cgroups"}, true, time.Time{}, "")
	b.f = resource.Factors{CPU: 0.5, Mem: 0.5}
	s.Slowdown = ptr(2)
	if f, _ = b.Step(t0.Add(30*time.Second), s, true, time.Time{}, resource.ResCPU); f.CPU != 0.5 {
		t.Fatalf("grew back on a slow host: %+v", f)
	}
}
