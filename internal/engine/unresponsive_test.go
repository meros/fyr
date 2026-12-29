package engine

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/core"
	rnr "github.com/meros/fyr/internal/runner"
	"github.com/meros/fyr/internal/store"
)

// The incident (t_165134a0049d9982, 17 Nov): the CLI's
// stdin was closed while a 2-hour background Bash ran. The CLI lived on for
// it and read nothing more; Fyr wrote the owner's messages and seven Stops
// into the closed pipe for 40 minutes and showed "Starting · 1 agent".
// The fake's "deaf N" reads nothing after its first turn, as that CLI did.

func ackOpts(ack, control, restart time.Duration) func(*agent.Config) {
	return func(c *agent.Config) {
		c.AckTimeout, c.ControlTimeout, c.RestartAfter = ack, control, restart
	}
}

func unresponsive(th core.Thread, _ core.Attention) bool { return th.Unresponsive != nil }

// (1), (2), (4): a message the CLI does not take within the ack timeout
// makes the thread "not responding" with the reason, in Needs you; the
// owner's Restart ends the process with its background task, resumes the
// session and delivers the unread message again.
func TestUnresponsiveAgentIsNamedAndRestarted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, ackOpts(300*time.Millisecond, time.Second, time.Minute))
	id := h.create("deaf 20000")
	h.wait(id, "the first turn ended with the task running", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && th.Summary == "proxy started" && th.RunningTasks() == 1
	})
	if r := h.cmd("thread.restart", id, nil); r.OK {
		t.Fatal("restart was available while the agent responds")
	}
	msg := messageID(t, h.cmd("thread.send", id, core.Args{"text": "status?"}))
	th := h.wait(id, "not responding", unresponsive)
	if !strings.Contains(th.Unresponsive.Reason, "Run the proxy") {
		t.Fatalf("the reason does not name the background task: %q", th.Unresponsive.Reason)
	}
	a := core.ComputeWith(&th, nil, time.Now(), nil)
	if a.State != core.Blocked || a.Section != core.NeedsYou || !strings.HasPrefix(a.Reason, "Agent not responding since ") {
		t.Fatalf("attention %+v", a)
	}
	if outboxState(th, msg) != "sent" {
		t.Fatalf("the message is not unread: %+v", th.Outbox)
	}
	if !hasEvent(h.events(id), "agent.unresponsive", "Run the proxy") {
		t.Fatal("no agent.unresponsive event")
	}
	if r := h.cmd("thread.restart", id, nil); !r.OK {
		t.Fatalf("restart: %+v", r)
	}
	h.waitEvent(id, msg, "read")
	th = h.wait(id, "done after the restart", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && strings.Contains(th.Summary, "echo:")
	})
	if th.Unresponsive != nil || th.RunningTasks() != 0 {
		t.Fatalf("after the restart: unresponsive %+v, %d tasks", th.Unresponsive, th.RunningTasks())
	}
	evs := h.events(id)
	if !hasEvent(evs, "agent.restarted", "Run the proxy") {
		t.Fatal("no agent.restarted event naming the ended task")
	}
	if stateEvent(evs, msg, "lost") {
		t.Fatal("the message was marked lost")
	}
	if n := countEvents(evs, "user", `"id":"`+msg+`"`); n != 1 {
		t.Fatalf("the redelivered message shows %d times in the conversation", n)
	}
}

// (2): without the owner, Fyr restarts an unresponsive agent after
// RestartAfter.
func TestUnresponsiveAgentRestartsItself(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, ackOpts(200*time.Millisecond, time.Second, 400*time.Millisecond))
	id := h.create("deaf 20000")
	h.wait(id, "first turn", func(th core.Thread, _ core.Attention) bool { return !th.Running && th.Summary == "proxy started" })
	msg := messageID(t, h.cmd("thread.send", id, core.Args{"text": "status?"}))
	h.waitEvent(id, msg, "read")
	if !hasEvent(h.events(id), "agent.restarted", "automatically") {
		t.Fatal("no automatic agent.restarted event")
	}
}

