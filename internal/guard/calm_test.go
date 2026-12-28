package guard

import (
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

func TestHostCalm(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	calm := func() resource.Signals {
		return resource.Signals{HostBusy: f(0.05), CPUPressure: f(1), Slowdown: f(1.0), HostIO: f(0.5),
			Stall: resource.StallOK, AgentsStall: resource.StallOK, Headroom: f(0.7)}
	}
	cases := []struct {
		name string
		sig  func(*resource.Signals)
		snap resource.Snapshot
		want bool
	}{
		{"idle host", nil, resource.Snapshot{}, true},
		{"a heavy job runs", nil, resource.Snapshot{Held: []resource.Holder{{Owner: "t1"}}}, false},
		{"a heavy job waits", nil, resource.Snapshot{Waiting: []resource.Holder{{Owner: "t1"}}}, false},
		{"busy CPU", func(s *resource.Signals) { s.HostBusy = f(0.4) }, resource.Snapshot{}, false},
		{"CPU pressure", func(s *resource.Signals) { s.CPUPressure = f(20) }, resource.Snapshot{}, false},
		{"slow new jobs", func(s *resource.Signals) { s.Slowdown = f(1.6) }, resource.Snapshot{}, false},
		// waiting for the disk is not calm, though the CPU reads idle.
		{"disk waits", func(s *resource.Signals) { s.HostIO = f(30) }, resource.Snapshot{}, false},
		{"memory stalls", func(s *resource.Signals) { s.AgentsStall = resource.StallElevated }, resource.Snapshot{}, false},
		{"little memory", func(s *resource.Signals) { s.Headroom = f(0.1) }, resource.Snapshot{}, false},
		{"swap full", func(s *resource.Signals) { s.SwapFull = true }, resource.Snapshot{}, false},
		{"no CPU measure", func(s *resource.Signals) { s.HostBusy, s.Slowdown = nil, nil }, resource.Snapshot{}, false},
		{"only the probe", func(s *resource.Signals) { s.HostBusy, s.CPUPressure, s.HostIO = nil, nil, nil }, resource.Snapshot{}, true},
	}
	for _, c := range cases {
		s := calm()
		if c.sig != nil {
			c.sig(&s)
		}
		got, why := HostCalm(s, c.snap)
		if got != c.want {
			t.Errorf("%s: calm=%v (%s), want %v", c.name, got, why, c.want)
		}
		if !got && why == "" {
			t.Errorf("%s: not calm without a reason", c.name)
		}
	}
}
