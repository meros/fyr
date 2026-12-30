package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mergetrain"
)

// ownHost is a harness whose commands outlive it.
func ownHost(t *testing.T, dir string) *harness {
	h := startHarness(t, dir, filepath.Join(dir, "fyr.db"), time.Minute)
	h.e.Commands.Dir, h.e.Commands.Poll = filepath.Join(dir, "commands"), 5*time.Millisecond
	h.e.RootRelay = []string{os.Args[0], "root-relay"}
	h.e.RootWrap = func() []string { return nil }
	return h
}

// gated is a command that says start, waits for the returned func and then
// runs then.
func gated(t *testing.T, then string) (string, func()) {
	t.Helper()
	fifo := filepath.Join(t.TempDir(), "gate")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(fifo, os.O_RDWR, 0) // both ends: no open waits
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() }) // its end releases a command left over
	return "echo start; read -r _ < " + fifo + " || true; " + then, func() { f.WriteString("go\n") }
}

func pressed(t *testing.T, h *harness, command string) string {
	t.Helper()
	id := h.create("x")
	h.wait(id, "done", state(core.Done))
	if out, isErr := callAs(t, h.e, id, "run_request", map[string]any{"command": command, "why": "Update the system"}); isErr {
		t.Fatalf("request: %s", out)
	}
	th, _ := h.e.Thread(id)
	if r := h.cmdID("p1", "action.run", id, core.Args{"on": "thread", "action": "run-1", "digest": findOffer(th.Offers, "run-1").Digest}); !r.OK {
		t.Fatalf("press: %+v", r)
	}
	untilRun(t, h, id, "it runs", func(r core.ActionRun) bool { return r.Running && strings.Contains(r.Output, "start") })
	return id
}

func untilRun(t *testing.T, h *harness, id, what string, ok func(core.ActionRun) bool) {
	t.Helper()
	eventually(t, what, func() bool {
		th, _ := h.e.Thread(id)
		r := lastRun(th.Runs, "run-1")
		return r != nil && ok(*r)
	})
}

// next stops h as an update does and starts the host again on its data.
func next(t *testing.T, h *harness) *harness {
	t.Helper()
	h.e.closeLimit = func() <-chan time.Time { return nil } // no limit: nothing may hold Close
	h.m.StopAll()
	h.e.Close()
	n := ownHost(t, h.dir)
	if err := n.e.ResumeEffects(); err != nil {
		t.Fatal(err)
	}
	return n
}

// V0.update-waits-for-work: a command the owner approved goes on when Fyr
// restarts, twice too, and its output and exit code reach the thread.
func TestACommandGoesOnOverARestart(t *testing.T) {
	t.Parallel()
	command, release := gated(t, "echo end; exit 3")
	h := ownHost(t, t.TempDir())
	id := pressed(t, h, command)
	want := core.HostWork{Kind: core.WorkCommand, Thread: id, What: "Update the system", Survives: true}
	for range 2 {
		if w := HostWork(h.e); len(w) != 1 || w[0] != want {
			t.Fatalf("work %+v", w)
		}
		h = next(t, h)
		untilRun(t, h, id, "it still runs", func(r core.ActionRun) bool { return r.Running })
	}
	release()
	untilRun(t, h, id, "its result lands", func(r core.ActionRun) bool {
		return !r.Running && !r.OK && r.Exit == 3 && strings.Contains(r.Output, "start\nend")
	})
	eventually(t, "nothing is left", func() bool {
		ds, _ := os.ReadDir(h.e.Commands.Dir)
		return len(ds) == 0 && len(HostWork(h.e)) == 0
	})
}

