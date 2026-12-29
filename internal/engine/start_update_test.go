package engine

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// brokenAdapter is a CLI that never starts.
type brokenAdapter struct{ blockingInitAdapter }

func (a *brokenAdapter) Start(cli.Launch, cli.Handlers) (cli.Session, error) {
	a.starts.Add(1)
	return nil, errors.New("not logged in")
}

func stubOn(ad cli.Adapter) func(*agent.Config) {
	return func(cfg *agent.Config) {
		cfg.Profile = func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} }
		cfg.Adapters = map[string]cli.Adapter{"stub": ad}
		cfg.Prompt = "-"
	}
}

// stopWhileStarting makes a thread whose agent is still starting and stops
// fyrd, as an update does. It returns the thread and its waiting message.
func stopWhileStarting(t *testing.T, dir, db string) (id, msg string) {
	t.Helper()
	ad := &blockingInitAdapter{started: make(chan struct{}), gate: make(chan struct{})}
	h := startHarnessWith(t, dir, db, time.Minute, nil, nil, stubOn(ad))
	id = h.create("do the work")
	select {
	case <-ad.started:
	case <-time.After(hangAfter):
		t.Fatal("the agent's start never began")
	}
	h.m.Closing()
	h.m.StopAll()
	th, _ := h.e.Thread(id)
	if th.Failure != nil || len(th.Outbox) != 1 || !th.Outbox[0].Pending {
		t.Fatalf("after the stop: failure %+v outbox %+v", th.Failure, th.Outbox)
	}
	h.e.st.Close()
	return id, th.Outbox[0].ID
}

// V0.start-survives-update (SPEC 3.3, Restart): an update while an agent
// starts costs nothing. The next fyrd starts the agent and delivers the same
// message once; no run failed, nothing is lost, nobody presses Retry.
func TestUpdateDuringAgentStartDeliversTheMessage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")
	id, msg := stopWhileStarting(t, dir, db)

	ad := &blockingInitAdapter{started: make(chan struct{}), gate: make(chan struct{})}
	close(ad.gate)
	h := startHarnessWith(t, dir, db, time.Minute, nil, nil, stubOn(ad))
	if th, _ := h.e.Thread(id); th.Starting == nil || th.Failure != nil || len(th.Outbox) != 1 || th.Outbox[0].ID != msg {
		t.Fatalf("after the restart: starting %v failure %+v outbox %+v", th.Starting, th.Failure, th.Outbox)
	}
	if err := h.e.ResumeEffects(); err != nil {
		t.Fatal(err)
	}
	h.wait(id, "the message answered", func(t core.Thread, _ core.Attention) bool {
		return !t.Running && t.Summary == "echo: do the work"
	})
	if n := ad.sends.Load(); n != 1 {
		t.Fatalf("the message was written %d times", n)
	}
	users := 0
	for _, ev := range h.events(id) {
		d := string(ev.Data)
		switch {
		case ev.Type == "user":
			users++
		case ev.Type == "message.state" && strings.Contains(d, "lost"),
			ev.Type == "run.ended" && strings.Contains(d, "failure"):
			t.Fatalf("the update shows in the thread: %s %s", ev.Type, d)
		}
	}
	if users != 1 {
		t.Fatalf("the message is in the conversation %d times", users)
	}
}

// V0.start-survives-update: a CLI that cannot start is still a failure the
// owner sees, after one try by the next fyrd.
func TestBrokenStartAfterUpdateFailsOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")
	id, _ := stopWhileStarting(t, dir, db)

	ad := &brokenAdapter{}
	h := startHarnessWith(t, dir, db, time.Minute, nil, nil, stubOn(ad))
	if err := h.e.ResumeEffects(); err != nil {
		t.Fatal(err)
	}
	th := h.wait(id, "the failure", func(t core.Thread, _ core.Attention) bool { return t.Failure != nil })
	if len(th.Outbox) != 0 || !strings.Contains(th.Failure.Message, "not logged in") || ad.starts.Load() != 1 {
		t.Fatalf("outbox %+v failure %+v starts %d", th.Outbox, th.Failure, ad.starts.Load())
	}
}
