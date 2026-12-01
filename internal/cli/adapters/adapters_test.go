package adapters

import "testing"

func TestLookup(t *testing.T) {
	for _, id := range []string{"", "claude", "agy"} {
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
	if got := IDs(); len(got) != 2 || got[0] != "claude" || got[1] != "agy" {
		t.Fatalf("IDs() = %v", got)
	}
}
