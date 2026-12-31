package agent

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// V0.cancel-wins: each test forces one order of a permission request and its
// cancel through the host's hooks, with no sleep.

// cardHost keeps the open cards as core does.
type cardHost struct {
	cwd      string
	onThread func() // runs inside permission, before the request is registered
	onOpen   func() // runs once the request is registered, before its card is there
	mu       sync.Mutex
	cards    []core.Decision
	opened   int
}

func (h *cardHost) Apply(in core.Input) (any, error) {
	if in.Kind == core.KindDecisionOpened && h.onOpen != nil {
		h.onOpen()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch in.Kind {
	case core.KindDecisionOpened:
		h.opened++
		h.cards = append(h.cards, in.Args.(core.Decision))
	case core.KindDecisionGone:
		h.cards = slices.DeleteFunc(h.cards, func(d core.Decision) bool { return d.ID == in.Args.(string) })
	case core.KindProcessLost:
		h.cards = nil
	}
	return nil, nil
}

func (h *cardHost) Thread(id string) (core.Thread, bool) {
	if h.onThread != nil {
		h.onThread()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return core.Thread{ID: id, Profile: "stub", Cwd: h.cwd, SessionID: "s1", Decisions: slices.Clone(h.cards)}, true
}

func (h *cardHost) state() (cards, opened int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.cards), h.opened
}

func cancelWinsManager(h *cardHost) (*Manager, *session) {
	m := New(h, Config{Profile: func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} }})
	s := &session{thread: "t1", proc: "t1-abc", asks: map[string]chan core.Effect{}, reqs: map[string]*permRequest{}}
	m.sessions["t1"] = s
	return m, s
}

var askR1 = cli.PermissionRequest{ID: "r1", Tool: "AskUserQuestion", Input: map[string]any{}}

// deniedNoCard runs the request and checks that it is denied, no card is
// left and the session remembers nothing of it.
func deniedNoCard(t *testing.T, m *Manager, h *cardHost, s *session) {
	t.Helper()
	reply := make(chan cli.PermissionReply, 1)
	go func() { reply <- m.permission(s, askR1) }()
	select {
	case r := <-reply:
		if r.Allow {
			t.Fatal("a withdrawn request was allowed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the withdrawn request still waits for an answer")
	}
	if n, _ := h.state(); n != 0 {
		t.Fatalf("%d cards left open", n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(s.asks) != 0 || len(s.reqs) != 0 || len(s.adopted) != 0 {
		t.Fatalf("left behind: asks %d, reqs %d, adopted %d", len(s.asks), len(s.reqs), len(s.adopted))
	}
}

func TestCancelWinsBeforePermission(t *testing.T) {
	t.Parallel()
	h := &cardHost{}
	m, s := cancelWinsManager(h)
	hs := m.handlers(s)
	hs.Requested("r1")
	hs.Cancel("r1")
	deniedNoCard(t, m, h, s)
	if _, opened := h.state(); opened != 0 {
		t.Fatal("a card opened for a withdrawn request")
	}
}

func TestCancelWinsBeforeRegistration(t *testing.T) {
	t.Parallel()
	h := &cardHost{}
	m, s := cancelWinsManager(h)
	h.onThread = func() { m.cancelRequest(s, "r1") }
	deniedNoCard(t, m, h, s)
	if _, opened := h.state(); opened != 0 {
		t.Fatal("a card opened for a withdrawn request")
	}
}

func TestCancelWinsWhileCardOpens(t *testing.T) {
	t.Parallel()
	h := &cardHost{}
	m, s := cancelWinsManager(h)
	h.onOpen = func() { m.cancelRequest(s, "r1") }
	deniedNoCard(t, m, h, s)
	if _, opened := h.state(); opened != 1 {
		t.Fatal("the test did not reach the opening card")
	}
}

// adopted gives s the open card of r1 as attach does after a restart.
func adopted(h *cardHost, s *session) {
	id := decisionID(s.proc, "r1")
	h.cards = []core.Decision{{ID: id, Kind: core.DecisionAsk, Assignee: core.Owner}}
	s.asks[id] = make(chan core.Effect, 1)
	s.adopted = map[string]bool{id: true}
}

func TestCancelWinsOnAdoptedRequest(t *testing.T) {
	t.Parallel()
	h := &cardHost{}
	m, s := cancelWinsManager(h)
	adopted(h, s)
	m.requested(s, "r1") // the runner asks again
	m.cancelRequest(s, "r1")
	if n, _ := h.state(); n != 0 {
		t.Fatal("the cancel left the adopted card open")
	}
	deniedNoCard(t, m, h, s)
}

func TestCancelWinsOnAdoptedCardAlone(t *testing.T) {
	t.Parallel()
	h := &cardHost{}
	m, s := cancelWinsManager(h)
	adopted(h, s)
	m.cancelRequest(s, "r1") // the runner no longer has the request
	if n, _ := h.state(); n != 0 || len(s.asks) != 0 || len(s.adopted) != 0 {
		t.Fatalf("left behind: cards %d, asks %d, adopted %d", n, len(s.asks), len(s.adopted))
	}
}

func TestExitWhileCardOpens(t *testing.T) {
	t.Parallel()
	h := &cardHost{cwd: t.TempDir()}
	m := New(h, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": &stubAdapter{}},
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)
	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	h.onOpen = func() {
		s.c.Kill()
		<-s.gone // the exit is told in full before the card is there
	}
	deniedNoCard(t, m, h, s)
}
