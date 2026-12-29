package engine

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/store"
)

// The evidence (17 Nov, 14:04–14:11): systemd-oomd killed
// three running agents for fyr.service's memory pressure, and both restarts
// were killed by Fyr's own 60 s initialize deadline in the same thrash, so
// the thread said "Could not start the agent". Under pressure Fyr waits.

type pressure struct{ on atomic.Bool }

func (p *pressure) get() (bool, string) {
	if p.on.Load() {
		return true, "memory pressure"
	}
	return false, ""
}

// slowStart: the fake answers initialize after the ms in the returned file,
// or, with "hold", not before the test calls answerNow on that file.
func slowStart(t *testing.T, ms string, init, maxWait time.Duration, p *pressure) (func(*agent.Config), string) {
	f := filepath.Join(t.TempDir(), "init-delay")
	os.WriteFile(f, []byte(ms), 0o600)
	return func(c *agent.Config) {
		c.Profile = func(string) provider.Profile {
			return provider.Profile{ID: "fake", Binary: os.Args[0], Env: []string{"FYR_FAKE_CLAUDE=1", "FYR_FAKE_INIT_DELAY_FILE=" + f}}
		}
		c.InitTimeout, c.PressureMaxWait, c.Pressure = init, maxWait, p.get
	}, f
}

// answerNow lets a fake that slowStart holds answer initialize.
func answerNow(t *testing.T, file string) {
	t.Helper()
	if err := os.WriteFile(file, []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// (1): a start slower than the initialize deadline goes on while the host
// thrashes, and the thread says it waits for the machine, not a failure.
//
// The start is held until the test has seen the wait: a start that ends by
// itself can be over before a busy host lets the test look (V0.start-wait-flakes).
func TestSlowStartWaitsUnderPressure(t *testing.T) {
	t.Parallel()
	p := &pressure{}
	p.on.Store(true)
	opt, f := slowStart(t, "hold", 300*time.Millisecond, time.Minute, p)
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, opt)
	r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "hello"})
	id := r.ThreadID
	h.wait(id, "waiting for the machine", func(th core.Thread, a core.Attention) bool {
		return th.MachineWait != nil && th.MachineWait.Why == "memory pressure"
	})
	answerNow(t, f)
	th := h.wait(id, "answered", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && strings.HasPrefix(th.Summary, "echo:")
	})
	if th.MachineWait != nil || th.Failure != nil {
		t.Fatalf("after the start: wait %+v failure %+v", th.MachineWait, th.Failure)
	}
}

// (1): on a calm host the deadline holds as before: the start fails.
func TestSlowStartFailsOnCalmHost(t *testing.T) {
	t.Parallel()
	opt, _ := slowStart(t, "hold", 300*time.Millisecond, 10*time.Second, &pressure{})
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, opt)
	r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "hello"})
	th := h.wait(r.ThreadID, "failed", state(core.Failed))
	if !strings.Contains(th.Failure.Message, "deadline") || th.MachineWait != nil {
		t.Fatalf("failure %+v wait %+v", th.Failure, th.MachineWait)
	}
}

// (2): a start that fails under pressure is tried again; once the host
// recovers the message is read.
//
// the pressure signal, not a short budget, ends
// the first start, so the retry has the whole minute however slowly the host
// starts a process. That a start also fails when its stretched deadline runs
// out is TestInitializeGivesUpUnderPressure (internal/agent).
func TestFailedStartRetriesUnderPressure(t *testing.T) {
	t.Parallel()
	var asked atomic.Int64
	opt, f := slowStart(t, "60000", 200*time.Millisecond, time.Minute, &pressure{})
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, opt, func(c *agent.Config) {
		// Only the start asks while no agent runs, so the asks come in order.
		c.Pressure = func() (bool, string) {
			switch asked.Add(1) {
			case 2: // a lull: the first start is past its deadline and fails
				return false, ""
			case 3: // that start is dead; the next one answers at once
				os.WriteFile(f, []byte("0"), 0o600)
			}
			return true, "memory pressure"
		}
	})
	r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "hello"})
	id := r.ThreadID
	h.wait(id, "waiting for the machine", func(th core.Thread, _ core.Attention) bool { return th.MachineWait != nil })
	th := h.wait(id, "answered", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && strings.HasPrefix(th.Summary, "echo:")
	})
	if th.Failure != nil || th.MachineWait != nil {
		t.Fatalf("failure %+v wait %+v", th.Failure, th.MachineWait)
	}
	if n := asked.Load(); n < 3 {
		t.Fatalf("the pressure was asked %d times: the first start did not fail", n)
	}
}

