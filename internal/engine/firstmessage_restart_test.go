package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/core"
	rnr "github.com/meros/fyr/internal/runner"
)

// V0.first-message-restart: a message the owner sent while its delivery
// waited (here the freeze; in the field the process start) dies with the
// Fyr that held it. The next Fyr adopts the kept process and delivers the
// message itself, with no second message from the owner, and only once.
func TestPendingMessageSurvivesRestart(t *testing.T) {
	t.Parallel()
	sock := rnr.SocketPath(t.TempDir())
	srv := &rnr.Server{Logf: testLogf(t)}
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	rc := &rnr.Client{Path: sock}
	dir := t.TempDir()
	db := dir + "/fyr.db"

	h := startHarnessWith(t, dir, db, time.Minute, rc, nil)
	id := h.create("first")
	h.wait(id, "done", state(core.Done))
	if th, _ := h.e.Thread(id); len(th.Outbox) != 0 {
		t.Fatalf("a delivered message stays in the outbox: %+v", th.Outbox)
	}

	// The send is recorded, its delivery waits, and Fyr stops before it
	// writes the message to the process.
	h.m.Freeze()
	if r := h.cmd("thread.send", id, core.Args{"text": "second words"}); !r.OK {
		t.Fatalf("send: %+v", r)
	}
	th := h.wait(id, "the send recorded", func(t core.Thread, _ core.Attention) bool { return len(t.Outbox) == 1 })
	if len(th.Outbox) != 1 || !th.Outbox[0].Pending || th.Outbox[0].Text != "second words" {
		t.Fatalf("the waiting message is not pending with its words: %+v", th.Outbox)
	}
	h.m.StopAll()
	h.e.st.Close()

	procs, err := rc.List()
	if err != nil || len(procs) != 1 || procs[0].Exited {
		t.Fatalf("runner list: %+v %v", procs, err)
	}
	h2 := startHarnessWith(t, dir, db, time.Minute, rc, agent.Kept(procs))
	th2, _ := h2.e.Thread(id)
	if len(th2.Outbox) != 1 || th2.Starting == nil || th2.Failure != nil {
		t.Fatalf("after restart: outbox %+v starting %v failure %+v", th2.Outbox, th2.Starting, th2.Failure)
	}
	h2.m.Adopt(procs)
	if err := h2.e.ResumeEffects(); err != nil {
		t.Fatal(err)
	}
	th2 = h2.wait(id, "the pending message answered", func(t core.Thread, _ core.Attention) bool {
		return !t.Running && strings.Contains(t.Summary, "second words")
	})
	if len(th2.Outbox) != 0 || th2.Failure != nil {
		t.Fatalf("outbox %+v failure %+v", th2.Outbox, th2.Failure)
	}
	// Once: the conversation holds the owner's message one time.
	evs := h2.events(id)
	n := 0
	for _, ev := range evs {
		if ev.Type == "user" && strings.Contains(string(ev.Data), "second words") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the message is in the conversation %d times", n)
	}
}