// A command that ended while no fyrd ran has its result, and the owner's Stop
// reaches one that an earlier fyrd started.
func TestACommandThatEndedOrIsStoppedAfterARestart(t *testing.T) {
	t.Parallel()
	command, release := gated(t, "echo end")
	h := ownHost(t, t.TempDir())
	id := pressed(t, h, command)
	h.m.StopAll()
	h.e.Close()
	release()
	eventually(t, "it ended by itself", func() bool {
		m, _ := filepath.Glob(filepath.Join(h.e.Commands.Dir, "*", "exit"))
		return len(m) == 1
	})
	h = next(t, h)
	untilRun(t, h, id, "its result lands", func(r core.ActionRun) bool { return !r.Running && r.OK && strings.Contains(r.Output, "end") })

	command, _ = gated(t, "echo never")
	s := ownHost(t, t.TempDir())
	id = pressed(t, s, command)
	s = next(t, s)
	if r := s.cmdID("s1", "action.stop", id, core.Args{"on": "thread", "action": "run-1"}); !r.OK {
		t.Fatalf("stop: %+v", r)
	}
	untilRun(t, s, id, "it stops", func(r core.ActionRun) bool {
		return !r.Running && !r.OK && strings.Contains(r.Output, core.StoppedText) && !strings.Contains(r.Output, "never")
	})
}

// A command that was ended with no exit code while Fyr was away is told so.
func TestACommandKilledDuringARestartSaysSo(t *testing.T) {
	t.Parallel()
	command, _ := gated(t, "echo never")
	h := ownHost(t, t.TempDir())
	id := pressed(t, h, command)
	h.m.StopAll()
	h.e.Close()
	ds, _ := os.ReadDir(h.e.Commands.Dir)
	m, ok := h.e.Commands.Left(ds[0].Name())
	if !ok {
		t.Fatal("no command was left")
	}
	syscall.Kill(-m.Pgid, syscall.SIGKILL)
	h = next(t, h)
	untilRun(t, h, id, "the thread hears it", func(r core.ActionRun) bool {
		return !r.Running && !r.OK && strings.Contains(r.Output, core.EndedUnseenText)
	})
}

// A Run as root card approved with a passkey runs through the root helper,
// which stops a script when its connection closes: the relay holds it over the
// restart.
func TestAPasskeyCommandGoesOnOverARestart(t *testing.T) {
	t.Parallel()
	sock, key := rootHelper(t)
	h := ownHost(t, t.TempDir())
	h.e.RootSocket = sock
	id := h.create("x")
	h.wait(id, "done", state(core.Done))
	command, release := gated(t, "echo end; exit 4")
	if out, isErr := callAs(t, h.e, id, "run_request", map[string]any{"command": command, "why": "Update the system", "root": true}); isErr {
		t.Fatalf("request: %s", out)
	}
	th, _ := h.e.Thread(id)
	digest := findOffer(th.Offers, "run-1").Digest
	ch, err := h.e.RootBegin(id, "thread", "run-1", digest)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := b64dec(ch.Challenge)
	if r := h.cmdID("p1", "action.run", id, core.Args{"on": "thread", "action": "run-1", "digest": digest, "rootToken": ch.Token, "assertion": assertionArgs(key.Get(raw, rootOrigin, rootRP))}); !r.OK {
		t.Fatalf("press: %+v", r)
	}
	untilRun(t, h, id, "it runs", func(r core.ActionRun) bool { return r.Running && strings.Contains(r.Output, "start") })
	h = next(t, h)
	release()
	untilRun(t, h, id, "its result lands", func(r core.ActionRun) bool {
		return !r.Running && r.Exit == 4 && strings.Contains(r.Output, "start\nend")
	})
}

// A merge train counts as work once its gate runs, and none starts while an
// update is coming, so updates get their turn between trains.
func TestTrainsAndUpdatesTakeTurns(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	gate := make(chan struct{})
	h.e.TrainGate = func(context.Context, string, []int) mergetrain.Result {
		gate <- struct{}{}
		<-gate
		return mergetrain.Result{Err: errors.New("enough")}
	}
	done := make(chan struct{})
	go func() {
		h.e.runTrain(context.Background(), "acme/app", t.TempDir(), []mergetrain.Member{{Number: 1}, {Number: 2}})
		close(done)
	}()
	<-gate
	if w := HostWork(h.e); len(w) != 1 || w[0] != (core.HostWork{Kind: core.WorkTrain, What: "#1 #2"}) {
		t.Fatalf("work %+v", w)
	}
	gate <- struct{}{}
	<-done
	if w := HostWork(h.e); len(w) != 0 {
		t.Fatalf("work after the train %+v", w)
	}
}
