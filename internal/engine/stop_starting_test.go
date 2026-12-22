package engine

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

type blockingInitAdapter struct {
	cli.Unimplemented
	started chan struct{}
	gate    chan struct{}
	sends   atomic.Int32
	starts  atomic.Int32
	once    sync.Once
}

func (a *blockingInitAdapter) ID() string                          { return "stub" }
func (a *blockingInitAdapter) Caps() cli.Caps                      { return cli.Caps{} }
func (a *blockingInitAdapter) Env(cli.Launch) ([]string, error)    { return nil, nil }
func (a *blockingInitAdapter) SessionsDir(cli.Auth) string         { return "" }
func (a *blockingInitAdapter) SessionFile(_, _, _ string) string   { return "" }
func (a *blockingInitAdapter) LoggedIn(cli.Auth) bool              { return true }
func (a *blockingInitAdapter) CopySession(_, _, _, _ string) error { return nil }

func (a *blockingInitAdapter) Start(_ cli.Launch, _ cli.Handlers) (cli.Session, error) {
	n := a.starts.Add(1)
	return &blockingInitSession{a: a, block: n == 1, out: make(chan cli.Batch, 16), done: make(chan struct{})}, nil
}

type blockingInitSession struct {
	a     *blockingInitAdapter
	block bool
	out   chan cli.Batch
	done  chan struct{}
	once  sync.Once
}

func (s *blockingInitSession) Events() <-chan cli.Batch               { return s.out }
func (s *blockingInitSession) Done() <-chan struct{}                  { return s.done }
func (s *blockingInitSession) Err() error                             { return nil }
func (s *blockingInitSession) Interrupt(context.Context) error        { return nil }
func (s *blockingInitSession) SetModel(context.Context, string) error { return nil }
func (s *blockingInitSession) CancelMessage(context.Context, string) (bool, error) {
	return false, nil
}
func (s *blockingInitSession) Close() error {
	s.once.Do(func() { close(s.out); close(s.done) })
	return nil
}
func (s *blockingInitSession) Kill() { s.Close() }

func (s *blockingInitSession) Initialize(ctx context.Context, _ cli.Checkpoints) (cli.Msg, error) {
	if s.block {
		s.a.once.Do(func() { close(s.a.started) })
		select {
		case <-s.a.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return cli.Msg{}, nil
}

func (s *blockingInitSession) SendUser(content []cli.Msg, _ string) error {
	s.a.sends.Add(1)
	text := ""
	for _, c := range content {
		if t, ok := c["text"].(string); ok {
			text += t
		}
	}
	go func() {
		s.out <- cli.Batch{Events: []cli.Event{
			cli.Message{Role: cli.Assistant, Blocks: []cli.Block{cli.Text{Text: "echo: " + text}}},
			cli.TurnEnded{Text: "echo: " + text},
		}}
	}()
	return nil
}

// V0.stop-while-starting: pressing Stop while a new thread is still Starting
// aborts startup cleanly without executing a turn or marking the thread Failed,
// and a follow-up message runs normally.
func TestInterruptWhileStartingIsNotAFailure(t *testing.T) {
	t.Parallel()
	ad := &blockingInitAdapter{started: make(chan struct{}), gate: make(chan struct{})}
	dir := t.TempDir()
	h := startHarnessWith(t, dir, filepath.Join(dir, "fyr.db"), time.Minute, nil, nil, func(cfg *agent.Config) {
		cfg.Profile = func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} }
		cfg.Adapters = map[string]cli.Adapter{"stub": ad}
		cfg.Prompt = "-"
	})

	id := h.create("wrong model oops")
	select {
	case <-ad.started:
	case <-time.After(3 * time.Second):
		t.Fatal("adapter did not reach Initialize")
	}

	if r := h.cmd("thread.interrupt", id, nil); !r.OK {
		close(ad.gate)
		t.Fatalf("thread.interrupt while Starting failed: %+v", r)
	}

	th := h.wait(id, "stopped cleanly after starting interrupt", func(th core.Thread, a core.Attention) bool {
		return !th.Running && th.Starting == nil && len(th.Outbox) == 0 && a.State == core.Seen
	})
	close(ad.gate)

	if th.Failure != nil {
		t.Fatalf("interrupt while starting became a failure: %+v", th.Failure)
	}
	if ad.sends.Load() != 0 {
		t.Fatalf("SendUser ran %d times despite Stop during startup", ad.sends.Load())
	}

	// Follow-up send starts a fresh session and finishes cleanly.
	if r := h.cmd("thread.send", id, core.Args{"text": "retry cleanly"}); !r.OK {
		t.Fatalf("follow-up send: %+v", r)
	}
	th = h.wait(id, "done after follow-up send", state(core.Done))
	if th.Summary != "echo: retry cleanly" {
		t.Fatalf("summary = %q, want %q", th.Summary, "echo: retry cleanly")
	}
}
