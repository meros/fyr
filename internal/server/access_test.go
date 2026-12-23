package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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

// V0.access-classes (decision 0042 rule 2): the routes the gate reads
// classes from (Routes) are the routes a host with every optional part
// serves, with the same classes, and a host with fewer parts serves some of
// them with the same classes.
func TestRoutesAreTheFullHostsRoutes(t *testing.T) {
	t.Parallel()
	want := Routes().Routes()
	if got := allRoutes().routes(true).Routes(); !slices.Equal(got, want) {
		t.Errorf("a full host serves\n%v\nRoutes are\n%v", got, want)
	}
	for _, r := range (&Server{}).routes(false).Routes() {
		if !slices.Contains(want, r) {
			t.Errorf("a bare host serves %v, which Routes do not have", r)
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

// V0.readonly-client (decision 0042 3.2, 3.3): a host refuses a read-only
// client's write when its front says access=read, and also when the roster
// says the client is read-only and its front says nothing: a front that
// forgot is refused, not believed. Reads and its own view are served; a
// refused write changes no record.
func TestTheHostRefusesAReadOnlyClientsWrites(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := engine.New(st)
	s := &Server{Engine: e, BuildID: "b1", ID: "HOST-0000-0000-0000"}
	created := e.Command(api.Cmd{CommandID: "c0", Action: "thread.create", Args: core.Args{"cwd": t.TempDir(), "text": "hello", "profile": "claude"}})
	if !created.OK {
		t.Fatalf("create: %+v", created)
	}
	id := created.ThreadID
	const said = "v=1; kind=device; id=dev_x; how=tailnet; access=read"
	const silent = "v=1; kind=device; id=dev_x; how=tailnet"
	ways := map[string]struct {
		h     http.Handler
		actor string
	}{
		"the pipe, the front says so":     {s.PipeHandler(), said},
		"a link, the front says so":       {s.LinkHandler(fakeGate{member: true}), said},
		"a link, only the roster says so": {s.LinkHandler(fakeGate{member: true, readOnly: map[string]bool{"dev_x": true}}), silent},
	}
	events := func() int {
		evs, err := e.Events(id, 0, 10000)
		if err != nil {
			t.Fatal(err)
		}
		return len(evs)
	}
	for name, way := range ways {
		send := func(method, path, body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Host = "100.64.0.1:7778"
			r.Header.Set("Fyr-Actor", way.actor)
			r.Header.Set("X-Fyr", "1")
			w := httptest.NewRecorder()
			way.h.ServeHTTP(w, r)
			return w
		}
		before := events()
		for _, c := range [][3]string{
			{"POST", "/api/command", `{"commandId":"w1","action":"thread.send","threadId":"` + id + `","args":{"text":"no"}}`},
			{"POST", "/api/command", `{"commandId":"w2","action":"thread.archive","threadId":"` + id + `"}`},
			{"POST", "/api/search", `{"q":"x"}`},
			{"POST", "/api/threads/" + id + "/forward/3000", ``},
			{"POST", "/api/fs/mkdir", `{}`},
		} {
			if w := send(c[0], c[1], c[2]); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"locked":true`) {
				t.Errorf("%s: %s %s: %d %s (want 403 locked)", name, c[0], c[1], w.Code, w.Body)
			}
		}
		if n := events(); n != before {
			t.Errorf("%s: a refused write changed the thread (%d events, %d before)", name, n, before)
		}
		for _, c := range [][3]string{
			{"GET", "/api/threads/" + id, ""},
			{"POST", "/api/command", `{"commandId":"v-` + name + `","action":"thread.markSeen","threadId":"` + id + `"}`},
		} {
			if w := send(c[0], c[1], c[2]); w.Code != 200 {
				t.Errorf("%s: %s %s: %d %s", name, c[0], c[1], w.Code, w.Body)
			}
		}
	}
	// A full client on the same link is served.
	r := httptest.NewRequest("POST", "/api/command", strings.NewReader(`{"commandId":"f1","action":"thread.rename","threadId":"`+id+`","args":{"title":"full"}}`))
	r.Host = "100.64.0.1:7778"
	r.Header.Set("Fyr-Actor", "v=1; kind=device; id=dev_y; how=tailnet")
	r.Header.Set("X-Fyr", "1")
	w := httptest.NewRecorder()
	s.LinkHandler(fakeGate{member: true, readOnly: map[string]bool{"dev_x": true}}).ServeHTTP(w, r)
	if w.Code == http.StatusForbidden {
		t.Errorf("a full client was refused: %s", w.Body)
	}
}
