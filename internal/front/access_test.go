package front

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/session"
)

// V0.access-classes (decision 0042 rule 2): the routes the lock gate reads
// classes from (Routes) are the routes a front with every optional part
// serves, with the same classes.
func TestRoutesAreTheFullFrontsRoutes(t *testing.T) {
	t.Parallel()
	a, err := session.Open(&memKV{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := New(Options{ID: "FRNT-0000-0000-0000", Name: "front", Auth: a, Store: &memKV{}, Push: &fakePush{},
		Peer: &peer.Env{}, WellKnown: func() peer.WellKnown { return peer.WellKnown{} },
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>Fyr</title>")}}}, nil)
	if got, want := f.mux().Routes(), Routes().Routes(); !slices.Equal(got, want) {
		t.Errorf("a full front serves\n%v\nRoutes are\n%v", got, want)
	}
}

// routes.golden (internal/access) lists the class of every route of the host
// and of the front, as they are registered. It is what a security review
// reads: a change of a route or of its class shows there.
func TestRoutesGolden(t *testing.T) {
	t.Parallel()
	const golden = "../access/routes.golden"
	got := access.Listing(server.Routes().Routes(), Routes().Routes())
	if *updateGolden {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("internal/access/routes.golden differs from the routes the host and the front register. "+
			"Review every changed class (a write or trust route a read-only client may now call is a hole), "+
			"then run go test ./internal/front -run TestRoutesGolden -update and commit the file.\n%s", got)
	}
}

// V0.access-classes (decision 0042 rule 2): a request no route serves is
// write, and the method decides nothing: a POST can be a read.
func TestWhatNoRouteServesIsWrite(t *testing.T) {
	t.Parallel()
	host := server.Routes()
	f := &Front{opt: Options{HostRoutes: host}}
	for _, c := range []struct {
		got, want access.Class
		what      string
	}{
		{host.Class("GET", "/api/state"), access.Read, "the state"},
		{host.Class("POST", "/api/threads/t_1/files/stat"), access.Read, "a POST that reads"},
		{host.Class("POST", "/api/board/visit"), access.View, "a POST that changes the view"},
		{host.Class("POST", "/api/command"), access.ByKind, "a command"},
		{host.Class("GET", "/api/command"), access.Write, "a method the route does not take"},
		{host.Class("PUT", "/api/state"), access.Write, "another method on a read's path"},
		{host.Class("GET", "/api/nothing/here"), access.Write, "a route nobody classified"},
		{f.routeAccess("POST", "/api/front/push/prefs"), access.View, "this device's push prefs"},
		{f.routeAccess("POST", "/api/front/peer/join"), access.Trust, "joining an install"},
		{f.routeAccess("POST", "/api/front/auth/readonly"), access.Trust, "a read-only switch"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %s (want %s)", c.what, c.got, c.want)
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
	f := &Front{opt: Options{HostRoutes: server.Routes()}}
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
		if got := f.routeAccess(c.method, c.path); got != c.want {
			t.Errorf("%s %s: %s (want %s)", c.method, c.path, got, c.want)
		}
	}
	_ = http.MethodGet
}
