package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// taskGate is a file a fake agent's background task waits for, so the task ends
// when the test says so and not when a time is up.
type taskGate struct {
	t    *testing.T
	path string
}

func newTaskGate(t *testing.T) taskGate {
	return taskGate{t, filepath.Join(t.TempDir(), "gate")}
}

func (g taskGate) open() {
	g.t.Helper()
	if err := os.WriteFile(g.path, nil, 0o600); err != nil {
		g.t.Fatal(err)
	}
}

// Fyr never closes the CLI's input while it has background
// work. claude 2.1.322 keeps running for a background task after stdin
// closes; the turn it then starts by itself cannot reach Fyr, and every
// tool call in it comes back as "The user doesn't want to take this action
// right now" although nobody refused it.
func TestIdleStopWaitsForBackgroundWork(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100*time.Millisecond) // idle stop long before the task ends
	build := newTaskGate(t)
	id := h.create("bgwait " + build.path)
	h.wait(id, "the first turn ended", func(t core.Thread, _ core.Attention) bool {
		return !t.Running && t.Summary == "waiting for the build"
	})
	time.Sleep(600 * time.Millisecond) // six idle windows: a stop that does not come has nothing to wait on
	if !h.m.Live(id) {
		t.Fatal("the idle stop ended the process while its background task ran")
	}
	build.open()
	th := h.wait(id, "the self-started turn read its task's output", func(t core.Thread, _ core.Attention) bool {
		return !t.Running && (t.Summary == "background read ok" || t.Summary == "I've stopped as you asked.")
	})
	if th.Summary != "background read ok" {
		t.Fatalf("the turn after the background task was refused: summary %q", th.Summary)
	}
	if hasEvent(h.events(id), "tool.refused", "") {
		t.Fatal("a refusal was recorded")
	}
	// The idle stop still comes once the task is over.
	deadline := time.Now().Add(5 * time.Second)
	for h.m.Live(id) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if h.m.Live(id) {
		t.Fatal("the process did not stop when idle after its background work")
	}
}

// a live view switched on while a background task runs ends the
// process only after the task, not at once.
func TestViewRefreshWaitsForBackgroundWork(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	build := newTaskGate(t)
	id := h.create("bgwait " + build.path)
	h.wait(id, "the first turn ended", func(t core.Thread, _ core.Attention) bool {
		return !t.Running && t.Summary == "waiting for the build"
	})
	if r := h.cmd("thread.setView", id, core.Args{"on": true}); !r.OK {
		t.Fatalf("setView: %+v", r)
	}
	build.open()
	th := h.wait(id, "the self-started turn ended", func(t core.Thread, _ core.Attention) bool {
		return !t.Running && (t.Summary == "background read ok" || t.Summary == "I've stopped as you asked.")
	})
	if th.Summary != "background read ok" {
		t.Fatalf("the turn after the background task was refused: summary %q", th.Summary)
	}
}

// a tool call the CLI refuses with its generic reject text, which
// Fyr never sends, is recorded as a refusal that names the tool, so the
// owner does not read "stopped at your request" as their own doing.
func TestCLIRefusalIsRecorded(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("refused")
	h.wait(id, "done", state(core.Done))
	for _, e := range h.events(id) {
		if e.Type != "tool.refused" {
			continue
		}
		d := string(e.Data)
		if !strings.Contains(d, `"tool":"Bash"`) || !strings.Contains(d, "not the owner") {
			t.Fatalf("refusal %s", d)
		}
		return
	}
	t.Fatal("no tool.refused event")
}
