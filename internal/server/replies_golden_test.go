package server

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/store"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/*.golden from what the handlers answer now")

// goldenReply is one request and the bytes its answer must keep.
type goldenReply struct {
	name, method, path, body string
	hdr                      map[string]string
}

// TestReplyBytesGolden pins the status, content type and body of the host
// routes' answers, success and every error path, byte for byte: the web
// client and the fyr CLI read `ok` and `error`, so a refactor of how the
// handlers write them must not move a byte. Run with -update to rewrite
// testdata/replies.golden after a change that means to change them.
func TestReplyBytesGolden(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := engine.New(st)
	home, _ := filepath.EvalSymlinks(t.TempDir())
	os.MkdirAll(filepath.Join(home, "acme"), 0o755)
	s := &Server{Engine: e, BuildID: "b1", FS: &hostfs.FS{Home: home}}
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)

	r := e.Command(api.Cmd{CommandID: "c1", Action: "thread.create", Args: core.Args{"cwd": filepath.Join(home, "acme"), "text": "x", "profile": "claude"}})
	if !r.OK {
		t.Fatalf("create: %+v", r)
	}
	id := r.ThreadID
	post := map[string]string{"X-Fyr": "1"}
	cases := []goldenReply{
		{name: "thread: no such thread", method: "GET", path: "/api/threads/nope"},
		{name: "events/seq: not a number", method: "GET", path: "/api/threads/nope/events/abc"},
		{name: "events/seq: no such event", method: "GET", path: "/api/threads/" + id + "/events/9999"},
		{name: "changes: no such thread", method: "GET", path: "/api/threads/nope/changes"},
		{name: "files/stat: no such thread", method: "POST", path: "/api/threads/nope/files/stat", body: `{}`, hdr: post},
		{name: "files/stat: bad JSON", method: "POST", path: "/api/threads/" + id + "/files/stat", body: `{`, hdr: post},
		{name: "files/stat: too many paths", method: "POST", path: "/api/threads/" + id + "/files/stat", body: `{"paths":["` + strings.Repeat(`a","`, maxStatPaths) + `a"]}`, hdr: post},
		{name: "files/stat: none", method: "POST", path: "/api/threads/" + id + "/files/stat", body: `{"paths":["none.txt"]}`, hdr: post},
		{name: "ports: no such thread", method: "GET", path: "/api/threads/nope/ports"},
		{name: "forward: no such thread", method: "POST", path: "/api/threads/nope/forward/80", hdr: post},
		{name: "forward: not the thread's port", method: "POST", path: "/api/threads/" + id + "/forward/1", hdr: post},
		{name: "pr: no such thread", method: "GET", path: "/api/threads/nope/pr"},
		{name: "pr: no PR", method: "GET", path: "/api/threads/" + id + "/pr"},
		{name: "pr: not linked", method: "GET", path: "/api/threads/" + id + "/pr?pr=https://example.com/acme/x/pull/1"},
		{name: "handover plan: no such thread", method: "GET", path: "/api/threads/nope/handover"},
		{name: "handover plan: adopt", method: "GET", path: "/api/threads/" + id + "/handover"},
		{name: "handover export: unsupported", method: "POST", path: "/api/threads/nope/handover/export", hdr: post},
		{name: "handover export: bad JSON", method: "POST", path: "/api/threads/nope/handover/export", body: `{`, hdr: post},
		{name: "handover import: unsupported", method: "POST", path: "/api/threads/handover/import", body: `{}`, hdr: post},
		{name: "commands: no such thread", method: "GET", path: "/api/threads/nope/commands"},
		{name: "focus: bad JSON", method: "POST", path: "/api/threads/nope/focus", body: `nope`, hdr: post},
		{name: "focus: no device", method: "POST", path: "/api/threads/nope/focus", body: `{}`, hdr: post},
		{name: "focus: no such thread", method: "POST", path: "/api/threads/nope/focus", body: `{"device":"d"}`, hdr: post},
		{name: "focus: ok", method: "POST", path: "/api/threads/" + id + "/focus", body: `{"device":"d"}`, hdr: post},
		{name: "command: bad JSON", method: "POST", path: "/api/command", body: `{`, hdr: post},
		{name: "command: body too large", method: "POST", path: "/api/command", body: `"` + strings.Repeat("a", 64<<20) + `"`, hdr: post},
		{name: "search: bad JSON", method: "POST", path: "/api/search", body: `{`, hdr: post},
		{name: "search: body too large", method: "POST", path: "/api/search", body: `{"query":"` + strings.Repeat("a", 1<<20) + `"}`, hdr: post},
		{name: "search: no model", method: "POST", path: "/api/search", body: `{"query":"x"}`, hdr: post},
		{name: "usage: bad query", method: "GET", path: "/api/usage?from=x"},
		{name: "usage: none", method: "GET", path: "/api/usage"},
		{name: "usage/overhead: groups", method: "GET", path: "/api/usage/overhead?group=day"},
		{name: "usage/overhead: bad query", method: "GET", path: "/api/usage/overhead?from=x"},
		{name: "usage/quota: none", method: "GET", path: "/api/usage/quota"},
		{name: "project icon: too large", method: "POST", path: "/api/projects/p1/icon", body: strings.Repeat("a", 2<<20+1), hdr: post},
		{name: "fs/list: outside home", method: "GET", path: "/api/fs/list?path=/etc"},
		{name: "fs/mkdir: bad JSON", method: "POST", path: "/api/fs/mkdir", body: `{`, hdr: post},
		{name: "fs/mkdir: outside home", method: "POST", path: "/api/fs/mkdir", body: `{"parent":"/etc","name":"x"}`, hdr: post},
		{name: "fs/mkdir: ok", method: "POST", path: "/api/fs/mkdir", body: `{"parent":"` + home + `","name":"made"}`, hdr: post},
	}
	var out strings.Builder
	for _, c := range cases {
		resp := do(t, c.method, hs.URL+c.path, "", c.hdr, c.body)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		writeGolden(&out, c.name, resp.StatusCode, resp.Header.Get("Content-Type"), strings.ReplaceAll(string(b), home, "$HOME"))
	}

	// withActor's refusals (the pipe and the peer listener).
	pipe := withActor(actorPipe, "SELF-0000-0000-0000", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	link := func(g PeerGate) http.Handler {
		probe := withActor(actorLink, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			probe.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), linkKey{}, linkInfo{"THEM-0000-0000-0000", g})))
		})
	}
	for _, c := range []struct {
		name  string
		h     http.Handler
		actor string
	}{
		{"actor: missing", pipe, ""},
		{"actor: malformed", pipe, "kind=device"},
		{"actor: signed out", pipe, "v=1; kind=device; id=anonymous; how=none"},
		{"actor: local over a link", link(fakeGate{}), "v=1; kind=local; id=x; how=local"},
		{"actor: revoked device", link(fakeGate{revoked: map[string]bool{"dev_x": true}}), goodActor},
		{"actor: unknown device", link(fakeGate{}), "v=1; kind=device; id=dev_y; how=tailnet"},
	} {
		hdr := map[string]string{}
		if c.actor != "" {
			hdr["Fyr-Actor"] = c.actor
		}
		w := serveReq(c.h, "GET", "/api/profiles", hdr)
		writeGolden(&out, c.name, w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	checkGolden(t, "testdata/replies.golden", out.String())
}

func writeGolden(out *strings.Builder, name string, status int, ct, body string) {
	fmt.Fprintf(out, "== %s\n%d %s\n%s", name, status, ct, body)
	if !strings.HasSuffix(body, "\n") {
		out.WriteString("\n")
	}
}

func checkGolden(t *testing.T, path, got string) {
	t.Helper()
	if *updateGolden {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := 0; i < len(gl) || i < len(wl); i++ {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Errorf("%s line %d:\n got  %q\n want %q", path, i+1, g, w)
				return
			}
		}
	}
}
