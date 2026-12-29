package server

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/stream"
)

// V0.live-copy-own-write: the answer to a write carries a mark, and the stream
// carries that mark after the write's frames. A new stream begins with one.
func TestAWritesMarkFollowsItsFrames(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &Server{Engine: engine.New(st), BuildID: "b1"}
	hs := httptest.NewServer(s.LinkHandler(fakeGate{member: true}))
	t.Cleanup(func() { hs.CloseClientConnections(); hs.Close() })
	do := func(method, path, body string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, hs.URL+path, strings.NewReader(body))
		req.Header.Set("Fyr-Actor", goodActor)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("%s %s: %s", method, path, resp.Status)
		}
		return resp
	}
	live := do("GET", "/api/stream", "")
	defer live.Body.Close()
	sc := bufio.NewScanner(live.Body)
	next := func() (ev, data string) {
		t.Helper()
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				ev = v
			} else if v, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				return ev, v
			}
		}
		t.Fatalf("the stream ended: %v", sc.Err())
		return
	}
	if ev, _ := next(); ev != "hello" {
		t.Fatalf("first frame %s", ev)
	}
	if ev, _ := next(); ev != stream.FrameMark {
		t.Fatalf("second frame %s, want a mark", ev)
	}
	read := do("GET", "/api/state", "")
	read.Body.Close()
	if m := read.Header.Get(stream.MarkHeader); m != "" {
		t.Errorf("a read carries the mark %s", m)
	}
	resp := do("POST", "/api/command", fmt.Sprintf(`{"commandId":"c1","action":"project.create","args":{"name":"acme","folder":%q}}`, t.TempDir()))
	resp.Body.Close()
	want := fmt.Sprintf(`{"n":%s}`, resp.Header.Get(stream.MarkHeader))
	seen := false
	for {
		ev, data := next()
		if ev == stream.FrameProject && strings.Contains(data, "acme") {
			seen = true
		}
		if ev == stream.FrameMark {
			if data != want {
				t.Errorf("mark %s, the answer carried %s", data, want)
			}
			break
		}
	}
	if !seen {
		t.Error("the write's mark came before its project")
	}
}
