package learn

import (
	"encoding/json"
	"testing"
)

type memKV map[string]string

func (m memKV) GetKV(k string) (string, error) { return m[k], nil }
func (m memKV) SetKV(k, v string) error {
	if v == "" {
		delete(m, k)
		return nil
	}
	m[k] = v
	return nil
}

// V0.persist-rerun-state: a pending peak raise waiting for a class's first peak
// survives a fyrd restart, is applied once when the first peak is learned, is
// cleaned up from KV once consumed or reset, and is not applied twice if a
// crash left a stale entry beside an already-learned peak.
func TestPendingPeakRaiseSurvivesRestart(t *testing.T) {
	t.Parallel()
	kv := memKV{}
	c1 := &Costs{KV: kv}
	if c1.RaisePeak("acme: go test", 1.2) {
		t.Fatal("raised an unknown class immediately")
	}
	if c1.RaisePeak("acme: make test", 1.2) {
		t.Fatal("raised an unknown class immediately")
	}
	// A second kill before any peak compounds the pending raise.
	if c1.RaisePeak("acme: make test", 1.2) {
		t.Fatal("raised an unknown class immediately")
	}
	if c1.RaisePeak("acme: lint", 1.2) {
		t.Fatal("raised an unknown class immediately")
	}
	// Reset clears a pending raise even before any run was learned.
	if c1.Reset("acme: lint") {
		t.Fatal("reset reported an unlearned class as learned")
	}

	// Simulate a fyrd restart: fresh Costs over the same KV store.
	c2 := &Costs{KV: kv}
	c2.Learn(Run{Class: "acme: go test", Demand: 1, Peak: 1000, Wall: 20})
	if l, ok := c2.Learned("acme: go test"); !ok || l.Peak != 1200 {
		t.Fatalf("go test peak after restart = %d (ok=%t), want 1200", l.Peak, ok)
	}
	c2.Learn(Run{Class: "acme: make test", Demand: 1, Peak: 1000, Wall: 20})
	if l, ok := c2.Learned("acme: make test"); !ok || l.Peak != 1440 {
		t.Fatalf("make test compounded peak after restart = %d (ok=%t), want 1440", l.Peak, ok)
	}
	c2.Learn(Run{Class: "acme: lint", Demand: 1, Peak: 1000, Wall: 20})
	if l, ok := c2.Learned("acme: lint"); !ok || l.Peak != 1000 {
		t.Fatalf("reset class still raised after restart: peak = %d, want 1000", l.Peak)
	}
	if raw, _ := kv.GetKV("slot-costs-raise"); raw != "" {
		t.Fatalf("pending raises still in KV after consumption: %q", raw)
	}

	// Another restart must not apply the consumed raise a second time.
	c3 := &Costs{KV: kv}
	c3.Learn(Run{Class: "acme: go test", Demand: 1, Peak: 1000, Wall: 20})
	if l, _ := c3.Learned("acme: go test"); l.Peak != 1080 {
		t.Fatalf("raise applied twice across restarts: peak = %d, want 1080", l.Peak)
	}

	// Crash-safety: a stale raise beside a class that already has a learned
	// peak in CostsKey is ignored on load.
	stale, _ := json.Marshal(map[string]float64{"acme: go test": 1.2})
	_ = kv.SetKV("slot-costs-raise", string(stale))
	c4 := &Costs{KV: kv}
	c4.Learn(Run{Class: "acme: go test", Demand: 1, Peak: 1000, Wall: 20})
	if l, _ := c4.Learned("acme: go test"); l.Peak != 1000 {
		t.Fatalf("stale raise beside learned peak was applied: peak = %d, want 1000", l.Peak)
	}
}
