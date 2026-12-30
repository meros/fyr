// the engine calls every func in its dependency
// groups (deps.go) without e.mu. A hook called under it is a lock edge from
// the engine into another package, and with a call back into the engine the
// cycle that hung fyrd on 17 Nov (#206).
package engine

import (
	"bytes"
	"flag"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"testing"
)

// depsSeen is every dependency func a guarded test saw called.
var depsSeen sync.Map

// goid is the calling goroutine's id, from its stack's first line.
func goid() uint64 {
	b := make([]byte, 64)
	b = b[:runtime.Stack(b, false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	n, _ := strconv.ParseUint(string(b[:bytes.IndexByte(b, ' ')]), 10, 64)
	return n
}

// looseDeps are the hook fields set on Engine or its Guard, outside the groups: the engine calls them without e.mu too.
var looseDeps = []string{"SubagentLive", "FolderEnv", "RunProbe", "RootPrompt", "FetchIcon"}

// depField is one dependency func field of e, settable.
type depField struct {
	name string
	v    reflect.Value
}

// depFields are e's dependency funcs: every func field of the groups and
// the loose hooks.
func depFields(e *Engine) []depField {
	groups := []reflect.Value{
		reflect.ValueOf(&e.AgentDeps).Elem(),
		reflect.ValueOf(&e.OutsideDeps).Elem(),
		reflect.ValueOf(&e.DeployDeps).Elem(),
		reflect.ValueOf(&e.JobDeps).Elem(),
		reflect.ValueOf(&e.ClassDeps).Elem(),
		reflect.ValueOf(&e.LeftoverDeps).Elem(),
		reflect.ValueOf(&e.QuietDeps).Elem(),
	}
	var out []depField
	for _, g := range groups {
		for i := range g.NumField() {
			if f := g.Field(i); f.Kind() == reflect.Func {
				out = append(out, depField{g.Type().Field(i).Name, f})
			}
		}
	}
	ev := reflect.ValueOf(e).Elem()
	for _, n := range looseDeps {
		out = append(out, depField{n, ev.FieldByName(n)})
	}
	return out
}

// guardDeps wraps every dependency func e holds now, and its fake host, so a call made while
// the calling goroutine holds e.mu fails t. Call it after the test set its
// hooks.
func guardDeps(t *testing.T, e *Engine) {
	t.Helper()
	called := func(name string) {
		if h, ok := e.mu.Holder(); ok && h.Goroutine == goid() {
			t.Errorf("%s was called under e.mu (taken at %s)", name, h.Where)
		}
		depsSeen.Store(name, true)
	}
	if e.Mech != nil {
		mech(e).called = func(method string) { called("Mech." + method) }
	}
	for _, d := range depFields(e) {
		f, name := d.v, d.name
		if f.IsNil() {
			continue
		}
		inner := reflect.ValueOf(f.Interface())
		f.Set(reflect.MakeFunc(f.Type(), func(args []reflect.Value) []reflect.Value {
			called(name)
			return inner.Call(args)
		}))
	}
}

// depFuncs names every dependency func and every method of the host.
func depFuncs() []string {
	out := mechMethods()
	for _, d := range depFields(New(nil)) {
		out = append(out, d.name)
	}
	slices.Sort(out)
	return out
}

// unguardedDeps names the funcs of the groups that no guarded test called,
// after a full run of the package (TestMain checks it), so the rule is
// checked for each; nil after a filtered or short run.
func unguardedDeps() []string {
	if f := flag.Lookup("test.run"); (f != nil && f.Value.String() != "") || testing.Short() {
		return nil
	}
	var missing []string
	for _, n := range depFuncs() {
		if _, ok := depsSeen.Load(n); !ok {
			missing = append(missing, n)
		}
	}
	return missing
}
