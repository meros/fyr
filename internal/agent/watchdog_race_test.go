package agent

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// watchdogSession is a session whose turn is live and has said nothing for an
// hour. Its own timers never fire: the test makes each look itself.
func watchdogSession(t *testing.T, h *blockingThreadHost, pressure func() (bool, string)) (*Manager, *session) {
	t.Helper()
	h.cwd = t.TempDir()
	m := New(h, Config{
		Profile:      func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters:     map[string]cli.Adapter{"stub": &stubAdapter{}},
		Prompt:       "-",
		SilentAfter:  30 * time.Minute,
		RestartAfter: time.Hour,
		Pressure:     pressure,
	})
	t.Cleanup(m.StopAll)
	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s.live = true
	s.lastOut = time.Now().Add(-time.Hour)
	m.mu.Unlock()
	return m, s
}

func (h *blockingThreadHost) lastKind(kinds ...string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.observations) - 1; i >= 0; i-- {
		for _, k := range kinds {
			if h.observations[i].Kind == k {
				return k
			}
		}
	}
	return ""
}

// V0.late-silence-mark: the agent answers after the look found its turn
// silent and before the mark. The turn is answered, nothing more comes, so a
// mark set then would stay and restart the agent.
func TestOutputDuringTheLookIsNotMarkedSilent(t *testing.T) {
	t.Parallel()
	h := &blockingThreadHost{}
	var m *Manager
	var s *session
	var speak bool
	m, s = watchdogSession(t, h, func() (bool, string) {
		if speak { // the look has decided and asks the pressure: the answer comes now
			speak = false
			m.mu.Lock()
			s.lastOut, s.answered = time.Now(), true
			m.mu.Unlock()
			m.heard(s)
		}
		return false, ""
	})
	speak = true
	m.checkSilence(s)
	if speak {
		t.Fatal("the look never asked the pressure")
	}
	if h.hasKind(core.KindUnresponsive) {
		t.Fatal("a turn that answered during the look was marked as silent")
	}
}

// V0.late-silence-mark: output that comes while the mark is being told is
// told after it, so the thread does not stay "not responding".
func TestMarkAndRecoveryAreToldInOrder(t *testing.T) {
	t.Parallel()
	h := &blockingThreadHost{}
	m, s := watchdogSession(t, h, nil)
	done := make(chan struct{})
	spoke := false
	h.onThread = func(string) {
		m.mu.Lock()
		marked := s.unresponsive
		m.mu.Unlock()
		if !marked || spoke {
			return
		}
		spoke = true // the mark is set and not yet told
		go func() { m.heard(s); close(done) }()
		select {
		case <-done:
		case <-time.After(100 * time.Millisecond): // it waits for the mark to be told, as it should
		}
	}
	m.checkSilence(s)
	if !spoke {
		t.Fatal("the turn was not marked")
	}
	<-done
	if k := h.lastKind(core.KindUnresponsive, core.KindResponsive); k != core.KindResponsive {
		t.Fatalf("the last word about the agent is %q, though it spoke after the mark", k)
	}
}

// V0.late-silence-mark: the same for a message: the CLI takes it after the
// check found it unread and before the mark.
func TestMessageTakenDuringTheCheckIsNotMarked(t *testing.T) {
	t.Parallel()
	h := &blockingThreadHost{cwd: t.TempDir()}
	var m *Manager
	var s *session
	asked := make(chan struct{})
	m = New(h, Config{
		Profile:      func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters:     map[string]cli.Adapter{"stub": &stubAdapter{}},
		Prompt:       "-",
		AckTimeout:   10 * time.Millisecond,
		SilentAfter:  time.Hour,
		RestartAfter: time.Hour,
		Pressure: func() (bool, string) { // only the ack check asks, once
			m.mu.Lock()
			s.out["m1"] = "read"
			m.mu.Unlock()
			m.heard(s)
			close(asked)
			return false, ""
		},
	})
	t.Cleanup(m.StopAll)
	var err error
	if s, err = m.ensure("t1"); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s.lifecycle = true
	s.out["m1"] = "sent"
	m.mu.Unlock()
	if err := m.write(s, "m1", []cli.Msg{{"type": "text", "text": "hi"}}); err != nil {
		t.Fatal(err)
	}
	<-asked
	time.Sleep(50 * time.Millisecond) // the mark would follow at once; one that does not come has nothing to wait on
	if h.hasKind(core.KindUnresponsive) {
		t.Fatal("a message taken during the check was marked as not taken")
	}
}
