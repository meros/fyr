package access

import (
	"net/http"
	"testing"
)

// V0.access-classes (decision 0042 rule 2): what the table does not name is
// write. The routes' cases are TestWhatNoRouteServesIsWrite (front), where
// the real muxes are.
func TestWhatIsNotInTheTableIsWrite(t *testing.T) {
	for _, c := range []struct {
		got, want Class
		what      string
	}{
		{Kind("thread.markSeen"), View, "a read mark"},
		{Kind("pr.merge"), Write, "a merge"},
		{Kind("thread.somethingNew"), Write, "a kind nobody classified"},
		{Kind("front.hostId"), Trust, "trusting an install under a host's name"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %s (want %s)", c.what, c.got, c.want)
		}
	}
	if Read.Allows() != true || View.Allows() != true || Write.Allows() || Trust.Allows() || ByKind.Allows() || ByHost.Allows() {
		t.Error("only read and view are allowed to a caller who may not write")
	}
	// V0.passkey-unlock (rule 5): an unlocked read-only client writes, and
	// never changes who is trusted.
	if !Read.AllowsUnlocked() || !View.AllowsUnlocked() || !Write.AllowsUnlocked() || Trust.AllowsUnlocked() || ByKind.AllowsUnlocked() || ByHost.AllowsUnlocked() {
		t.Error("an unlocked client is allowed read, view and write, never trust")
	}
}

// A Mux classes a request by the route that serves it: the method decides
// nothing by itself, and what no route serves is write.
func TestMuxClassesByTheRouteThatServes(t *testing.T) {
	m := NewMux()
	m.HandleFunc("GET /a/{id}", Read, nil2)
	m.HandleFunc("POST /a/{id}/stat", Read, nil2)
	m.HandleFunc("POST /cmd", ByKind, nil2)
	for _, c := range []struct {
		method, path string
		want         Class
	}{
		{"GET", "/a/1", Read},
		{"POST", "/a/1/stat", Read},
		{"POST", "/cmd", ByKind},
		{"GET", "/cmd", Write},
		{"PUT", "/a/1", Write},
		{"GET", "/nothing", Write},
		{"GET", "a/1", Read},
	} {
		if got := m.Class(c.method, c.path); got != c.want {
			t.Errorf("%s %s: %s (want %s)", c.method, c.path, got, c.want)
		}
	}
	if got := m.Patterns(); len(got) != 3 || got[0] != "GET /a/{id}" {
		t.Errorf("patterns: %v", got)
	}
}

func nil2(http.ResponseWriter, *http.Request) {}
