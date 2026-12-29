package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// the CLI deletes a session's transcript after its
// cleanupPeriodDays, and --resume of it exits during initialize with "No
// conversation found". Fyr called that machine pressure and tried again
// forever (26 threads at once in one incident). A gone session is no
// resource problem: the thread starts a fresh session that reads the
// conversation Fyr wrote from its own log, and says so.

// goneHarness: one profile with its own config dir (the fake keeps
// transcripts there), a handover dir, the pressure, and a switch that makes
// every --resume fail as a gone session does.
func goneHarness(t *testing.T, p *pressure, noResume *atomic.Bool) (*harness, string) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "cfg")
	out := filepath.Join(dir, "handover")
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, func(c *agent.Config) {
		c.Profile = func(string) provider.Profile {
			env := []string{"FYR_FAKE_CLAUDE=1"}
			if noResume.Load() {
				env = append(env, "FYR_FAKE_NORESUME=1")
			}
			return provider.Profile{ID: "fake", Binary: os.Args[0], Env: env, ConfigDir: cfgDir}
		}
		c.HandoverDir = out
		// The initialize deadline stays at its default. The fresh start runs under
		// this pressure too, and one that a busy host makes slower than the
		// deadline waits for the machine, as it should (V0.late-silence-mark).
		c.PressureMaxWait, c.Pressure = time.Minute, p.get
	})
	return h, cfgDir
}

type goneEv struct {
	Old, New, Path, Note string
}

func sessionGoneEvent(h *harness, id string) (goneEv, bool) {
	for _, ev := range h.events(id) {
		if ev.Type == "session.gone" {
			var d goneEv
			json.Unmarshal(ev.Data, &d)
			return d, true
		}
	}
	return goneEv{}, false
}

// The transcript is gone (the CLI's cleanup), the host is under pressure:
// no wait for the machine, a fresh session that reads the conversation.
func TestGoneSessionStartsFreshNotPressure(t *testing.T) {
	t.Parallel()
	p := &pressure{}
	h, cfgDir := goneHarness(t, p, &atomic.Bool{})
	id := h.create("remember the word tulip")
	first := h.wait(id, "first run", func(th core.Thread, _ core.Attention) bool { return !th.Running && th.Summary != "" })
	h.m.Stop(id)
	if err := os.RemoveAll(filepath.Join(cfgDir, "projects")); err != nil {
		t.Fatal(err)
	}
	p.on.Store(true)
	h.cmd("thread.send", id, core.Args{"text": "recall"})
	th := h.wait(id, "answered on a fresh session", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && th.RunEnds >= 2 && th.SessionID != first.SessionID
	})
	if th.Failure != nil {
		t.Fatalf("failure %+v", th.Failure)
	}
	if hasEvent(h.events(id), "agent.machineWait", "") {
		t.Fatal("a gone session waited for the machine")
	}
	if hasEvent(h.events(id), "agent.restarted", "") {
		t.Fatal("sending after Stop attached to the stopped session and triggered redeliver")
	}
	ev, ok := sessionGoneEvent(h, id)
	if !ok || ev.Old != first.SessionID || ev.New != th.SessionID || ev.Path == "" {
		t.Fatalf("session.gone %+v (ok %v), old %s new %s", ev, ok, first.SessionID, th.SessionID)
	}
	b, err := os.ReadFile(ev.Path)
	if err != nil || !strings.Contains(string(b), "remember the word tulip") {
		t.Fatalf("export %q: %s (%v)", ev.Path, b, err)
	}
	// The new agent is told, in the turn that reads the owner's message.
	// The fake echoes what it read.
	told := false
	for _, e := range h.events(id) {
		if d := string(e.Data); strings.Contains(d, "echo: [Fyr]") && strings.Contains(d, ev.Path) && strings.Contains(d, "recall") {
			told = true
		}
	}
	if !told {
		for _, e := range h.events(id) {
			t.Logf("event %s: %s", e.Type, string(e.Data))
		}
		t.Fatalf("the turn that read recall was not told of the export %s", ev.Path)
	}
}

