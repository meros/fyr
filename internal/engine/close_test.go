package engine

import (
	"testing"
	"time"
)

// V0.update-waits-for-work: a background job that ignores the cancel does not
// keep the old process: Close returns once its limit ends.
func TestCloseReturnsWhenAJobIgnoresTheCancel(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	block := make(chan struct{})
	started, ended := make(chan struct{}), make(chan struct{})
	h.e.goBG(func() { defer close(ended); close(started); <-block })
	<-started
	limit := make(chan time.Time)
	h.e.closeLimit = func() <-chan time.Time { return limit }
	done := make(chan struct{})
	go func() { h.e.Close(); close(done) }()
	limit <- time.Now() // Close waits for the job or for this
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited for the job past its limit")
	}
	close(block)
	<-ended
}
