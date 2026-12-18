package core

import (
	"strings"
	"testing"
	"time"
)

// V0.ephemeral-slot-notices: thawed slot.pause and slot.memory are ephemeral
// Next notices tied to the running turn/job. Ending the turn with no
// background work drops them so they never leak into a later unrelated turn.
func TestRunEndedDropsEphemeralSlotNotices(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		pause map[string]any
	}{
		{name: "undeclared-thawed", pause: map[string]any{"resumed": true, "work": true, "frozen": "30 s"}},
		{name: "job-thawed", pause: map[string]any{"resumed": true, "frozen": "1 min"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			th := feedThread()
			th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunStarted}, ct0)
			// Coalesce paused -> resumed on slot.pause, plus a slot.memory warning.
			th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotPause, Args: map[string]any{"paused": "memory: 5 % free"}}, ct0.Add(time.Second))
			th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotPause, Args: tc.pause}, ct0.Add(2*time.Second))
			th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotMemory, Args: SlotMemoryArgs{Why: "memory: 6 % free", Grew: 500_000_000}}, ct0.Add(3*time.Second))

			if len(th.Feed.Queue) != 2 {
				t.Fatalf("setup: expected 2 queued notices, got %+v", th.Feed.Queue)
			}

			// Turn finishes with no running background tasks.
			th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, ct0.Add(4*time.Second))
			// A later unrelated turn starts (e.g. Run card result or owner message).
			th, ns := take(t, th, FeedTake{At: AtTurn}, ct0.Add(5*time.Second))
			if len(ns) != 0 {
				t.Fatalf("stale notices leaked into later turn: %+v", ns)
			}
		})
	}
}

// V0.ephemeral-slot-notices: when a turn ends while background work still runs,
// the ephemeral slot notices stay for that background job.
func TestRunEndedKeepsEphemeralNoticesWhileBackgroundTaskRuns(t *testing.T) {
	t.Parallel()
	th := feedThread()
	th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunStarted}, ct0)
	started := ct0
	th.Tasks = []Task{{ID: "bg1", Type: "local_bash", Status: TaskRunning, Background: true, StartedAt: &started}}
	th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotPause, Args: map[string]any{"resumed": true, "work": true}}, ct0.Add(time.Second))
	th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotMemory, Args: SlotMemoryArgs{Why: "memory: 6 % free", Grew: 500_000_000}}, ct0.Add(2*time.Second))

	th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, ct0.Add(3*time.Second))
	if len(th.Feed.Queue) != 2 {
		t.Fatalf("background work still running, expected 2 notices kept, got %+v", th.Feed.Queue)
	}
}

// V0.ephemeral-slot-notices: kill, OOM, retry, and wake slot.pause notices are
// never dropped on run end or new slot admission.
func TestRunEndedKeepsKillOOMRetrySlotNotices(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{name: "killed", args: map[string]any{"killed": "make test"}, want: "Fyr killed your heavy job"},
		{name: "ended", args: map[string]any{"ended": "yarn check", "work": true}, want: "oomd"},
		{name: "oom", args: map[string]any{"oom": "job", "by": "kernel", "class": "make test"}, want: "killed for memory"},
		{name: "retry", args: map[string]any{"retry": true}, want: "Memory has recovered"},
		{name: "restarted-retry", args: map[string]any{"retry": true, "restarted": "memory short"}, want: "Fyr restarted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			th := feedThread()
			th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunStarted}, ct0)
			// Queue an ephemeral thaw first, then replace it with the kill/OOM/retry notice.
			th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotPause, Args: map[string]any{"resumed": true}}, ct0.Add(time.Second))
			th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotPause, Args: tc.args}, ct0.Add(2*time.Second))

			th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, ct0.Add(3*time.Second))
			n := queued(t, th, "slot.pause")
			if !strings.Contains(n.What, tc.want) {
				t.Fatalf("expected %q in %q", tc.want, n.What)
			}

			// A new slot grant must not drop the kill/OOM/retry notice either.
			th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotGranted, Args: "test"}, ct0.Add(4*time.Second))
			n = queued(t, th, "slot.pause")
			if !strings.Contains(n.What, tc.want) {
				t.Fatalf("after slot.granted: expected %q in %q", tc.want, n.What)
			}
		})
	}
}

// V0.ephemeral-slot-notices: admitting a new heavy job drops stale memory and
// thaw notices from a prior job before delivering the admission wake.
func TestSlotGrantedDropsPriorEphemeralSlotNotices(t *testing.T) {
	t.Parallel()
	th := feedThread()
	th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotPause, Args: map[string]any{"resumed": true}}, ct0)
	th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotMemory, Args: SlotMemoryArgs{Why: "memory: 6 % free", Grew: 500_000_000}}, ct0.Add(time.Second))
	th, _ = fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindSlotGranted, Args: "test"}, ct0.Add(2*time.Second))

	th, ns := take(t, th, FeedTake{At: AtIdle}, ct0.Add(3*time.Second))
	if len(ns) != 1 || !strings.Contains(ns[0].What, "Your test job is admitted now") {
		t.Fatalf("expected only admission notice, got %+v", ns)
	}
}