// (1): a Stop the CLI does not answer marks it unresponsive too.
func TestUnansweredStopMarksUnresponsive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, ackOpts(time.Minute, 300*time.Millisecond, time.Minute))
	id := h.create("deaf 20000")
	h.wait(id, "first turn", func(th core.Thread, _ core.Attention) bool { return !th.Running && th.Summary == "proxy started" })
	h.cmd("thread.send", id, core.Args{"text": "status?"})
	h.wait(id, "running", func(th core.Thread, _ core.Attention) bool { return th.Running })
	h.cmd("thread.interrupt", id, nil)
	th := h.wait(id, "not responding", unresponsive)
	if !strings.Contains(th.Unresponsive.Reason, "Stop") {
		t.Fatalf("reason %q", th.Unresponsive.Reason)
	}
}

// closedInputProcess is a thread whose process, kept by a runner, has a
// closed input and lives on for a background task that ends when the
// returned gate opens. The fyrd that started it is stopped.
func closedInputProcess(t *testing.T, dir, db string) (rc *rnr.Client, id string, build taskGate, procs []rnr.Proc) {
	t.Helper()
	sock := rnr.SocketPath(t.TempDir())
	srv := &rnr.Server{} // no t.Logf: the runner logs exits from its own goroutines
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	rc = &rnr.Client{Path: sock}

	h := startHarnessWith(t, dir, db, time.Minute, rc, nil)
	build = newTaskGate(t)
	id = h.create("bgwait " + build.path)
	h.wait(id, "first turn", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && th.Summary == "waiting for the build"
	})
	h.m.StopAll()
	h.e.st.Close()
	// Simulate an older fyrd closing the input while the task ran.
	procs, err := rc.List()
	if err != nil || len(procs) != 1 {
		t.Fatalf("runner list: %+v %v", procs, err)
	}
	conn, err := rc.Attach(procs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	conn.CloseInput()
	conn.Detach()
	deadline := time.Now().Add(5 * time.Second)
	for {
		procs, _ = rc.List()
		if len(procs) == 1 && procs[0].InputClosed && !procs[0].Linked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("runner list: %+v", procs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return rc, id, build, procs
}

// (3): a fyrd that adopts a process whose input is closed (the runner says
// so) never writes into it. The message waits, the thread says why at once,
// and when the CLI ends after its background work the message goes to a
// new process of the same session.
func TestAdoptedClosedInputIsNotWrittenTo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")
	rc, id, build, procs := closedInputProcess(t, dir, db)

	h2 := startHarnessWith(t, dir, db, time.Minute, rc, agent.Kept(procs), ackOpts(time.Minute, time.Minute, time.Minute))
	h2.m.Adopt(procs)
	msg := messageID(t, h2.cmd("thread.send", id, core.Args{"text": "status?"}))
	th := h2.wait(id, "not responding at once", unresponsive)
	if !strings.Contains(th.Unresponsive.Reason, "input") {
		t.Fatalf("reason %q", th.Unresponsive.Reason)
	}
	build.open() // the process lived on only for its task
	h2.waitRedelivered(id, msg)
	if stateEvent(h2.events(id), msg, "lost") {
		t.Fatal("the message was marked lost")
	}
	th = h2.wait(id, "answered", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && strings.Contains(th.Summary, "echo:")
	})
	if th.Unresponsive != nil {
		t.Fatalf("still unresponsive: %+v", th.Unresponsive)
	}
}

// exitDuringSend is a host that lets the thread's process end between the
// moment a message is held back for it and the moment that is recorded.
type exitDuringSend struct {
	agent.Host
	m     *agent.Manager
	build taskGate
	once  sync.Once
}

