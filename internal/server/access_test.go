package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/attach"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/store"
)

// allRoutes is a server with every optional route on: the patterns are what
// the test walks, so no handler is called.
func allRoutes() *Server {
	return &Server{
		Attach:    &attach.Store{},
		FS:        &hostfs.FS{},
		Providers: &fakeProviders{},
		MCP:       http.NotFoundHandler(),
	}
}

// V0.access-classes (decision 0042 rule 2): every route of the host has a
// class in the one table, and the table names no route the host does not
// have.
func TestEveryHostRouteHasAClass(t *testing.T) {
	t.Parallel()
	table := access.HostRoutes()
	got := allRoutes().RoutePatterns()
	for _, p := range got {
		if _, ok := table[p]; !ok {
			t.Errorf("the host's route %q has no class in internal/access: add it as read, view or write", p)
		}
	}
	for p := range table {
		if !slices.Contains(got, p) {
			t.Errorf("internal/access names %q, which the host does not serve", p)
		}
	}
}

// V0.access-classes, 0042 Amendment 1 (5): an install the owner switched off
// on this host reads and changes its own view, by the class of the route and
// of the command, not by the HTTP method. A write is 403 and changes no
// record.
func TestTheDriveSwitchGoesByClass(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := engine.New(st)
	s := &Server{Engine: e, BuildID: "b1"}
	created := e.Command(api.Cmd{CommandID: "c0", Action: "thread.create", Args: core.Args{"cwd": t.TempDir(), "text": "hello", "profile": "claude"}})
	if !created.OK {
		t.Fatalf("create: %+v", created)
	}
	id := created.ThreadID
	off := s.LinkHandler(fakeGate{member: true, noDrive: true})
	send := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "100.64.0.1:7778"
		r.Header.Set("Fyr-Actor", goodActor)
		r.Header.Set("X-Fyr", "1")
		w := httptest.NewRecorder()
		off.ServeHTTP(w, r)
		return w
	}
	events := func() int {
		evs, err := e.Events(id, 0, 10000)
		if err != nil {
			t.Fatal(err)
		}
		return len(evs)
	}
	type call struct {
		name, method, path, body string
		want                     int
	}
	before := events()
	for _, c := range []call{
		{"a write command", "POST", "/api/command", `{"commandId":"c2","action":"thread.send","threadId":"` + id + `","args":{"text":"no"}}`, 403},
		{"a command nobody classified", "POST", "/api/command", `{"commandId":"c3","action":"thread.newThing","threadId":"` + id + `"}`, 403},
		{"a write route", "POST", "/api/search", `{"q":"x"}`, 403},
		{"a forward", "POST", "/api/threads/" + id + "/forward/3000", ``, 403},
	} {
		if w := send(c.method, c.path, c.body); w.Code != c.want {
			t.Errorf("%s: %d (want %d) %s", c.name, w.Code, c.want, w.Body)
		} else if !strings.Contains(w.Body.String(), "does not take commands from that install") {
			t.Errorf("%s: the refusal does not say why: %s", c.name, w.Body)
		}
	}
	if n := events(); n != before {
		t.Errorf("a refused write changed the thread: %d events, %d before", n, before)
	}
	for _, c := range []call{
		{"a read", "GET", "/api/threads/" + id, "", 200},
		{"a read by POST", "POST", "/api/threads/" + id + "/files/stat", `{"paths":[]}`, 200},
		{"a view command", "POST", "/api/command", `{"commandId":"c1","action":"thread.markSeen","threadId":"` + id + `"}`, 200},
		{"a view route", "POST", "/api/board/visit", `{}`, 200},
	} {
		if w := send(c.method, c.path, c.body); w.Code != c.want {
			t.Errorf("%s: %d (want %d) %s", c.name, w.Code, c.want, w.Body)
		}
	}
}
