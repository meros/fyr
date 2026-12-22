// SPEC 0.5 V0.147: the job tracker calls nothing out of itself under its
// lock, and GET /api/load answers while the pool or the tracker is busy.
package cgroup

import (
	"runtime"
	"testing"
	"time"
)

func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(d):
		buf := make([]byte, 1<<20)
		t.Fatalf("%s hung:\n%s", what, buf[:runtime.Stack(buf, true)])
	}
}
