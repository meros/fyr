package main

import (
	"testing"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/front"
)

// V0.owner-host-busy: a thread in a turn or starting one is a run; a thread
// with a background task or a held job is a task, counted once.
func TestCountBusy(t *testing.T) {
	got := countBusy(map[string]agent.SessionState{
		"t1": {Live: true, TurnLive: true},
		"t2": {Starting: true},
		"t3": {Live: true, BG: 2},
		"t4": {Live: true}, // idle between turns
	}, []string{"t3", "t5"})
	if want := (front.HostBusy{Runs: 2, Tasks: 2}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := countBusy(nil, nil); got != (front.HostBusy{}) {
		t.Fatalf("idle host: %+v", got)
	}
}