func (x *exitDuringSend) Apply(in core.Input) (any, error) {
	if a, ok := in.Args.(core.MessageSentArgs); ok && !a.Pending {
		x.once.Do(func() {
			x.build.open()
			for deadline := time.Now().Add(8 * time.Second); x.m.Live(in.Thread) && time.Now().Before(deadline); {
				time.Sleep(5 * time.Millisecond)
			}
			// Time for an exit that does not wait for this record to go on
			// without it; with the wait in place, any length passes.
			time.Sleep(300 * time.Millisecond)
		})
	}
	return x.Host.Apply(in)
}

// A process with a closed input that ends while a message to it is being
// held back: the message goes to the next process and is not left "sent".
func TestMessageHeldAsTheProcessEndsIsDelivered(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")
	rc, id, build, procs := closedInputProcess(t, dir, db)

	var cfg agent.Config
	h2 := startHarnessWith(t, dir, db, time.Minute, rc, agent.Kept(procs), func(c *agent.Config) { cfg = *c })
	host := &exitDuringSend{Host: h2.e, build: build}
	host.m = agent.New(host, cfg)
	t.Cleanup(host.m.StopAll)
	h2.m, h2.e.Agents = host.m, host.m
	h2.m.Adopt(procs)
	msg := messageID(t, h2.cmd("thread.send", id, core.Args{"text": "status?"}))
	h2.waitRedelivered(id, msg)
}

// waitRedelivered waits for each step that takes a held message to the next
// process: the old one's end, the new one's start, the read. One wait for
// all of them was too short on a loaded host, and did not say which was slow.
func (h *harness) waitRedelivered(id, msg string) {
	h.t.Helper()
	h.wait(id, "the process with the closed input ended", func(core.Thread, core.Attention) bool {
		return hasEvent(h.events(id), "agent.restarted", "input closed")
	})
	h.waitEvent(id, msg, "queued")
	h.waitEvent(id, msg, "read")
}

func countEvents(evs []store.Event, typ, contains string) int {
	n := 0
	for _, e := range evs {
		if e.Type == typ && strings.Contains(string(e.Data), contains) {
			n++
		}
	}
	return n
}

// the CLI took the message and then said nothing
// for good (thread-run-silent-stuck, 8 h of "Starting"). The watchdog marks
// it unresponsive after SilentAfter, so the owner sees it and Fyr restarts it.
func TestSilentTurnIsMarkedUnresponsive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, func(c *agent.Config) {
		c.SilentAfter = 300 * time.Millisecond
		c.RestartAfter = time.Hour
	})
	id := h.create("silent")
	th := h.wait(id, "not responding", unresponsive)
	if !th.Running || !strings.Contains(th.Unresponsive.Reason, "said nothing") {
		t.Fatalf("running=%v reason=%q", th.Running, th.Unresponsive.Reason)
	}
}

// a turn whose last word is the agent's answer to
// the owner is not a deaf one. It waits on something Fyr cannot see (agy
// holds the prompt open while a command it started runs), so the silence
// watchdog neither marks it nor restarts it by itself.
func TestAnsweredTurnIsNotMarkedSilent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, func(c *agent.Config) {
		c.SilentAfter = 300 * time.Millisecond
		c.RestartAfter = time.Hour
	})
	id := h.create("replied-silent")
	// Before the answer the turn is silent, and on a busy host for longer than
	// SilentAfter: such a mark is right, and the answer takes it away.
	h.wait(id, "the answer shown", func(th core.Thread, _ core.Attention) bool {
		return th.Running && th.Summary == "the gate still runs" && th.Unresponsive == nil
	})
	time.Sleep(1500 * time.Millisecond) // five SilentAfter windows: a check that does not fire has nothing to wait on
	th, _ := h.e.Thread(id)
	if th.Unresponsive != nil {
		t.Fatalf("an answered turn was marked: %q", th.Unresponsive.Reason)
	}
	if !th.Running {
		t.Fatal("the turn ended")
	}
}
