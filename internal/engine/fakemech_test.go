package engine

import (
	"reflect"
	"testing"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// fakeMech is a host for the guard in tests. A field left nil answers as a
// host that cannot: false, 0 or none.
type fakeMech struct {
	sample           func() resource.Signals
	freeze           func(thread string) bool
	thaw             func(thread string)
	freezeUndeclared func(thread string) bool
	thawUndeclared   func(thread string)
	kill             func(thread string, undeclared bool) int
	flags            func() []resource.Undeclared
	flagNow          func() string
	mem              func(thread string) uint64
	emptyJob         func(thread string) bool
	emptyUndeclared  func(thread string) bool
	frozenUsec       func(thread string, undeclared bool) (uint64, bool)
	rootsMem         func(thread string) (uint64, bool)
	units            func(thread string) []resource.WorkUnit
	rotate           func(thread string, units []resource.WorkUnit, active int) bool
	faults           func(thread string) uint64
	// called hears each method's name before it answers (guardDeps).
	called func(method string)
}

var _ guard.Mechanism = (*fakeMech)(nil)

// mech is e's fake host, made on its first use.
func mech(e *Engine) *fakeMech {
	if e.Mech == nil {
		e.Mech = &fakeMech{}
	}
	return e.Mech.(*fakeMech)
}

func (m *fakeMech) call(name string) {
	if m.called != nil {
		m.called(name)
	}
}

func (m *fakeMech) Sample() resource.Signals {
	m.call("Sample")
	if m.sample == nil {
		return resource.Signals{}
	}
	return m.sample()
}

func (m *fakeMech) Freeze(th string) bool {
	m.call("Freeze")
	return m.freeze != nil && m.freeze(th)
}

func (m *fakeMech) Thaw(th string) {
	m.call("Thaw")
	if m.thaw != nil {
		m.thaw(th)
	}
}

func (m *fakeMech) FreezeUndeclared(th string) bool {
	m.call("FreezeUndeclared")
	return m.freezeUndeclared != nil && m.freezeUndeclared(th)
}

func (m *fakeMech) ThawUndeclared(th string) {
	m.call("ThawUndeclared")
	if m.thawUndeclared != nil {
		m.thawUndeclared(th)
	}
}

func (m *fakeMech) Kill(th string, undeclared bool) int {
	m.call("Kill")
	if m.kill == nil {
		return 0
	}
	return m.kill(th, undeclared)
}

func (m *fakeMech) Flags() []resource.Undeclared {
	m.call("Flags")
	if m.flags == nil {
		return nil
	}
	return m.flags()
}

func (m *fakeMech) FlagNow() string {
	m.call("FlagNow")
	if m.flagNow == nil {
		return ""
	}
	return m.flagNow()
}

func (m *fakeMech) Mem(th string) uint64 {
	m.call("Mem")
	if m.mem == nil {
		return 0
	}
	return m.mem(th)
}

func (m *fakeMech) Empty(th string, undeclared bool) bool {
	m.call("Empty")
	if undeclared {
		return m.emptyUndeclared != nil && m.emptyUndeclared(th)
	}
	return m.emptyJob != nil && m.emptyJob(th)
}

func (m *fakeMech) FrozenUsec(th string, undeclared bool) (uint64, bool) {
	m.call("FrozenUsec")
	if m.frozenUsec == nil {
		return 0, false
	}
	return m.frozenUsec(th, undeclared)
}

func (m *fakeMech) RootsMem(th string) (uint64, bool) {
	m.call("RootsMem")
	if m.rootsMem == nil {
		return 0, false
	}
	return m.rootsMem(th)
}

func (m *fakeMech) Units(th string) []resource.WorkUnit {
	m.call("Units")
	if m.units == nil {
		return nil
	}
	return m.units(th)
}

func (m *fakeMech) Rotate(th string, units []resource.WorkUnit, active int) bool {
	m.call("Rotate")
	return m.rotate != nil && m.rotate(th, units, active)
}

func (m *fakeMech) Faults(th string) uint64 {
	m.call("Faults")
	if m.faults == nil {
		return 0
	}
	return m.faults(th)
}

// mechMethods names every method of the host, as depsSeen keeps them.
func mechMethods() []string {
	var out []string
	rt := reflect.TypeFor[guard.Mechanism]()
	for i := range rt.NumMethod() {
		out = append(out, "Mech."+rt.Method(i).Name)
	}
	return out
}

// Every method of the fake host tells guardDeps it was called, so none can be
// called under e.mu unseen.
func TestFakeMechReportsEveryCall(t *testing.T) {
	t.Parallel()
	var got []string
	m := &fakeMech{called: func(n string) { got = append(got, "Mech."+n) }}
	v := reflect.ValueOf(guard.Mechanism(m))
	rt := reflect.TypeFor[guard.Mechanism]()
	for i := range rt.NumMethod() {
		f := v.MethodByName(rt.Method(i).Name)
		args := make([]reflect.Value, f.Type().NumIn())
		for j := range args {
			args[j] = reflect.Zero(f.Type().In(j))
		}
		f.Call(args)
	}
	if want := mechMethods(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reported %v, want %v", got, want)
	}
}
