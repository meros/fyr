package front

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/session"
)

// V0.access-classes (decision 0042 rule 2): every route of the front, with
// every optional part on, has a class in the one table, and the table names
// no route the front does not have.
func TestEveryFrontRouteHasAClass(t *testing.T) {
	t.Parallel()
	a, err := session.Open(&memKV{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := New(Options{ID: "FRNT-0000-0000-0000", Name: "front", Auth: a, Store: &memKV{}, Push: &fakePush{},
		Peer: &peer.Env{}, WellKnown: func() peer.WellKnown { return peer.WellKnown{} },
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>Fyr</title>")}}}, nil)
	table := access.FrontRoutes()
	got := f.RoutePatterns()
	for _, p := range got {
		if _, ok := table[p]; !ok {
			t.Errorf("the front's route %q has no class in internal/access: add it as read, view or write", p)
		}
	}
	for p := range table {
		if !slices.Contains(got, p) {
			t.Errorf("internal/access names %q, which the front does not serve", p)
		}
	}
}

// V0.access-classes: the front's own commands are the ones its command route
// takes, and each has a class.
func TestEveryFrontCommandHasAClass(t *testing.T) {
	t.Parallel()
	table := access.Kinds()
	for _, k := range frontKinds {
		if _, ok := table[k]; !ok {
			t.Errorf("the front's command %q has no class in internal/access", k)
		}
	}
	for k := range table {
		if strings.HasPrefix(k, "front.") && !slices.Contains(frontKinds, k) {
			t.Errorf("internal/access names %q, which is not a front command", k)
		}
	}
	f := New(Options{ID: "FRNT-0000-0000-0000", Name: "front", Store: &memKV{}}, nil)
	h := f.mux()
	not := func(action string) bool {
		b, _ := json.Marshal(map[string]any{"commandId": "c1", "action": action, "args": map[string]any{}})
		r := httptest.NewRequest("POST", "/api/front/command", bytes.NewReader(b))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return strings.Contains(w.Body.String(), "is not a front command")
	}
	for _, k := range frontKinds {
		if not(k) {
			t.Errorf("%q is listed as a front command, and the route does not take it", k)
		}
	}
	if !not("front.somethingNew") {
		t.Error("the route took a command that is not listed")
	}
}

// V0.access-classes: a browser's call to the front has the class of its
// route; a host's call through the front has the class of the host's route.
func TestTheClassOfACall(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		method, path string
		want         access.Class
	}{
		{"GET", "/api/front/state", access.Read},
		{"POST", "/api/front/presence", access.View},
		{"POST", "/api/front/forward", access.Write},
		{"GET", "/forward/open", access.Write},
		{"POST", "/api/front/auth/revoke", access.Trust},
		{"POST", "/api/front/command", access.ByKind},
		{"GET", "/api/h/HOST-0000-0000-0000/threads/t_1", access.Read},
		{"POST", "/api/h/HOST-0000-0000-0000/threads/t_1/focus", access.View},
		{"POST", "/api/h/HOST-0000-0000-0000/threads/t_1/forward/3000", access.Write},
		{"POST", "/api/h/HOST-0000-0000-0000/command", access.ByKind},
		{"POST", "/api/h/HOST-0000-0000-0000/something/new", access.Write},
		{"DELETE", "/api/h/HOST-0000-0000-0000/threads/t_1", access.Write},
		{"GET", "/index.html", access.Read},
	} {
		if got := routeAccess(c.method, c.path); got != c.want {
			t.Errorf("%s %s: %s (want %s)", c.method, c.path, got, c.want)
		}
	}
	_ = http.MethodGet
}
