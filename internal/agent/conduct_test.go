package agent

import (
	"strings"
	"testing"
)

// Decision 0048: a message the agent already has (accepted) cannot be taken
// back; Fyr says so without asking the CLI.
func TestCancelRefusesAnAcceptedMessage(t *testing.T) {
	t.Parallel()
	m := stubManager(t, &stubAdapter{})
	s := &session{thread: "t1", out: map[string]string{"m1": "accepted"}, cancelling: map[string]bool{}}
	m.mu.Lock()
	m.sessions["t1"] = s
	m.mu.Unlock()
	// Out before StopAll (registered first, so run last): s has no process.
	t.Cleanup(func() { m.mu.Lock(); delete(m.sessions, "t1"); m.mu.Unlock() })
	err := m.cancelMessage("t1", "m1")
	if err == nil || !strings.Contains(err.Error(), "next step") {
		t.Fatalf("cancel of an accepted message: %v", err)
	}
	if s.out["m1"] != "accepted" || s.cancelling["m1"] {
		t.Fatalf("state after the refused cancel: out %q cancelling %v", s.out["m1"], s.cancelling["m1"])
	}
}
