package deploy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// the updater keeps of a compare only what it reads,
// and a 304 still answers from what it kept.
func TestCompareKeepsOnlyWhatItReads(t *testing.T) {
	patch := strings.Repeat("+ a line of a big diff\n", 20000) // ~460 kB of files the updater never reads
	var calls, notModified atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		calls.Add(1)
		if q.Header.Get("If-None-Match") == `"v1"` {
			notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprintf(w, `{"status":"ahead","ahead_by":2,"total_commits":2,"commits":[{"sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","commit":{"message":"First\n\nbody"}},{"sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","commit":{"message":"Second"}}],"files":[{"filename":"x.go","patch":%q}]}`, patch)
	}))
	defer srv.Close()
	r := &Releases{API: srv.URL, Web: srv.URL, HTTP: srv.Client(), Repo: "acme/app"}

	for i := 0; i < 2; i++ {
		r.cmps = nil // ask GitHub, not the kept answer
		cs, total, err := r.Changes(context.Background(), "base", "head")
		if err != nil {
			t.Fatal(err)
		}
		if total != 2 || len(cs) != 2 {
			t.Fatalf("call %d: %d changes of %d", i, len(cs), total)
		}
		r.cmps = nil
		if !r.Contains(context.Background(), "head", "base") {
			t.Fatalf("call %d: head does not contain base", i)
		}
	}
	if notModified.Load() < 3 {
		t.Fatalf("%d of %d calls were conditional 304s", notModified.Load(), calls.Load())
	}
	r.state.mu.Lock()
	defer r.state.mu.Unlock()
	if len(r.state.etags) != 1 {
		t.Fatalf("%d answers kept", len(r.state.etags))
	}
	for u, e := range r.state.etags {
		if len(e.body) > 1024 || strings.Contains(string(e.body), "files") {
			t.Fatalf("kept %d bytes for %s: %.200s", len(e.body), u, e.body)
		}
	}
}
