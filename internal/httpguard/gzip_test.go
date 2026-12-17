package httpguard

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fullDuplexRecorder struct {
	*httptest.ResponseRecorder
	fullDuplex bool
}

func (r *fullDuplexRecorder) EnableFullDuplex() error {
	r.fullDuplex = true
	return nil
}

func TestGzWriterUnwrapEnablesResponseController(t *testing.T) {
	t.Parallel()
	rec := &fullDuplexRecorder{ResponseRecorder: httptest.NewRecorder()}
	var enableErr error
	h := Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enableErr = http.NewResponseController(w).EnableFullDuplex()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest("POST", "/api/threads/t1/forward/8080", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(rec, req)
	if enableErr != nil {
		t.Fatalf("EnableFullDuplex through Gzip: %v", enableErr)
	}
	if !rec.fullDuplex {
		t.Fatal("underlying ResponseWriter.EnableFullDuplex was not called")
	}
}

func TestGzipSkipsStalled503(t *testing.T) {
	t.Parallel()
	h := Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stalled" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set(StalledHeader, "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"ok":false,"code":"host-stalled"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":true}`)
	}))

	req := httptest.NewRequest("GET", "/stalled", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503", rec.Code)
	}
	if ce := rec.Header().Get("Content-Encoding"); ce != "" {
		t.Fatalf("stalled 503 must not be gzipped, got Content-Encoding=%q", ce)
	}
	if rec.Header().Get(StalledHeader) != "1" {
		t.Fatalf("missing %s header", StalledHeader)
	}
	if body := rec.Body.String(); body != `{"ok":false,"code":"host-stalled"}` {
		t.Fatalf("unexpected body: %q", body)
	}

	// Normal JSON 200 is still gzipped.
	req2 := httptest.NewRequest("GET", "/ok", nil)
	req2.Header.Set("Accept-Encoding", "gzip")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if ce := rec2.Header().Get("Content-Encoding"); ce != "gzip" {
		t.Fatalf("normal 200 Content-Encoding = %q, want gzip", ce)
	}
	gr, err := gzip.NewReader(rec2.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer gr.Close()
	got, err := io.ReadAll(gr)
	if err != nil || string(got) != `{"ok":true}` {
		t.Fatalf("gunzipped body = %q, err = %v", got, err)
	}
}
