package core

import (
	"testing"
	"time"
)

// Decision 0048: the session says when it reads a message sent during a
// turn, and the thread keeps what the session now running said.
func TestSessionSaysWhenItReads(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	now := time.Now()
	session := func(reads string) {
		in := Input{Source: Observer(ObsProcess), Kind: KindSession, Args: SessionArgs{SessionID: "s1", Reads: reads}}
		next, _, _, err := Reduce(th, nil, in, now)
		if err != nil {
			t.Fatal(err)
		}
		th = next
	}
	session("turn")
	if th.Conduct.Reads != "turn" {
		t.Fatalf("reads %q, want turn", th.Conduct.Reads)
	}
	session("") // a session that does not say keeps what the thread knows
	if th.Conduct.Reads != "turn" {
		t.Fatalf("reads %q after a silent session, want turn", th.Conduct.Reads)
	}
	session("step") // a handover to another CLI
	if th.Conduct.Reads != "step" {
		t.Fatalf("reads %q after a handover, want step", th.Conduct.Reads)
	}
}

// Decision 0048: an accepted message is unread: it stays in the outbox
// until the agent reads it.
func TestAcceptedMessageStaysUnread(t *testing.T) {
	t.Parallel()
	th := &Thread{}
	SetOutbox(th, "m1", "sent")
	SetOutbox(th, "m1", "accepted")
	if len(th.Outbox) != 1 || th.Outbox[0].State != "accepted" {
		t.Fatalf("outbox %+v, want m1 accepted", th.Outbox)
	}
	if p := checkOutboxInvalid(th); p != "" {
		t.Fatalf("invariant: %s", p)
	}
	SetOutbox(th, "m1", "read")
	if len(th.Outbox) != 0 {
		t.Fatalf("outbox %+v after read", th.Outbox)
	}
}
