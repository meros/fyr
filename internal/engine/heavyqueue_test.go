// V0.heavy-queue: every heavy job that waits for, runs under or was stopped by Fyr is one entry of one queue, in one
// order, and the owner's Run now and Cancel act on it.
package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/guard/resource"
)

func queueOf(e *Engine) map[string]resource.QueueEntry {
	m := map[string]resource.QueueEntry{}
	for _, q := range e.HeavyQueue() {
		m[q.Thread] = q
	}
	return m
}

func heavyCmd(e *Engine, id, thread, action string) api.Reply {
	return e.Command(api.Cmd{CommandID: id, Action: hostkinds.KindHeavyQueue, Args: map[string]any{"thread": thread, "action": action}})
}

func TestHeavyQueueRunningAndQueuedInOneOrder(t *testing.T) {
	t.Parallel()
	e, now, a, b := heavyEngine(t, 1)
	c := bareThread(t, e)
	running(e, c)
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"}); r != "" {
		t.Fatal(r)
	}
	setClock(now, now.Add(time.Second))
	e.HeavyGate(HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "b1"})
	setClock(now, now.Add(time.Second))
	e.HeavyGate(HeavyCall{Thread: c, Class: "make check", ToolUse: "c1"})
	q := queueOf(e)
	if q[a].State != resource.QueueRunning || q[a].Class != "make test" || q[a].Place != 0 {
		t.Fatalf("a: %+v", q[a])
	}
	if q[b].State != resource.QueueQueued || q[b].Place != 1 || q[b].Class != "go test ./..." || q[b].Why == "" {
		t.Fatalf("b: %+v", q[b])
	}
	if q[c].State != resource.QueueQueued || q[c].Place != 2 {
		t.Fatalf("c: %+v", q[c])
	}
	// A waiting entry's thread is waiting, never finished.
	for _, id := range []string{b, c} {
		if th, _ := e.Thread(id); !th.SlotQueued {
			t.Fatalf("%s is not shown as waiting", id)
		}
	}
}

func TestHeavyQueueHeldPausedAndKilled(t *testing.T) {
	t.Parallel()
	e, now, a, b, _, free := slotEngine(t)
	r := useRerun(t, e, "make test")
	r.wall = 3 * time.Minute
	e.Tick() // memory short: b's short rerunnable job is killed and held for its rerun
	q := queueOf(e)
	if q[b].State != resource.QueueKilled || q[b].Class != "make test" || q[b].Place != 1 {
		t.Fatalf("killed: %+v", q[b])
	}
	if q[a].State != resource.QueueRunning && q[a].State != resource.QueuePaused {
		t.Fatalf("a: %+v", q[a])
	}
	// A learned command of a new thread is held at the gate while memory is short.
	c := bareThread(t, e)
	running(e, c)
	e.HeavySoft = func(string) bool { return true }
	setClock(now, now.Add(time.Second))
	if got := e.HeavyGate(HeavyCall{Thread: c, Class: "go vet", ToolUse: "c1"}); !strings.Contains(got, "memory is short") {
		t.Fatalf("not held: %q", got)
	}
	q = queueOf(e)
	if q[c].State != resource.QueueHeld || q[c].Place != 2 || q[c].Why != "memory is short" {
		t.Fatalf("held: %+v (b %+v)", q[c], q[b])
	}
	if q[c].WaitSec != 0 {
		t.Fatalf("an entry held for memory has a time estimate: %+v", q[c])
	}
	*free = 0.5
	e.Tick()
	q = queueOf(e)
	if st := q[c].State; st != resource.QueueTurn && st != "" && st != resource.QueueRunning {
		t.Fatalf("after recovery c is %q", st)
	}
}

