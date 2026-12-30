package engine

import (
	"reflect"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// Engine embeds *Guard, so the host's wiring sets
// e.JobDeps and e.Slots on the engine. A field of Engine with the name of
// one of the Guard's would win over it without a word, and the wiring would
// set a value the guard never reads.
func TestGuardFieldsAreNotShadowed(t *testing.T) {
	et := reflect.TypeFor[Engine]()
	gf, ok := et.FieldByName("Guard")
	if !ok || !gf.Anonymous {
		t.Fatal("Engine does not embed *Guard")
	}
	var walk func(rt reflect.Type)
	walk = func(rt reflect.Type) {
		for i := range rt.NumField() {
			f := rt.Field(i)
			got, ok := et.FieldByName(f.Name)
			if !ok || got.Index[0] != gf.Index[0] {
				t.Errorf("Engine.%s is not the Guard's: Engine has a field of that name", f.Name)
			}
			if f.Anonymous && f.Type.Kind() == reflect.Struct {
				walk(f.Type)
			}
		}
	}
	walk(reflect.TypeFor[Guard]())
}

// V0.guard-one-mechanism: a host with no Mechanism (nothing can be measured
// or stopped) runs its pool, and the guard does nothing: no freeze, no kill,
// no notice, and the full budget.
func TestGuardWithoutAMechanismDoesNothing(t *testing.T) {
	t.Parallel()
	e, _, now := bare(t)
	p := slots.New(1)
	p.Now = e.Now
	e.UseSlots(p)
	a, b := bareThread(t, e), bareThread(t, e)
	running(e, a)
	running(e, b)
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotAIMD = &guard.AIMD{N: 1}
	e.SlotGrowth = func(string) uint64 { return 8 << 30 }
	e.RerunMatch = func(class, _ string) string { return class }
	guardDeps(t, e)
	p.Acquire(a, resource.Test)
	p.Acquire(b, resource.Test)
	for range 4 {
		setClock(now, now.Add(30*time.Second))
		e.Tick()
		e.GuardNow()
	}
	if e.Mech != nil {
		t.Fatal("the test has a host")
	}
	if e.HasUndeclared(a) || e.JobFrozen(a) || told(e, a, "Memory is short") {
		t.Fatal("the guard acted on a host it cannot read")
	}
	if v := e.GuardView(); v == nil || v.Short || len(v.Events) > 0 {
		t.Fatalf("the guard decided something without a host: %+v", v)
	}
	if p.Budget() != resource.Full {
		t.Fatalf("the budget moved without a measure: %+v", p.Budget())
	}
	if _, ok := p.Holding(a); !ok {
		t.Fatal("the pool's hold is gone")
	}
	p.Release(a)
	if _, ok := p.Holding(b); !ok {
		t.Fatal("the pool does not admit the next one")
	}
}
