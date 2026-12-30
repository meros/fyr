package main

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/deploy"
)

// V0.update-waits-for-work: a shutdown that hangs still ends the process, with
// the code that makes the launcher start the next build.
func TestHardStopEndsAShutdownThatHangs(t *testing.T) {
	limit, exited := make(chan time.Time), make(chan int, 1)
	hardStop(limit, func() int { return deploy.ExitDeploy }, func(code int) { exited <- code })
	select {
	case <-exited:
		t.Fatal("ended before the limit")
	default:
	}
	limit <- time.Now()
	if code := <-exited; code != deploy.ExitDeploy {
		t.Fatalf("exit code %d", code)
	}
}
