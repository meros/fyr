package clikit

import (
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

func TestEmitterConcurrentSendAndClose(t *testing.T) {
	t.Parallel()
	for iter := 0; iter < 200; iter++ {
		e := NewEmitter[int](4)
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := 0; i < 50; i++ {
					e.Send(id*100 + i)
				}
			}(g)
		}
		go func() {
			for range e.Chan() {
			}
		}()
		e.Close()
		e.Close() // idempotent
		wg.Wait()
		if e.Send(999) {
			t.Fatal("Send succeeded after Close")
		}
	}
}

func TestEmitterUnblocksFullBufferOnClose(t *testing.T) {
	t.Parallel()
	e := NewEmitter[int](1)
	if !e.Send(1) {
		t.Fatal("first send failed")
	}
	done := make(chan bool, 1)
	go func() {
		done <- e.Send(2) // blocks because buffer is full and nobody reads
	}()
	time.Sleep(10 * time.Millisecond)
	e.Close()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("blocked Send returned true after Close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked Send did not unblock on Close")
	}
}

func TestPendingConcurrentResolveAndClose(t *testing.T) {
	t.Parallel()
	for iter := 0; iter < 100; iter++ {
		var p Pending[int]
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				// One id each, as Next gives every real caller (V0.pending-test-flake).
				id := strconv.Itoa(i)
				ch, drop, ok := p.Register(id)
				defer drop()
				if !ok {
					_, open := <-ch
					if open {
						t.Errorf("closed Pending returned open channel")
					}
					return
				}
				// Either Resolve delivers the answer or Close got here first.
				resolved := p.Resolve(id, i)
				v, open := <-ch
				if open != resolved || open && v != i {
					t.Errorf("id %s: got %d, open %v, resolved %v", id, v, open, resolved)
				}
			}(g)
		}
		p.Close()
		wg.Wait()
		if p.Len() != 0 {
			t.Fatalf("len = %d after Close", p.Len())
		}
		ch, drop, ok := p.Register("late")
		drop()
		if ok {
			t.Fatal("Register succeeded after Close")
		}
		if _, open := <-ch; open {
			t.Fatal("late Register channel was open")
		}
	}
}

func TestTurnQueueAndHelpers(t *testing.T) {
	t.Parallel()
	var q turnQueue
	q.Push(cli.QueuedMessage{ID: "a"})
	q.Push(cli.QueuedMessage{ID: "b"})
	q.PushFront(cli.QueuedMessage{ID: "front"})
	if q.Len() != 3 {
		t.Fatalf("len = %d, want 3", q.Len())
	}
	if !q.Cancel("a") || q.Cancel("missing") {
		t.Fatal("Cancel mismatch")
	}
	m, ok := q.Pop()
	if !ok || m.ID != "front" {
		t.Fatalf("Pop = %+v, %v", m, ok)
	}
	rest := q.Drain()
	if len(rest) != 1 || rest[0].ID != "b" || q.Len() != 0 {
		t.Fatalf("Drain = %+v, len = %d", rest, q.Len())
	}
	if !IsSlashCommand([]cli.Msg{{"type": "text", "text": " /help"}}) || IsSlashCommand([]cli.Msg{{"type": "text", "text": "hello /help"}}) {
		t.Fatal("IsSlashCommand mismatch")
	}
	if !MatchesToolPattern("mcp__fyr__ask", []string{"mcp__fyr__*"}) || MatchesToolPattern("Bash", []string{"mcp__fyr__*"}) {
		t.Fatal("MatchesToolPattern mismatch")
	}
	if NeedsPermission("auto", "Bash", nil) || !NeedsPermission("default", "Bash", nil) || NeedsPermission("default", "Read", nil) || NeedsPermission("acceptEdits", "Edit", nil) || !NeedsPermission("acceptEdits", "Bash", nil) {
		t.Fatal("NeedsPermission mismatch")
	}
}
