package core

import "testing"

// V0.settled-self-turn: a settled thread whose CLI still lives on for its
// background work can start a turn by itself (a task notice wakes it). That
// run is real work, so it revives the thread; it must not leave it settled
// (thread-settled-run-started).
func TestSelfStartedTurnRevivesSettledThread(t *testing.T) {
	t.Parallel()
	now := at(1)
	th := &Thread{ID: "t1", Settle: Settle{At: ptr(at(0))}}
	in := Input{Source: Observer(ObsProcess), Kind: KindRunStarted, Thread: "t1"}
	after, v, res, err := Reduce(th, &View{User: Owner, Entity: "t1"}, in, now)
	if err != nil {
		t.Fatal(err)
	}
	if !after.Running || after.Settle.At != nil {
		t.Fatalf("running=%v settle=%+v", after.Running, after.Settle)
	}
	if vs := CheckTransition(th, v, after, v, in, res, now, nil); len(vs) > 0 {
		t.Fatalf("%+v", vs)
	}
}

// V0.settled-message-first: a first message sent by the process observer
// (the CLI restarted and took a queued message) starts a run; on a settled
// thread that run revives it, like a self-started turn.
func TestFirstMessageSentRevivesSettledThread(t *testing.T) {
	t.Parallel()
	now := at(1)
	th := &Thread{ID: "t1", Settle: Settle{At: ptr(at(0))}}
	in := Input{Source: Observer(ObsProcess), Kind: KindMessageSent, Thread: "t1", Args: MessageSentArgs{ID: "m1", First: true}}
	after, v, res, err := Reduce(th, &View{User: Owner, Entity: "t1"}, in, now)
	if err != nil {
		t.Fatal(err)
	}
	if !after.Running || after.Settle.At != nil {
		t.Fatalf("running=%v settle=%+v", after.Running, after.Settle)
	}
	if vs := CheckTransition(th, v, after, v, in, res, now, nil); len(vs) > 0 {
		t.Fatalf("%+v", vs)
	}
}
