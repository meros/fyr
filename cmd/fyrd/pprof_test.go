package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// V0.fyrd-pprof: the profiler answers on a socket only its owner can open.
func TestPprofSocketServesHeapToOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	l := listenPprof(dir)
	if l == nil {
		t.Fatal("no listener")
	}
	srvs := &servers{}
	srvs.serve(l, pprofHandler())
	defer srvs.close()

	path := filepath.Join(dir, pprofSocket)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v, want 0600", st.Mode().Perm())
	}
	c := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}}
	resp, err := c.Get("http://x/debug/pprof/heap?debug=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "heap profile") {
		t.Fatalf("status %d body %.200q", resp.StatusCode, b)
	}
	// A stale socket from a previous run is replaced, not an error.
	srvs.close()
	if l2 := listenPprof(dir); l2 == nil {
		t.Fatal("a stale socket blocked the next listen")
	} else {
		l2.Close()
	}
}