// Run now moves a waiting job to the front of the pool's queue; it still waits for room.
func TestHeavyQueueRunNowGoesFirstButWaitsForRoom(t *testing.T) {
	t.Parallel()
	e, now, a, b := heavyEngine(t, 1)
	c := bareThread(t, e)
	running(e, c)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"})
	setClock(now, now.Add(time.Second))
	e.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b1"})
	setClock(now, now.Add(time.Second))
	e.HeavyGate(HeavyCall{Thread: c, Class: "make test", ToolUse: "c1"})
	if r := heavyCmd(e, "f1", c, core.HeavyFront); !r.OK {
		t.Fatalf("run now: %+v", r)
	}
	q := queueOf(e)
	if q[c].Place != 1 || !q[c].Front || q[b].Place != 2 {
		t.Fatalf("after Run now: c %+v b %+v", q[c], q[b])
	}
	if holds(e, c) {
		t.Fatal("Run now admitted a job the host has no room for")
	}
	e.HeavyDone(a, "a1")
	if !holds(e, c) || holds(e, b) {
		t.Fatal("the free slot did not go to the job the owner moved first")
	}
	if !told(e, c, "admitted now") {
		t.Fatal("c was not told")
	}
	if q := queueOf(e); q[c].Front {
		t.Fatalf("Run now outlived the wait: %+v", q[c])
	}
	// A job that does not wait cannot be moved.
	if r := heavyCmd(e, "f2", c, core.HeavyFront); r.OK || r.Status != 409 {
		t.Fatalf("run now on a running job: %+v", r)
	}
}

// Run now on a job the gate holds for memory: first in the gate's order, but the gate still waits for memory.
func TestHeavyQueueRunNowNeverBypassesTheMemoryHold(t *testing.T) {
	t.Parallel()
	e, now, _, _, _, _ := slotEngine(t)
	e.Tick()
	e.HeavySoft = func(string) bool { return true }
	c, d := bareThread(t, e), bareThread(t, e)
	running(e, c)
	running(e, d)
	setClock(now, now.Add(time.Second))
	e.HeavyGate(HeavyCall{Thread: c, Class: "go vet", ToolUse: "c1"})
	setClock(now, now.Add(time.Second))
	e.HeavyGate(HeavyCall{Thread: d, Class: "go vet", ToolUse: "d1"})
	if err := e.HeavyFront(d); err != nil {
		t.Fatal(err)
	}
	q := queueOf(e)
	if q[d].Place >= q[c].Place {
		t.Fatalf("d not ahead of c: %+v %+v", q[d], q[c])
	}
	if got := e.HeavyGate(HeavyCall{Thread: d, Class: "go vet", ToolUse: "d2"}); !strings.Contains(got, "memory is short") {
		t.Fatalf("Run now let a command past the memory hold: %q", got)
	}
}

func TestHeavyQueueCancelDropsTheWaitAndTellsTheAgentOnce(t *testing.T) {
	t.Parallel()
	e, now, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"})
	setClock(now, now.Add(time.Second))
	e.HeavyGate(HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "b1"})
	if r := heavyCmd(e, "x1", b, core.HeavyCancel); !r.OK {
		t.Fatalf("cancel: %+v", r)
	}
	if _, ok := queueOf(e)[b]; ok {
		t.Fatal("the cancelled job is still in the queue")
	}
	th, _ := e.Thread(b)
	if th.SlotQueued {
		t.Fatal("the thread still shows as queued")
	}
	n := 0
	for _, x := range th.Feed.Queue {
		if strings.Contains(x.What, "The owner cancelled your waiting heavy command (`go test ./...`)") && strings.Contains(x.What, "it did not run") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d cancel notices: %+v", n, th.Feed.Queue)
	}
	e.HeavyDone(a, "a1")
	if holds(e, b) || told(e, b, "admitted now") {
		t.Fatal("the cancelled job was admitted later")
	}
	if err := e.HeavyCancel(b); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("a second cancel: %v", err)
	}
	if r := heavyCmd(e, "x2", a, core.HeavyCancel); r.OK {
		t.Fatal("a job that does not wait was cancelled")
	}
}

func TestHeavyQueueCancelEndsAGateHold(t *testing.T) {
	t.Parallel()
	e, now, _, b, _, _ := slotEngine(t)
	r := useRerun(t, e, "make test")
	r.wall = 3 * time.Minute
	e.Tick()
	if th, _ := e.Thread(b); th.GateHold == nil {
		t.Fatal("the killed job is not held")
	}
	setClock(now, now.Add(time.Second))
	if err := e.HeavyCancel(b); err != nil {
		t.Fatal(err)
	}
	th, _ := e.Thread(b)
	if th.GateHold != nil || e.RerunWaiting(b) {
		t.Fatalf("still held: %+v rerun=%t", th.GateHold, e.RerunWaiting(b))
	}
	if !told(e, b, "The owner cancelled your waiting heavy command (`make test`)") {
		t.Fatalf("not told: %+v", th.Feed.Queue)
	}
}

