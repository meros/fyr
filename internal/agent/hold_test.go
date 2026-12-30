package agent

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/runner"
)

// against the fake CLI: the gate hook may hold its
// answer until the command is admitted, the stream and other control
// requests go on meanwhile, and the owner's message or Stop ends the wait.

func (h *feedHost) said(prefix string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.summaries {
		if strings.HasPrefix(s, prefix) {
			return s
		}
	}
	return ""
}

// heldOnBash holds every Bash call until release closes, or its context ends.
type heldOnBash struct {
	release chan struct{}
	mu      sync.Mutex
	held    int
	cause   error
}

func (b *heldOnBash) onBash(c BashCall) BashAnswer {
	b.mu.Lock()
	b.held++
	b.mu.Unlock()
	select {
	case <-b.release:
		return BashAnswer{Note: "Waited 3 min in Fyr's heavy-job queue (memory was short) before it started."}
	case <-c.Ctx.Done():
		b.mu.Lock()
		b.cause = context.Cause(c.Ctx)
		b.mu.Unlock()
		return BashAnswer{Deny: "Heavy job (make test): " + context.Cause(c.Ctx).Error() + "; it did not run."}
	}
}

func (b *heldOnBash) waitHeld(t *testing.T) {
	t.Helper()
	if !waitFor(8*time.Second, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.held > 0 }) {
		t.Fatal("the gate hook was never asked")
	}
}

func TestHeavyHoldTheHookRunsTheCommandWhenItIsAdmitted(t *testing.T) {
	t.Parallel()
	h := &feedHost{cwd: t.TempDir()}
	m := fakeManager(t, h)
	b := &heldOnBash{release: make(chan struct{})}
	m.SetOnBash(b.onBash, nil)
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{Text: "heavy"}}); err != nil {
		t.Fatal(err)
	}
	b.waitHeld(t)
	// A held hook blocks nothing else: another control request is answered.
	done := make(chan error, 1)
	go func() {
		done <- m.Do("t1", core.Effect{Kind: core.EffectSetModel, ModelFx: &core.ModelFx{Model: "fake-model"}})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("set model while held: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a held hook blocked another control request")
	}
	if s := h.said("hook:"); s != "" {
		t.Fatalf("answered before its admission: %q", s)
	}
	close(b.release)
	var got string
	if !waitFor(8*time.Second, func() bool { got = h.said("hook:"); return got != "" }) {
		t.Fatal("the run did not end")
	}
	want := "hook: <nil>|<nil>|Waited 3 min in Fyr's heavy-job queue (memory was short) before it started.|timeout=3600"
	if got != want {
		t.Fatalf("the agent read %q, want %q", got, want)
	}
}

func TestHeavyHoldTheOwnersMessageEndsTheWait(t *testing.T) {
	t.Parallel()
	h := &feedHost{cwd: t.TempDir()}
	m := fakeManager(t, h)
	b := &heldOnBash{release: make(chan struct{})}
	m.SetOnBash(b.onBash, nil)
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{Text: "heavy"}}); err != nil {
		t.Fatal(err)
	}
	b.waitHeld(t)
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{Text: "how is it going?"}}); err != nil {
		t.Fatal(err)
	}
	var got string
	if !waitFor(8*time.Second, func() bool { got = h.said("hook:"); return got != "" }) {
		t.Fatal("the owner's message did not end the wait")
	}
	if !strings.HasPrefix(got, "hook: deny|Heavy job (make test): the owner's message ended Fyr's wait for room; it did not run.") {
		t.Fatalf("the agent read %q", got)
	}
	if !waitFor(8*time.Second, func() bool { return h.said("echo: how is it going?") != "" }) {
		t.Fatal("the owner's message was not read")
	}
}

func TestHeavyHoldTheOwnersStopEndsTheWait(t *testing.T) {
	t.Parallel()
	h := &feedHost{cwd: t.TempDir()}
	m := fakeManager(t, h)
	b := &heldOnBash{release: make(chan struct{})}
	m.SetOnBash(b.onBash, nil)
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{Text: "heavy"}}); err != nil {
		t.Fatal(err)
	}
	b.waitHeld(t)
	if err := m.Do("t1", core.Effect{Kind: core.EffectInterrupt}); err != nil {
		t.Fatal(err)
	}
	if !waitFor(8*time.Second, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.cause != nil }) {
		t.Fatal("Stop did not end the wait")
	}
	b.mu.Lock()
	cause := b.cause
	b.mu.Unlock()
	if he, ok := cause.(core.HoldEnded); !ok || he.Drop || !strings.Contains(he.Why, "Stop") {
		t.Fatalf("cause %#v", cause)
	}
}

func TestHeavyHoldTheProcessEndEndsTheWaitAndDropsThePlace(t *testing.T) {
	t.Parallel()
	h := &feedHost{cwd: t.TempDir()}
	m := fakeManager(t, h)
	b := &heldOnBash{release: make(chan struct{})}
	m.SetOnBash(b.onBash, nil)
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{Text: "heavy"}}); err != nil {
		t.Fatal(err)
	}
	b.waitHeld(t)
	m.Stop("t1")
	if !waitFor(8*time.Second, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.cause != nil }) {
		t.Fatal("the process's end did not end the wait")
	}
	b.mu.Lock()
	cause := b.cause
	b.mu.Unlock()
	if he, ok := cause.(core.HoldEnded); !ok || !he.Drop {
		t.Fatalf("cause %#v", cause)
	}
}

// When fyrd stops, the agent lives on in the runner and asks the next fyrd
// again: the wait ends, but the thread keeps its place in the queue
// (V0.update-waits-for-work).
func TestHeavyHoldARestartEndsTheWaitAndKeepsThePlace(t *testing.T) {
	t.Parallel()
	sock := runner.SocketPath(t.TempDir())
	srv := &runner.Server{Logf: t.Logf}
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	m := fakeManager(t, &feedHost{cwd: t.TempDir()})
	m.cfg.Runner = &runner.Client{Path: sock}
	b := &heldOnBash{release: make(chan struct{})}
	m.SetOnBash(b.onBash, nil)
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{Text: "heavy"}}); err != nil {
		t.Fatal(err)
	}
	b.waitHeld(t)
	m.StopAll()
	if !waitFor(8*time.Second, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.cause != nil }) {
		t.Fatal("the restart did not end the wait")
	}
	b.mu.Lock()
	cause := b.cause
	b.mu.Unlock()
	if he, ok := cause.(core.HoldEnded); !ok || he.Drop {
		t.Fatalf("cause %#v", cause)
	}
}
