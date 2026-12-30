// the budget outlives a restart of fyrd when it is young.
package guard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// memKV is a store in memory.
type memKV map[string]string

func (m memKV) GetKV(k string) (string, error) { return m[k], nil }
func (m memKV) SetKV(k, v string) error        { m[k] = v; return nil }

func TestBudgetKeptAcrossARestart(t *testing.T) {
	t0 := time.Date(2026, 11, 19, 9, 50, 0, 0, time.UTC)
	kv := memKV{}
	short := resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.05), Stall: resource.StallOK}
	a := &AIMD{N: 2, KV: kv}
	var b resource.Factors
	for i := 0; i < 5; i++ {
		b, _ = a.Step(t0.Add(time.Duration(30*i)*time.Second), short, true, time.Time{}, resource.ResMem)
	}
	if b.Mem != 0.5 {
		t.Fatalf("memory not cut: %+v", b)
	}
	// The deploy restarts fyrd 10 s later: the new controller starts where
	// the old one was, not at the full budget.
	b, why := (&AIMD{N: 2, KV: kv}).Step(t0.Add(130*time.Second), short, true, time.Time{}, resource.ResMem)
	if b != (resource.Factors{CPU: 1, Mem: 0.5}) || !strings.Contains(why, "kept across a restart") {
		t.Fatalf("restart forgot the budget: %+v %q", b, why)
	}
	// A budget older than AIMDKeep says nothing of the host now.
	if b, _ := (&AIMD{N: 2, KV: kv}).Step(t0.Add(time.Hour), short, true, time.Time{}, resource.ResMem); b != resource.Full {
		t.Fatalf("a stale budget was taken: %+v", b)
	}
	// A budget the host's N no longer allows is bounded; junk is ignored.
	if b, _ := (&AIMD{N: 4, KV: kv}).Step(t0.Add(130*time.Second), short, true, time.Time{}, resource.ResMem); b.Mem != 0.5 {
		t.Fatalf("bounded wrong: %+v", b)
	}
	if b, _ := (&AIMD{N: 1, KV: kv}).Step(t0.Add(130*time.Second), short, true, time.Time{}, resource.ResMem); b.Mem != 1 {
		t.Fatalf("not raised to 1/N: %+v", b)
	}
	kv[BudgetKey] = "{"
	if b, _ := (&AIMD{N: 2, KV: kv}).Step(t0, short, true, time.Time{}, resource.ResMem); b != resource.Full {
		t.Fatalf("junk taken: %+v", b)
	}
}

func TestBudgetKeptIsRewrittenWhileItHolds(t *testing.T) {
	t0 := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	kv := memKV{}
	short := resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.05), Stall: resource.StallOK}
	still := resource.Signals{Provider: "cgroups", Slowdown: f(2), Headroom: f(0.5), Stall: resource.StallOK}
	a := &AIMD{N: 2, KV: kv}
	a.Step(t0, short, true, time.Time{}, resource.ResMem)
	a.Step(t0.Add(30*time.Second), short, true, time.Time{}, resource.ResMem)
	// An hour on a budget that does not move: still young when fyrd restarts.
	for i := 2; i < 120; i++ {
		a.Step(t0.Add(time.Duration(30*i)*time.Second), still, false, time.Time{}, "")
	}
	b, _ := (&AIMD{N: 2, KV: kv}).Step(t0.Add(time.Hour), short, true, time.Time{}, resource.ResMem)
	if b.Mem != 0.75 {
		t.Fatalf("an unmoving budget aged out: %+v", b)
	}
}

// a budget kept across two restarts in a row says so once.
func TestBudgetKeptTwiceSaysItOnce(t *testing.T) {
	t0 := time.Date(2026, 11, 19, 9, 50, 0, 0, time.UTC)
	kv := memKV{}
	short := resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.05), Stall: resource.StallOK}
	a := &AIMD{N: 2, KV: kv}
	for i := 0; i < 5; i++ {
		a.Step(t0.Add(time.Duration(30*i)*time.Second), short, true, time.Time{}, resource.ResMem)
	}
	// The next fyrd holds the kept budget and writes it again while it holds;
	// the one after reads what it wrote.
	calm := resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.5), Stall: resource.StallOK}
	b := &AIMD{N: 2, KV: kv}
	b.Step(t0.Add(130*time.Second), calm, false, time.Time{}, "")
	b.Step(t0.Add(130*time.Second+AIMDWrite+time.Second), calm, false, time.Time{}, "")
	_, why := (&AIMD{N: 2, KV: kv}).Step(t0.Add(140*time.Second+AIMDWrite), calm, false, time.Time{}, "")
	if n := strings.Count(why, "kept across a restart"); n != 1 {
		t.Fatalf("said %d times: %q", n, why)
	}
}

// V0.budget-in-store: an update takes the budget over from the file the fyrd
// before kept it in; after a rollback to that fyrd its newer file wins again.
// The file is never written, so the rollback finds it as it was.
func TestBudgetTakenOverFromTheOldFile(t *testing.T) {
	t0 := time.Date(2026, 12, 30, 9, 50, 0, 0, time.UTC)
	calm := resource.Signals{Provider: "cgroups", Slowdown: f(1), Headroom: f(0.5), Stall: resource.StallOK}
	path, kv := filepath.Join(t.TempDir(), "slot-budget.json"), memKV{}
	old := func(mem string, at time.Time) string {
		s := `{"cpu":1,"mem":` + mem + `,"why":"memory is short","at":"` + at.Format(time.RFC3339) + `"}`
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return s
	}
	start := func(at time.Time) (*AIMD, float64) {
		a := &AIMD{N: 4, KV: kv, OldPath: path}
		b, _ := a.Step(at, calm, false, time.Time{}, "")
		return a, b.Mem
	}
	was := old("0.5", t0)
	a, mem := start(t0.Add(time.Minute))
	if mem != 0.5 {
		t.Fatalf("the update lost the budget: %v", mem)
	}
	a.Step(t0.Add(6*time.Minute), calm, false, time.Time{}, "") // it writes the store
	if b, _ := os.ReadFile(path); string(b) != was {
		t.Fatalf("the old file changed: %s", b)
	}
	if kv[BudgetKey] == "" {
		t.Fatal("the store has no budget")
	}
	// The store is newer than the file: it counts, whatever the file says.
	old("0.25", t0.Add(2*time.Minute))
	if _, mem := start(t0.Add(7 * time.Minute)); mem != 0.5 {
		t.Fatalf("the older file won: %v", mem)
	}
	// Rolled back, the fyrd before wrote its file; updated again, that counts.
	old("0.75", t0.Add(9*time.Minute))
	if _, mem := start(t0.Add(10 * time.Minute)); mem != 0.75 {
		t.Fatalf("the newer file lost: %v", mem)
	}
	// An old file says nothing of the host now.
	delete(kv, BudgetKey)
	if _, mem := start(t0.Add(time.Hour)); mem != 1 {
		t.Fatalf("a stale file was taken: %v", mem)
	}
}