// (3): an unresponsive agent is not restarted while the host thrashes;
// the restart comes once it is calm.
//
// the pressure is on before the turn is marked
// unresponsive, so the restart timer (armed at the mark) can never find a
// calm host, however long the test itself is stalled. A tiny
// PressureMaxWait lets the ack check still mark the turn. The test waits
// for the held restarts (each one asks the pressure) instead of sleeping.
func TestNoAutoRestartUnderPressure(t *testing.T) {
	t.Parallel()
	p := &pressure{}
	var asked atomic.Int64
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, ackOpts(200*time.Millisecond, time.Second, 300*time.Millisecond),
		func(c *agent.Config) {
			c.PressureMaxWait = time.Millisecond
			c.Pressure = func() (bool, string) { asked.Add(1); return p.get() }
		})
	id := h.create("deaf 20000")
	h.wait(id, "first turn", func(th core.Thread, _ core.Attention) bool { return !th.Running && th.Summary == "proxy started" })
	p.on.Store(true)
	h.cmd("thread.send", id, core.Args{"text": "status?"})
	h.wait(id, "not responding", unresponsive)
	// Once marked, only the held restart asks the pressure (the ack check
	// is done and the silence watchdog skips an unresponsive process).
	from := asked.Load()
	h.wait(id, "two held restarts", func(core.Thread, core.Attention) bool { return asked.Load() >= from+2 })
	if hasEvent(h.events(id), "agent.restarted", "") {
		t.Fatal("restarted while the host thrashes")
	}
	p.on.Store(false)
	h.wait(id, "restarted once calm", func(core.Thread, core.Attention) bool {
		return hasEvent(h.events(id), "agent.restarted", "automatically")
	})
}

// the host dies while a start waits for the machine
// (18 Nov, 15:30: systemd-oomd killed it). The next host shows no wait, and
// the thread is not left in Working with nothing going on.
func TestMachineWaitDoesNotOutliveTheHost(t *testing.T) {
	t.Parallel()
	p := &pressure{}
	p.on.Store(true)
	opt, _ := slowStart(t, "60000", 100*time.Millisecond, time.Minute, p)
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")
	h := startHarnessWith(t, dir, db, time.Minute, nil, nil, opt)
	id := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "hello"}).ThreadID
	h.wait(id, "waiting for the machine", func(th core.Thread, _ core.Attention) bool { return th.MachineWait != nil })
	h.e.st.Close() // nothing the old host does from here on reaches the database
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e2 := New(st)
	if err := e2.Load(); err != nil {
		t.Fatal(err)
	}
	if th, _ := e2.Thread(id); th.MachineWait != nil {
		t.Fatalf("the wait outlived the host: %+v", th.MachineWait)
	}
	st.Close()
	st2, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	e3 := New(st2)
	if err := e3.Load(); err != nil {
		t.Fatal(err)
	}
	if th, _ := e3.Thread(id); th.MachineWait != nil {
		t.Fatal("the end of the wait was not saved")
	}
}

// the owner's message is in the conversation while
// the start waits for the machine, not only once the process answers.
func TestMessageShowsWhileStartWaits(t *testing.T) {
	t.Parallel()
	p := &pressure{}
	p.on.Store(true)
	opt, f := slowStart(t, "hold", 300*time.Millisecond, time.Minute, p)
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, opt)
	r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "hello"})
	id := r.ThreadID
	th := h.wait(id, "waiting for the machine", func(th core.Thread, _ core.Attention) bool { return th.MachineWait != nil })
	if len(th.Outbox) != 1 {
		t.Fatalf("outbox while waiting: %+v", th.Outbox)
	}
	users := 0
	for _, e := range h.events(id) {
		if e.Type == "user" {
			users++
			if d := string(e.Data); !strings.Contains(d, `"text":"hello"`) || !strings.Contains(d, th.Outbox[0].ID) {
				t.Fatalf("user event %s", d)
			}
		}
	}
	if users != 1 {
		t.Fatalf("%d user events while waiting, want 1", users)
	}
	answerNow(t, f)
	h.wait(id, "answered", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && strings.HasPrefix(th.Summary, "echo:")
	})
	users = 0
	for _, e := range h.events(id) {
		if e.Type == "user" {
			users++
		}
	}
	if users != 1 {
		t.Fatalf("%d user events after the start, want 1", users)
	}
}

// Silent-turn watchdog under sustained pressure: after a host
// restart a turn went silent while the host thrashed for its whole quarter
// hour. The watchdog skipped its mark under pressure and looked again only
// SilentAfter later, so thread-run-silent-stuck fired at 15 min with no
// Needs-you row. Under pressure the watchdog waits SilentPressureWait more,
// then marks the turn anyway; the restart itself stays held (above).
func TestSilentTurnIsMarkedUnderPressureBeforeTheInvariant(t *testing.T) {
	t.Parallel()
	p := &pressure{}
	p.on.Store(true)
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, func(c *agent.Config) {
		c.Pressure = p.get
		c.SilentAfter = 200 * time.Millisecond
		c.SilentPressureWait = 2 * time.Second
		c.RestartAfter = time.Hour
	})
	id := h.create("silent")
	h.wait(id, "the turn runs", func(th core.Thread, _ core.Attention) bool { return th.Running })
	start := time.Now()
	th := h.wait(id, "not responding under pressure", unresponsive)
	if d := time.Since(start); d < time.Second {
		t.Fatalf("marked after %s: the pressure wait was not kept", d)
	}
	if !th.Running || !strings.Contains(th.Unresponsive.Reason, "said nothing") || !strings.Contains(th.Unresponsive.Reason, "memory pressure") {
		t.Fatalf("running=%v reason=%q", th.Running, th.Unresponsive.Reason)
	}
}
