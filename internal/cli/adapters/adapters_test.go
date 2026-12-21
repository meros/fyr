package adapters

import "testing"

func TestLookup(t *testing.T) {
	for _, id := range []string{"", "claude", "agy", "pi"} {
		a, ok := Lookup(id)
		if !ok || a.ID() != ID(id) {
			t.Fatalf("Lookup(%q) = %v, %v", id, a, ok)
		}
	}
	if a, ok := Lookup("acme"); ok || a != nil {
		t.Fatalf("Lookup(acme) = %v, %v; want no adapter", a, ok)
	}
	if a, ok := ByLoginKind("agy-account"); !ok || a.ID() != "agy" {
		t.Fatalf("ByLoginKind(agy-account) = %v, %v", a, ok)
	}
	if _, ok := ByLoginKind(""); ok {
		t.Fatal("ByLoginKind(\"\") found an adapter")
	}
	if a, ok := ByLoginKind("pi-account"); !ok || a.ID() != "pi" {
		t.Fatalf("ByLoginKind(pi-account) = %v, %v", a, ok)
	}
	if got := IDs(); len(got) != 3 || got[0] != "claude" || got[1] != "agy" || got[2] != "pi" {
		t.Fatalf("IDs() = %v", got)
	}
}

// IDs are the built-in CLI ids, Default first.
func IDs() []string {
	out := make([]string, 0, len(order))
	for _, a := range order {
		out = append(out, a.ID())
	}
	return out
}
