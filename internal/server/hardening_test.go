package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/meros/fyr/internal/attach"
)

func TestSingleFilePreviewLargeHTMLSkipsZoom(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	att := &attach.Store{Dir: dir}
	// Create a single-file HTML preview larger than maxZoomPage.
	big := append([]byte("<!doctype html><html><body>"), bytes.Repeat([]byte("a"), maxZoomPage+1024)...)
	big = append(big, []byte("</body></html>")...)
	m, err := att.Save("big.html", "text/html", bytes.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Attach: att}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/previews/{id}", s.preview)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/previews/"+m.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200", rec.Code)
	}
	if rec.Body.Len() != len(big) {
		t.Fatalf("body len = %d, want %d (must not inject zoom script into oversized HTML)", rec.Body.Len(), len(big))
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestLegacyCounterPerServerRaceFree(t *testing.T) {
	t.Parallel()
	var s1, s2 Server
	h1 := withActor(actorPeer, "", &s1.legacyFronts, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	h2 := withActor(actorPeer, "", &s2.legacyFronts, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			h1.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil))
		}()
		go func() {
			defer wg.Done()
			h2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil))
		}()
	}
	wg.Wait()
	if got := s1.LegacyFronts(); got != 16 {
		t.Fatalf("s1.LegacyFronts() = %d, want 16", got)
	}
	if got := s2.LegacyFronts(); got != 16 {
		t.Fatalf("s2.LegacyFronts() = %d, want 16", got)
	}
}
