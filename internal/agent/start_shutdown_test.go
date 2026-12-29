package agent

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

func shutdownManager(t *testing.T, h *recordingHost, a *stubAdapter) *Manager {
	t.Helper()
	h.cwd = t.TempDir()
	m := New(h, Config{
		Profile:     func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters:    map[string]cli.Adapter{"stub": a},
		HandoverDir: t.TempDir(),
		Prompt:      "-",
	})
	t.Cleanup(m.StopAll)
	return m
}

// hangs is how long a test waits for something that never comes.
const hangs = time.Minute

func mustCome(t *testing.T, what string, cond func() bool) {
	t.Helper()
	if !waitFor(hangs, cond) {
		t.Fatalf("never came: %s", what)
	}
}

func isStopping(m *Manager) func() bool {
	return func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.stopping
	}
}

func ends(t *testing.T, what string, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(hangs):
		t.Fatalf("%s did not end", what)
		return nil
	}
}

// messageStates are the states observed for a message, in order; "pending"
// and "handed" are message.sent before and after a process has it.
func (h *recordingHost) messageStates(id string) []string {
	var out []string
	for _, in := range h.snapshot() {
		switch a := in.Args.(type) {
		case core.MessageSentArgs:
			if a.ID == id && a.Pending {
				out = append(out, "pending")
			} else if a.ID == id {
				out = append(out, "handed")
			}
		case core.MessageStateArgs:
			if a.ID == id {
				out = append(out, a.State)
			}
		}
	}
	return out
}

func wantStates(t *testing.T, h *recordingHost, id string, want ...string) {
	t.Helper()
	got := h.messageStates(id)
	if len(got) != len(want) {
		t.Fatalf("message %s went %v, want %v", id, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("message %s went %v, want %v", id, got, want)
		}
	}
	if n := h.countKind(core.KindSendFailed); n != 0 {
		t.Fatalf("%d failed sends", n)
	}
}

// V0.start-survives-update (SPEC 3.3, Restart): a stop of fyrd while the
// agent starts leaves the message pending, for the next fyrd.
func TestShutdownDuringStartLeavesTheMessagePending(t *testing.T) {
	t.Parallel()
	a := &stubAdapter{gate: make(chan struct{})}
	h := &recordingHost{}
	m := shutdownManager(t, h, a)
	sent := make(chan error, 1)
	go func() {
		sent <- m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hello"}})
	}()
	mustCome(t, "the start", func() bool { return a.starts.Load() == 1 })
	m.StopAll()
	if err := ends(t, "the send", sent); err != nil {
		t.Fatalf("the send failed: %v", err)
	}
	wantStates(t, h, "m1", "pending")
	if h.countKind(core.KindRunEnded) != 0 {
		t.Fatal("a run ended that never began")
	}
}

// V0.start-survives-update: the owner's Stop during a start holds although
// fyrd stops before the start has ended, and StopAll returns only once the
// message's end is recorded: the next fyrd must not deliver it.
func TestStopDuringStartHoldsThroughShutdown(t *testing.T) {
	t.Parallel()
	a := &stubAdapter{gate: make(chan struct{}), deaf: true}
	h := &recordingHost{}
	m := shutdownManager(t, h, a)
	go m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hello"}})
	mustCome(t, "the start", func() bool { return a.starts.Load() == 1 })
	if err := m.Do("t1", core.Effect{Kind: core.EffectInterrupt}); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { m.StopAll(); stopped <- nil }()
	mustCome(t, "the shutdown", isStopping(m))
	close(a.gate)
	ends(t, "StopAll", stopped)
	wantStates(t, h, "m1", "pending", "cancelled")
}

// V0.start-survives-update: a delivery that comes to a running process only
// after fyrd began to let go of it writes nothing and stays pending.
func TestDeliveryAfterShutdownBeganWritesNothing(t *testing.T) {
	t.Parallel()
	writes := make(chan string, 4)
	a := &stubAdapter{onSend: func(_ *stubSession, text, _ string) { writes <- text }}
	h := &recordingHost{}
	m := shutdownManager(t, h, a)
	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	s.sendMu.Lock() // another message is being written
	sent := make(chan error, 1)
	go func() {
		sent <- m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hello"}})
	}()
	mustCome(t, "the message in the log", func() bool { return len(h.messageStates("m1")) == 1 })
	stopped := make(chan error, 1)
	go func() { m.StopAll(); stopped <- nil }()
	mustCome(t, "the shutdown", isStopping(m))
	s.sendMu.Unlock()
	if err := ends(t, "the send", sent); err != nil {
		t.Fatalf("the send failed: %v", err)
	}
	ends(t, "StopAll", stopped)
	if len(writes) != 0 {
		t.Fatalf("wrote %q while fyrd stopped", <-writes)
	}
	wantStates(t, h, "m1", "pending")
}

// V0.start-survives-update: the messages a process restart was to deliver
// again wait for the next fyrd when it stops during the new start.
func TestShutdownDuringRedeliveryLeavesTheMessagesPending(t *testing.T) {
	t.Parallel()
	a := &stubAdapter{gate: make(chan struct{})}
	h := &recordingHost{outbox: []core.OutMsg{{ID: "m1", State: "sent", Text: "one"}, {ID: "m2", State: "sent", Text: "two"}}}
	m := shutdownManager(t, h, a)
	done := make(chan error, 1)
	go func() { done <- m.Do("t1", core.Effect{Kind: core.EffectRestart}) }()
	mustCome(t, "the start", func() bool { return a.starts.Load() == 1 })
	m.StopAll()
	if err := ends(t, "the restart", done); err != nil {
		t.Fatalf("the restart failed: %v", err)
	}
	wantStates(t, h, "m1", "pending")
	wantStates(t, h, "m2", "pending")
}

// V0.start-survives-update: a handover that fyrd's own stop cut says nothing
// of a target that could not start; the next fyrd ends it as cut by the
// restart.
func TestShutdownDuringHandoverStartIsNotItsFailure(t *testing.T) {
	t.Parallel()
	a := &stubAdapter{gate: make(chan struct{})}
	h := &recordingHost{}
	m := shutdownManager(t, h, a)
	done := make(chan error, 1)
	go func() {
		done <- m.Do("t1", core.Effect{Kind: core.EffectHandover, HandoverFx: &core.HandoverFx{Profile: "other"}})
	}()
	mustCome(t, "the start", func() bool { return a.starts.Load() == 1 })
	m.StopAll()
	ends(t, "the handover", done)
	if n := h.countKind(core.KindHandoverFailed); n != 0 {
		t.Fatal("the shutdown was told as a handover that failed")
	}
}
