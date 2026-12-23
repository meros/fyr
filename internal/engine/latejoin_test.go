// V0.late-admission: flagged heavy work that the gate did not admit takes a
// free share after the fact; without room it stays unadmitted, as before.
package engine

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

type lateSeen struct{ thread, class, needle string }

func lateEngine(t *testing.T) (*Engine, *und, *time.Time, string, *[]lateSeen) {
	t.Helper()
	e, u, now, a := undEngine(t)
	var seen []lateSeen
	e.LateAdmitted = func(th, class, needle string) { seen = append(seen, lateSeen{th, class, needle}) }
	guardDeps(t, e) // V0.182: LateAdmitted runs without e.mu
	return e, u, now, a, &seen
}

func lateFlag(thread string, since time.Time, class string) resource.Undeclared {
	f := flagFor(thread, since)
	f.Command, f.Class, f.Needle = "node .yarn/releases/yarn.cjs run smoke", class, class
	return f
}

func TestLateAdmissionTakesAFreeShareAndTheQueueSaysSo(t *testing.T) {
	t.Parallel()
	e, u, now, a, seen := lateEngine(t)
	b := bareThread(t, e)
	running(e, b)
	u.flags = []resource.Undeclared{lateFlag(a, *now, "yarn smoke"), lateFlag(b, *now, "")}
	e.admitLate()
	if !holds(e, a) || !e.HeavyLate(a) {
		t.Fatal("flagged work with a class and room was not admitted late")
	}
	if holds(e, b) {
		t.Fatal("work without a class was admitted")
	}
	if len(*seen) != 1 || (*seen)[0] != (lateSeen{a, "yarn smoke", "yarn smoke"}) {
		t.Fatalf("the job records were not told: %+v", *seen)
	}
	e.Guard.heavyMu.Lock()
	bg := e.Guard.heavyBg[a]
	e.Guard.heavyMu.Unlock()
	if !bg {
		t.Fatal("no call carries a late admission: only its CPU may end it")
	}
	q := queueOf(e)
	if q[a].State != resource.QueueRunning || !q[a].Late || q[a].Class != "yarn smoke" {
		t.Fatalf("a: %+v", q[a])
	}
	if q[b].State == resource.QueueRunning || q[b].Late { // unadmitted (a pool without measures lists no such rows)
		t.Fatalf("b: %+v", q[b])
	}
	// Asked again on the next sweep, nothing changes and nobody is told twice.
	e.admitLate()
	if len(*seen) != 1 {
		t.Fatalf("admitted twice: %+v", *seen)
	}
	// A later hold of the thread, at the gate, is not late.
	e.dropSlot(a)
	setClock(now, now.Add(time.Minute))
	u.flags = nil
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"}); r != "" {
		t.Fatal(r)
	}
	if e.HeavyLate(a) || queueOf(e)[a].Late {
		t.Fatal("a gate admission is shown as late")
	}
}

// Without room the work is never queued (it already runs) and never jumps the
// queue: it stays unadmitted, the first to freeze.
func TestLateAdmissionWithoutRoomStaysUnadmitted(t *testing.T) {
	t.Parallel()
	e, u, now, a, seen := lateEngine(t)
	b, c, d := bareThread(t, e), bareThread(t, e), bareThread(t, e)
	for _, th := range []string{b, c, d} {
		running(e, th)
	}
	for i, th := range []string{b, c} {
		if r := e.HeavyGate(HeavyCall{Thread: th, Class: "make test", ToolUse: "x" + th}); r != "" {
			t.Fatalf("%d: %s", i, r)
		}
	}
	if r := e.HeavyGate(HeavyCall{Thread: d, Class: "go test ./...", ToolUse: "d1"}); r == "" {
		t.Fatal("d was not queued")
	}
	u.flags = []resource.Undeclared{lateFlag(a, *now, "yarn smoke")}
	e.admitLate()
	if holds(e, a) || len(*seen) != 0 {
		t.Fatal("admitted beyond the pool")
	}
	for _, h := range e.Slots.Snapshot().Waiting {
		if h.Owner == a {
			t.Fatal("late admission queued the work")
		}
	}
	// A slot frees: the queued d takes it, not the flagged work.
	e.dropSlot(b)
	e.admitLate()
	if !holds(e, d) || holds(e, a) {
		t.Fatalf("d %t a %t", holds(e, d), holds(e, a))
	}
	if q := queueOf(e); q[a].State == resource.QueueRunning || q[a].Late {
		t.Fatalf("a: %+v", q[a])
	}
}

// Not while memory is short, and not work the guard froze or a thread whose
// command waits at the gate.
func TestLateAdmissionNotWhileMemoryShortOrFrozen(t *testing.T) {
	t.Parallel()
	e, u, now, a, seen := lateEngine(t)
	u.flags = []resource.Undeclared{lateFlag(a, *now, "yarn smoke")}
	e.mu.Lock()
	e.Guard.gs.Short = true
	e.mu.Unlock()
	e.admitLate()
	if holds(e, a) {
		t.Fatal("admitted while memory is short")
	}
	e.mu.Lock()
	e.Guard.gs.Short = false
	e.Guard.gs.Frozen = append(e.Guard.gs.Frozen, guard.Frozen{Owner: a, At: *now, Undeclared: true})
	e.mu.Unlock()
	e.admitLate()
	if holds(e, a) {
		t.Fatal("frozen work was admitted")
	}
	e.mu.Lock()
	e.Guard.gs.Frozen = nil
	e.mu.Unlock()
	f := lateFlag(a, *now, "yarn smoke")
	f.Paused = true
	u.flags = []resource.Undeclared{f}
	e.admitLate()
	if holds(e, a) || len(*seen) != 0 {
		t.Fatal("paused work was admitted")
	}
}

// An unadmitted row names the class of the flagged work when one is known, not
// only its command.
func TestLateAdmissionUnadmittedRowNamesItsClass(t *testing.T) {
	t.Parallel()
	e, u, now, a, _ := lateEngine(t)
	e.Slots.Host = func() resource.Signals { return resource.Signals{CPU: 8, Memory: 16 << 30} }
	e.Slots.Cost = func(resource.Holder) resource.Need { return resource.Need{CPU: 1, Mem: 1 << 30} }
	e.Slots.Undeclared = func() []resource.Undeclared { return u.flags }
	b := bareThread(t, e)
	running(e, b)
	u.flags = []resource.Undeclared{lateFlag(a, *now, "yarn smoke"), lateFlag(b, *now, "")}
	q := queueOf(e)
	if q[a].State != resource.QueueUnadmitted || q[a].Class != "yarn smoke" {
		t.Fatalf("a: %+v", q[a])
	}
	if q[b].State != resource.QueueUnadmitted || q[b].Class != "" || q[b].Command == "" {
		t.Fatalf("b: %+v", q[b])
	}
}