// Only the owner acts on the queue: an agent's input is refused.
func TestHeavyQueueIsOwnerOnly(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"})
	e.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b1"})
	for _, act := range []string{core.HeavyFront, core.HeavyCancel} {
		if _, err := e.Apply(core.Input{Source: core.FromAgent, Thread: b, Kind: hostkinds.KindHeavyQueue, Args: map[string]any{"thread": b, "action": act}}); err == nil {
			t.Fatalf("an agent sent %s", act)
		}
	}
	if q := queueOf(e); q[b].State != resource.QueueQueued {
		t.Fatalf("b: %+v", q[b])
	}
	if r := heavyCmd(e, "bad", b, "jump"); r.OK {
		t.Fatal("an unknown action was taken")
	}
}

// V0.heavy-hold-in-call: a call that waits inside the gate hook shows as inCall, and the owner's Cancel ends it with
// one deny that names the owner, and no second [Fyr] notice.
func TestHeavyQueueCancelEndsAHeldCall(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"})
	ch := admitAsync(t, e, context.Background(), HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "b1"})
	if q := queueOf(e)[b]; q.State != resource.QueueQueued || !q.InCall {
		t.Fatalf("the held call: %+v", q)
	}
	if q := queueOf(e)[a]; q.InCall {
		t.Fatalf("a running job is in a call: %+v", q)
	}
	if err := e.HeavyCancel(b); err != nil {
		t.Fatal(err)
	}
	got := answer(t, ch)
	if !strings.HasPrefix(got.Deny, "Heavy job (go test ./...): cancelled by the owner; it did not run.") {
		t.Fatalf("deny %q", got.Deny)
	}
	if told(e, b, "The owner cancelled") {
		t.Fatal("told twice: the deny and a notice")
	}
	if _, ok := queueOf(e)[b]; ok {
		t.Fatal("still in the queue")
	}
	e.HeavyDone(a, "a1")
	if holds(e, b) {
		t.Fatal("the cancelled call's thread was admitted later")
	}
}

// V0.heavy-gate-queued-race: the owner cancels a held call's wait right after
// the gate's Acquire queued it and before the gate looks at the queue. The
// command must not run: the call gets the cancel's deny and holds nothing.
func TestHeavyQueueCancelBetweenQueueAndLookIsADeny(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"})
	e.Guard.afterQueued = func(th string) {
		if th == b {
			e.Guard.afterQueued = nil
			if err := e.HeavyCancel(b); err != nil {
				t.Errorf("cancel: %v", err)
			}
		}
	}
	got := e.HeavyAdmit(context.Background(), HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "b1"})
	if !strings.HasPrefix(got.Deny, "Heavy job (go test ./...): cancelled by the owner; it did not run.") {
		t.Fatalf("answer %+v", got)
	}
	if holds(e, b) || e.HeavyOpenCalls(b) != 0 {
		t.Fatal("the cancelled command was admitted")
	}
	if _, ok := queueOf(e)[b]; ok {
		t.Fatal("still in the queue")
	}
	e.HeavyDone(a, "a1")
	if holds(e, b) {
		t.Fatal("the cancelled call's thread was admitted later")
	}
}

// V0.heavy-gate-queued-race: the same cancel against the plain gate (no held
// call) is a refusal, not "let it run".
func TestHeavyGateCancelBetweenQueueAndLookRefuses(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"})
	e.Guard.afterQueued = func(th string) {
		if th == b {
			e.Guard.afterQueued = nil
			_ = e.HeavyCancel(b)
		}
	}
	r := e.HeavyGate(HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "b1"})
	if !strings.Contains(r, "left Fyr's heavy-job queue before it was admitted") {
		t.Fatalf("gate %q", r)
	}
	if holds(e, b) || e.HeavyOpenCalls(b) != 0 {
		t.Fatal("the cancelled command was admitted")
	}
}

// V0.heavy-gate-queued-race: a grant that lands between the queueing and the
// look runs the held call on it, and its answer says it waited.
func TestHeavyQueueGrantBetweenQueueAndLookNotesTheWait(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"})
	e.Guard.afterQueued = func(th string) {
		if th == b {
			e.Guard.afterQueued = nil
			e.HeavyDone(a, "a1")
		}
	}
	got := e.HeavyAdmit(context.Background(), HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "b1"})
	if got.Deny != "" || !strings.Contains(got.Note, "Waited") || !strings.Contains(got.Note, "the host had no room for it") {
		t.Fatalf("answer %+v", got)
	}
	if !holds(e, b) || e.HeavyOpenCalls(b) != 1 {
		t.Fatal("the granted command is not tracked as its call")
	}
}
