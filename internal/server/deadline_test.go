// SPEC 0.5 V0.147: a stalled request answers 503 at its deadline and stays
// watched until its handler returns; the stream has no deadline.
package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/lockwatch"
)

func TestV147StalledRequestAnswers503(t *testing.T) {
	readDeadline = 100 * time.Millisecond
	defer func() { readDeadline = ReadDeadline }()
	release := make(chan struct{})
	returned := make(chan struct{})
	h := withDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/stream" {
			time.Sleep(200 * time.Millisecond)
			w.Write([]byte("streamed"))
			return
		}
		defer close(returned)
		<-release
	}))
	start := time.Now()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/load", nil))
	if rec.Code != http.StatusServiceUnavailable || time.Since(start) > 2*time.Second {
		t.Fatalf("%d after %s", rec.Code, time.Since(start))
	}
	watched := func() bool {
		for _, o := range lockwatch.Holders() {
			if o.Lock == "GET /api/load" {
				return true
			}
		}
		return false
	}
	if !watched() {
		t.Fatal("the stuck handler is no longer watched after its 503")
	}
	close(release)
	<-returned
	deadline := time.Now().Add(2 * time.Second)
	for watched() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if watched() {
		t.Fatal("still watched after it returned")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/stream", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "streamed") {
		t.Fatalf("the stream got a deadline: %d %q", rec.Code, rec.Body.String())
	}
}

func TestRouteDeadlinesAndStalledHeaders(t *testing.T) {
	// Verify default constants meet route invariants.
	if got := requestDeadline(httptest.NewRequest("GET", "/api/threads/t1/files?path=a.bin", nil)); got != 0 {
		t.Fatalf("GET /files deadline = %s, want 0 (streaming)", got)
	}
	if got := requestDeadline(httptest.NewRequest("POST", "/api/threads/t1/files/stat", nil)); got != WriteDeadline {
		t.Fatalf("POST /files/stat deadline = %s, want %s", got, WriteDeadline)
	}
	if got := requestDeadline(httptest.NewRequest("GET", "/api/threads/t1/pr", nil)); got < 35*time.Second {
		t.Fatalf("GET /pr deadline = %s, want >= 35s", got)
	}
	if got := requestDeadline(httptest.NewRequest("POST", "/api/search", nil)); got < 125*time.Second {
		t.Fatalf("POST /search deadline = %s, want >= 125s", got)
	}

	// Shorten deadlines to test runtime behavior behind Gzip.
	oldRead, oldWrite, oldPR, oldSearch := readDeadline, writeDeadline, prDeadline, searchDeadline
	readDeadline = 60 * time.Millisecond
	writeDeadline = 60 * time.Millisecond
	prDeadline = 250 * time.Millisecond
	searchDeadline = 250 * time.Millisecond
	t.Cleanup(func() {
		readDeadline, writeDeadline, prDeadline, searchDeadline = oldRead, oldWrite, oldPR, oldSearch
	})

	h := httpguard.Gzip(withDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/threads/t1/files":
			time.Sleep(120 * time.Millisecond)
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte("streamed-file"))
		case "/api/threads/t1/pr":
			time.Sleep(120 * time.Millisecond)
			api.WriteJSON(w, 200, map[string]any{"ok": true})
		case "/api/search":
			time.Sleep(120 * time.Millisecond)
			api.WriteJSON(w, 200, map[string]any{"hits": []any{}})
		default:
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
		}
	})))

	// Stalled GET returns uncompressed JSON 503 with X-Fyr-Stalled: 1 even with Accept-Encoding: gzip.
	req := httptest.NewRequest("GET", "/api/load", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("stalled GET code = %d, want 503", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("stalled GET Content-Type = %q, want application/json", ct)
	}
	if rec.Header().Get(api.StalledHeader) != "1" {
		t.Fatalf("stalled GET missing %s: 1", api.StalledHeader)
	}
	if ce := rec.Header().Get("Content-Encoding"); ce != "" {
		t.Fatalf("stalled GET must not be gzipped, got Content-Encoding=%q", ce)
	}
	if !strings.Contains(rec.Body.String(), `"code":"`+api.StalledCode+`"`) {
		t.Fatalf("stalled GET body = %q", rec.Body.String())
	}

	// Streaming /files passes readDeadline untouched.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/threads/t1/files", nil))
	if rec.Code != 200 || rec.Body.String() != "streamed-file" {
		t.Fatalf("GET /files: %d %q", rec.Code, rec.Body.String())
	}

	// /pr survives past readDeadline under prDeadline.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/threads/t1/pr", nil))
	if rec.Code != 200 {
		t.Fatalf("GET /pr: %d %q", rec.Code, rec.Body.String())
	}

	// /search survives past writeDeadline under searchDeadline.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/search", nil))
	if rec.Code != 200 {
		t.Fatalf("POST /search: %d %q", rec.Code, rec.Body.String())
	}
}
