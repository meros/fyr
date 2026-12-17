package server

import (
	"bytes"
	"context"
	"io"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/lockwatch"
)

// SPEC 0.5 V0.147: every request but the long-lived ones runs with a
// deadline. Past it the client gets 503 instead of hanging; the handler's
// goroutine runs on, watched, so the stall dump names it.
const (
	// ReadDeadline is a GET's deadline.
	ReadDeadline = 10 * time.Second
	// WriteDeadline is any other method's: a command may wait for its
	// effect (a merge, a deploy's start).
	WriteDeadline = 60 * time.Second
	// PRDeadline bounds GET /api/threads/{id}/pr (30 s gh timeout + slack).
	PRDeadline = 35 * time.Second
	// SearchDeadline bounds POST /api/search (120 s client timeout + slack).
	SearchDeadline = 125 * time.Second
)

// longLived are the routes with no deadline: the stream, the agents' MCP
// calls, files and previews of any size, a forwarded connection.
func longLived(r *http.Request) bool {
	p := r.URL.Path
	return p == "/api/stream" || p == "/mcp" || strings.HasPrefix(p, "/mcp/") ||
		strings.HasPrefix(p, "/api/attachments") || strings.HasPrefix(p, "/api/previews/") ||
		strings.HasPrefix(p, "/api/updates/") ||
		strings.HasSuffix(p, "/handover/export") || p == "/api/threads/handover/import" ||
		forwardPath(p) ||
		((r.Method == http.MethodGet || r.Method == http.MethodHead) && threadSubpath(p, "files"))
}

// forwardPath: a forwarded connection (V0.forwarded-ports) lives as long as
// the browser keeps it.
func forwardPath(p string) bool {
	rest, ok := strings.CutPrefix(p, "/api/threads/")
	if !ok {
		return false
	}
	_, rest, ok = strings.Cut(rest, "/")
	return ok && strings.HasPrefix(rest, "forward/")
}

// threadSubpath reports whether p is /api/threads/{id}/<subpath>.
func threadSubpath(p, subpath string) bool {
	rest, ok := strings.CutPrefix(p, "/api/threads/")
	if !ok {
		return false
	}
	id, rest, ok := strings.Cut(rest, "/")
	return ok && id != "" && rest == subpath
}

// DeadlineBody is the 503's body past a deadline. Its code, host-stalled,
// tells a front that the host is stuck, not gone (V0.181): the front marks it
// offline and serves its cached state until it answers again.
const DeadlineBody = `{"ok":false,"error":"Fyr did not answer in time: it is busy or stuck; the stall is logged","code":"` + api.StalledCode + `"}`

// WriteDeadline503 answers as a request past its deadline does.
func WriteDeadline503(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set(api.StalledHeader, "1")
	w.WriteHeader(http.StatusServiceUnavailable)
	io.WriteString(w, DeadlineBody)
}

// readDeadline, writeDeadline, prDeadline and searchDeadline are the deadlines
// in use; tests shorten them.
var (
	readDeadline   = ReadDeadline
	writeDeadline  = WriteDeadline
	prDeadline     = PRDeadline
	searchDeadline = SearchDeadline
)

// requestDeadline returns the deadline for r, or 0 for long-lived/streaming routes.
func requestDeadline(r *http.Request) time.Duration {
	switch {
	case longLived(r):
		return 0
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && threadSubpath(r.URL.Path, "pr"):
		return prDeadline
	case r.Method == http.MethodPost && r.URL.Path == "/api/search":
		return searchDeadline
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		return readDeadline
	default:
		return writeDeadline
	}
}

// withDeadline wraps next as V0.147 says, with route-appropriate deadlines and
// an explicit JSON + X-Fyr-Stalled 503 on timeout.
func withDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := requestDeadline(r)
		if limit <= 0 {
			next.ServeHTTP(w, r)
			return
		}
		serveWithDeadline(w, r, next, limit)
	})
}

func serveWithDeadline(w http.ResponseWriter, r *http.Request, next http.Handler, limit time.Duration) {
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()

	tw := &deadlineWriter{h: make(http.Header)}
	panicChan := make(chan any, 1)
	done := make(chan struct{})
	go func() {
		defer func() {
			if p := recover(); p != nil {
				panicChan <- p
			}
		}()
		// The watch ends when the handler returns, not at the 503: a handler
		// still stuck past its deadline is what the dump must show.
		stopWatch := lockwatch.Start(r.Method+" "+r.URL.Path, limit)
		defer stopWatch()
		next.ServeHTTP(tw, r.WithContext(ctx))
		close(done)
	}()

	select {
	case p := <-panicChan:
		panic(p)
	case <-done:
		tw.mu.Lock()
		defer tw.mu.Unlock()
		dst := w.Header()
		maps.Copy(dst, tw.h)
		code := tw.code
		if !tw.wroteHeader {
			code = http.StatusOK
		}
		b := tw.wbuf.Bytes()
		if dst.Get("Content-Type") == "" && len(b) > 0 && code != http.StatusNoContent && code != http.StatusNotModified && dst.Get("Transfer-Encoding") == "" {
			dst.Set("Content-Type", http.DetectContentType(b))
		}
		w.WriteHeader(code)
		if len(b) > 0 {
			_, _ = w.Write(b)
		}
	case <-ctx.Done():
		tw.mu.Lock()
		defer tw.mu.Unlock()
		tw.timedOut = true
		if r.Context().Err() != nil {
			// Client cancelled before our deadline: do not mark the host stalled.
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		WriteDeadline503(w)
	}
}

type deadlineWriter struct {
	mu          sync.Mutex
	h           http.Header
	wbuf        bytes.Buffer
	code        int
	wroteHeader bool
	timedOut    bool
}

func (tw *deadlineWriter) Header() http.Header { return tw.h }

func (tw *deadlineWriter) WriteHeader(code int) {
	tw.mu.Lock()
	defer tw.mu.Unlock()
	if tw.timedOut || tw.wroteHeader {
		return
	}
	tw.code = code
	tw.wroteHeader = true
}

func (tw *deadlineWriter) Write(p []byte) (int, error) {
	tw.mu.Lock()
	defer tw.mu.Unlock()
	if tw.timedOut {
		return 0, http.ErrHandlerTimeout
	}
	if !tw.wroteHeader {
		tw.code = http.StatusOK
		tw.wroteHeader = true
	}
	return tw.wbuf.Write(p)
}
