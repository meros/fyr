package engine

import (
	"reflect"
	"testing"
)

// V0.guard-component: Engine embeds *Guard, so the host's wiring sets
// e.SlotDeps and e.Slots on the engine. A field of Engine with the name of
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
