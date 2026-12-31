package agent

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// frozenHost is one thread whose job the memory guard may hold frozen, with
// a background task running; it records what the manager observes.
type frozenHost struct {
	cwd    string
	frozen atomic.Bool
	// thawedAt is the engine's record of the last thaw.
	thawedAt atomic.Pointer[time.Time]
	mu       sync.Mutex
	obs      []core.Input
	marked   time.Time
}

func (h *frozenHost) Apply(in core.Input) (any, error) {
	h.mu.Lock()
	h.obs = append(h.obs, in)
	if in.Kind == core.KindUnresponsive && h.marked.IsZero() {
		h.marked = time.Now()
	}
	h.mu.Unlock()
	return nil, nil
}

func (h *frozenHost) Thread(id string) (core.Thread, bool) {
	t := core.Thread{ID: id, Profile: "stub", Cwd: h.cwd, SessionID: "s1"}
	t.Tasks = []core.Task{{ID: "b1", Description: "cargo bench", Status: core.TaskRunning}}
	frozen := h.frozen.Load()
	t.ThawedAt = h.thawedAt.Load() // read after frozen: a thaw stores it first
	if frozen {
		t.Frozen = &core.Frozen{Since: time.Now(), Why: "memory is short", Keys: []string{"job"}}
	}
	return t, true
}

// thaw ends the freeze and says when, before any look can see it.
func (h *frozenHost) thaw() time.Time {
	now := time.Now()
	h.thawedAt.Store(&now)
	h.frozen.Store(false)
	return now
}

// markedAt is when the manager first marked the thread unresponsive.
func (h *frozenHost) markedAt() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.marked
}

func (h *frozenHost) count(kind string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, in := range h.obs {
		if in.Kind == kind {
			n++
		}
	}
	return n
}

func frozenManager(t *testing.T, h *frozenHost, a *stubAdapter, cfg Config) *Manager {
	t.Helper()
	cfg.Profile = func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} }
	cfg.Adapters = map[string]cli.Adapter{"stub": a}
	cfg.Prompt = "-"
	m := New(h, cfg)
	t.Cleanup(m.StopAll)
	return m
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A CLI that waits on the job Fyr's guard froze is not deaf: Fyr makes it
// wait. The ack check holds while the freeze does, and counts a whole
// AckTimeout again from the thaw.
func TestAckCheckWaitsWhileGuardFreezesTheJob(t *testing.T) {
	t.Parallel()
	h := &frozenHost{cwd: t.TempDir()}
	h.frozen.Store(true)
	const ack = 30 * time.Millisecond
	m := frozenManager(t, h, &stubAdapter{}, Config{AckTimeout: ack, RestartAfter: time.Hour})
	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s.lifecycle = true
	m.mu.Unlock()
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hi"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * ack)
	if n := h.count(core.KindUnresponsive); n != 0 {
		t.Fatalf("marked not responding %d times while the guard held its job frozen", n)
	}
	wantWholeAckAfterThaw(t, h, h.thaw(), ack)
}

func wantWholeAckAfterThaw(t *testing.T, h *frozenHost, thawed time.Time, ack time.Duration) {
	t.Helper()
	waitUntil(t, "a CLI still deaf after the thaw was never marked", func() bool { return h.count(core.KindUnresponsive) > 0 })
	if d := h.markedAt().Sub(thawed); d < ack {
		t.Fatalf("marked %s after the thaw, want a whole AckTimeout (%s) to catch up", d, ack)
	}
}

// V0.ack-from-thaw: the freeze begins and ends before the ack check's first
// look, so no look ever sees it. The CLI still gets a whole AckTimeout from
// the thaw. A late timer only marks later: load cannot fail this test.
func TestAckCheckCountsFromAThawItNeverSaw(t *testing.T) {
	t.Parallel()
	h := &frozenHost{cwd: t.TempDir()}
	h.frozen.Store(true)
	const ack = 200 * time.Millisecond
	m := frozenManager(t, h, &stubAdapter{}, Config{AckTimeout: ack, RestartAfter: time.Hour})
	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s.lifecycle = true
	m.mu.Unlock()
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hi"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(ack / 2)
	wantWholeAckAfterThaw(t, h, h.thaw(), ack)
}

// V0.ack-from-thaw: a turn that was silent while its job was frozen gets a
// whole SilentAfter from the thaw too, though its last output is older.
func TestSilenceCountsFromTheThaw(t *testing.T) {
	t.Parallel()
	h := &frozenHost{cwd: t.TempDir()}
	const after = 30 * time.Minute
	m := frozenManager(t, h, &stubAdapter{}, Config{SilentAfter: after, RestartAfter: time.Hour})
	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	silentFor := func(d time.Duration) {
		m.mu.Lock()
		s.live, s.lastOut = true, time.Now().Add(-d)
		m.mu.Unlock()
	}
	thawedAgo := func(d time.Duration) {
		at := time.Now().Add(-d)
		h.thawedAt.Store(&at)
	}
	silentFor(time.Hour)
	thawedAgo(10 * time.Minute)
	if next, again := m.checkSilence(s); !again || next > 20*time.Minute || next < 19*time.Minute {
		t.Fatalf("looks again in %s (%t), want the 20 min left of SilentAfter since the thaw", next, again)
	}
	if n := h.count(core.KindUnresponsive); n != 0 {
		t.Fatal("marked silent 10 min after the thaw")
	}
	thawedAgo(31 * time.Minute)
	m.checkSilence(s)
	if n := h.count(core.KindUnresponsive); n != 1 {
		t.Fatalf("marked %d times, want once: silent for a whole SilentAfter since the thaw", n)
	}
}

// A mark made before the freeze does not restart into it: a restart
// cannot thaw the job, and may leave it behind.
func TestAutoRestartHoldsWhileGuardFreezesTheJob(t *testing.T) {
	t.Parallel()
	h := &frozenHost{cwd: t.TempDir()}
	a := &stubAdapter{}
	const after = 20 * time.Millisecond
	m := frozenManager(t, h, a, Config{RestartAfter: after})
	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	h.frozen.Store(true) // the freeze came after the mark; the timer reads it later
	m.markUnresponsive(s, "silent")
	time.Sleep(8 * after)
	if n := h.count(core.KindRestarted); n != 0 {
		t.Fatalf("restarted %d times while the guard held its job frozen", n)
	}
	h.frozen.Store(false)
	waitUntil(t, "no restart after the thaw", func() bool { return h.count(core.KindRestarted) > 0 })
}

// The owner may still restart by hand. The note then does not say the
// frozen job ended with the process: it lives on outside it.
func TestRestartNoteKeepsTheFrozenJob(t *testing.T) {
	t.Parallel()
	h := &frozenHost{cwd: t.TempDir()}
	h.frozen.Store(true)
	var mu sync.Mutex
	var sent []string
	a := &stubAdapter{onSend: func(_ *stubSession, text, _ string) {
		mu.Lock()
		sent = append(sent, text)
		mu.Unlock()
	}}
	m := frozenManager(t, h, a, Config{RestartAfter: time.Hour})
	if _, err := m.ensure("t1"); err != nil {
		t.Fatal(err)
	}
	if err := m.restart("t1", "by the owner"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("no note after the restart")
	}
	note := sent[0]
	if strings.Contains(note, "tasks ended with it") {
		t.Fatalf("the note says the tasks ended, but the guard's frozen job lives on: %q", note)
	}
	if !strings.Contains(note, "froze") {
		t.Fatalf("the note does not say Fyr's guard holds its job frozen: %q", note)
	}
}
