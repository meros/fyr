package deploy

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// #148 (fixed for decision 0029 S2's flake): a build that answered /healthz with an error and then stopped answering
// is reported by its answer, not by the connection error that came after it.
//
// V0.probe-health-port-reuse: the build "stops answering" by dropping each later connection while this test keeps
// holding its port. Closing the server freed the port, and a parallel test's server (the fake GitHub, which answers
// 404 page not found) could bind it, so the probe read that server's 404 as the build's last answer.
func TestProbeHealthReportsTheLastAnswer(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var answered atomic.Bool
	dropped := make(chan struct{}, 16)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if answered.CompareAndSwap(false, true) {
			http.Error(w, "the database does not answer", http.StatusServiceUnavailable)
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack() // then: the connection drops without an answer
		if err == nil {
			conn.Close()
		}
		select {
		case dropped <- struct{}{}:
		default:
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()
	// The probe stops when its context ends: end it once the probe has met a dropped connection after the answer, so no
	// wall-time budget decides whether the second request was made. The long timeout only ends a hung probe.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go func() {
		select {
		case <-dropped:
			cancel()
		case <-ctx.Done():
		}
	}()
	err = probeHealth(ctx, ln.Addr().String())
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatal("the probe never met the dropped connection after the answer")
	}
	if err == nil || !strings.Contains(err.Error(), "503") || !strings.Contains(err.Error(), "database") {
		t.Fatalf("%v", err)
	}
}