// The CLI says "No conversation found" though Fyr finds a transcript (a
// cleanup between the check and the start, another layout): the CLI's own
// words count, under pressure too, and nothing is tried again as pressure.
func TestNoConversationFoundIsNotPressure(t *testing.T) {
	t.Parallel()
	p := &pressure{}
	no := &atomic.Bool{}
	h, _ := goneHarness(t, p, no)
	id := h.create("hello")
	first := h.wait(id, "first run", func(th core.Thread, _ core.Attention) bool { return !th.Running && th.Summary != "" })
	h.m.Stop(id)
	no.Store(true)
	p.on.Store(true)
	h.cmd("thread.send", id, core.Args{"text": "again"})
	th := h.wait(id, "answered on a fresh session", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && th.RunEnds >= 2 && th.SessionID != first.SessionID
	})
	if th.Failure != nil || hasEvent(h.events(id), "agent.machineWait", "") {
		t.Fatalf("failure %+v, or it waited for the machine", th.Failure)
	}
	if ev, ok := sessionGoneEvent(h, id); !ok || !strings.Contains(ev.Note, "No conversation found") {
		t.Fatalf("session.gone %+v (ok %v)", ev, ok)
	}
}

// Any start error that is not about resources fails at once under
// pressure: a missing binary is not slow.
func TestStartErrorNotAboutResourcesIsNotRetried(t *testing.T) {
	t.Parallel()
	p := &pressure{}
	p.on.Store(true)
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, func(c *agent.Config) {
		c.Profile = func(string) provider.Profile {
			return provider.Profile{ID: "dead", Binary: filepath.Join(dir, "missing-binary")}
		}
		c.InitTimeout, c.PressureMaxWait, c.Pressure = 200*time.Millisecond, time.Minute, p.get
	})
	id := h.create("hello")
	th := h.wait(id, "failed", state(core.Failed))
	if hasEvent(h.events(id), "agent.machineWait", "") || th.MachineWait != nil {
		t.Fatalf("a missing binary waited for the machine: %+v", th.MachineWait)
	}
}

// when an unresponsive process is restarted and
// its old session is gone, redeliver must take AtTurn notices (carrying the
// conversation export path) and must not claim the same session resumed.
func TestRestartedGoneSessionGetsExportNotice(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "cfg")
	out := filepath.Join(dir, "handover")
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, func(c *agent.Config) {
		c.Profile = func(string) provider.Profile {
			return provider.Profile{ID: "fake", Binary: os.Args[0], Env: []string{"FYR_FAKE_CLAUDE=1"}, ConfigDir: cfgDir}
		}
		c.HandoverDir = out
		c.AckTimeout, c.ControlTimeout, c.RestartAfter = 200*time.Millisecond, time.Second, time.Minute
	})
	id := h.create("deaf 20000")
	first := h.wait(id, "first turn ended with task", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && th.Summary == "proxy started" && th.RunningTasks() == 1
	})
	if err := os.RemoveAll(filepath.Join(cfgDir, "projects")); err != nil {
		t.Fatal(err)
	}
	msg := messageID(t, h.cmd("thread.send", id, core.Args{"text": "recall"}))
	h.wait(id, "not responding", unresponsive)
	if r := h.cmd("thread.restart", id, nil); !r.OK {
		t.Fatalf("restart: %+v", r)
	}
	h.waitEvent(id, msg, "read")
	th := h.wait(id, "answered on fresh restarted session", func(th core.Thread, _ core.Attention) bool {
		return !th.Running && th.SessionID != first.SessionID && strings.Contains(th.Summary, "echo:")
	})
	ev, ok := sessionGoneEvent(h, id)
	if !ok || ev.Old != first.SessionID || ev.New != th.SessionID || ev.Path == "" {
		t.Fatalf("session.gone %+v (ok %v), old %s new %s", ev, ok, first.SessionID, th.SessionID)
	}
	told := false
	for _, e := range h.events(id) {
		if d := string(e.Data); strings.Contains(d, "echo: [Fyr]") && strings.Contains(d, ev.Path) && strings.Contains(d, "recall") {
			if strings.Contains(d, "resumes the same session") {
				t.Fatalf("fresh session falsely claimed same session resumed: %s", d)
			}
			told = true
		}
	}
	if !told {
		for _, e := range h.events(id) {
			t.Logf("event %s: %s", e.Type, string(e.Data))
		}
		t.Fatalf("redelivered turn was not told of the export %s", ev.Path)
	}
}
