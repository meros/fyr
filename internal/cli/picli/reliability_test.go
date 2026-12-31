package picli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

type piTestPipe struct {
	in       chan []byte
	mu       sync.Mutex
	closed   bool
	writeErr error
}

func newPiTestPipe() *piTestPipe {
	return &piTestPipe{in: make(chan []byte, 64)}
}

func (p *piTestPipe) push(line string) {
	p.in <- []byte(line)
}

func (p *piTestPipe) setWriteErr(err error) {
	p.mu.Lock()
	p.writeErr = err
	p.mu.Unlock()
}

func (p *piTestPipe) WriteLine([]byte) error {
	p.mu.Lock()
	err := p.writeErr
	p.mu.Unlock()
	return err
}

func (p *piTestPipe) ReadLine() ([]byte, int64, error) {
	b, ok := <-p.in
	if !ok {
		return nil, 0, io.EOF
	}
	return b, 0, nil
}

func (p *piTestPipe) CloseInput() error { p.Kill(); return nil }
func (p *piTestPipe) Wait() error       { return nil }
func (p *piTestPipe) Ack(int64, []int64) {
}
func (p *piTestPipe) Pid() int { return 42 }
func (p *piTestPipe) Kill() {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.in)
	}
	p.mu.Unlock()
}

// TestSendAndCancelDuringExitNoPanic hammers SendUser (steer + queued) and
// CancelMessage concurrently with process exit. Before using a close-safe
// emitter and tracking background prompt goroutines, this panicked with
// "send on closed channel".
func TestSendAndCancelDuringExitNoPanic(t *testing.T) {
	t.Parallel()
	for iter := 0; iter < 100; iter++ {
		p := newPiTestPipe()
		s := open(p, spec{Session: "s1", Model: "p/m", Running: true}, cli.Handlers{}, true)
		drained := make(chan struct{})
		go func() {
			defer close(drained)
			for range s.Events() {
			}
		}()

		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				_ = s.SendUser([]cli.Msg{{"type": "text", "text": "steer"}}, "m-steer")
				_ = s.SendUser([]cli.Msg{{"type": "text", "text": "/help"}}, "m-cmd")
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				_, _ = s.CancelMessage(context.Background(), "m-cmd")
			}
		}()
		go func() {
			defer wg.Done()
			p.Kill()
		}()
		wg.Wait()
		<-s.Done()
		<-drained
	}
}

// TestSteerWriteErrorRollsBack verifies that a failed steer write does not
// leave stale message IDs in the turn's messages or its unread steers.
func TestSteerWriteErrorRollsBack(t *testing.T) {
	t.Parallel()
	p := newPiTestPipe()
	s := open(p, spec{Session: "s1", Model: "p/m", Running: true}, cli.Handlers{}, true)
	defer func() {
		p.Kill()
		for range s.Events() {
		}
		<-s.Done()
	}()

	p.setWriteErr(errors.New("broken pipe"))
	err := s.SendUser([]cli.Msg{{"type": "text", "text": "hello"}}, "msg-fail")
	if err == nil {
		t.Fatal("expected SendUser write error")
	}
	s.mu.Lock()
	accepted := s.turns.Accepted()
	turnIDs := s.turns.End()
	s.mu.Unlock()
	if len(turnIDs) != 0 || accepted {
		t.Fatalf("failed steer left turnIDs=%v accepted=%v, want empty", turnIDs, accepted)
	}
}

// TestPermissionAfterExitBeforeTool verifies that if the process exits while
// BeforeTool is blocking, handle uiRequest does not enter Permission or leak
// an openAsk.
func TestPermissionAfterExitBeforeTool(t *testing.T) {
	t.Parallel()
	p := newPiTestPipe()
	inBefore := make(chan struct{})
	releaseBefore := make(chan struct{})
	var permCalled atomic.Bool

	s := open(p, spec{Session: "s1", Model: "p/m", PermissionMode: "default"}, cli.Handlers{
		BeforeTool: func(cli.ToolCheck) cli.Verdict {
			close(inBefore)
			<-releaseBefore
			return cli.Verdict{}
		},
		Permission: func(cli.PermissionRequest) cli.PermissionReply {
			permCalled.Store(true)
			return cli.Allow(nil)
		},
	}, true)
	go func() {
		for range s.Events() {
		}
	}()

	payload, _ := json.Marshal(map[string]any{
		"kind":  "tool",
		"tool":  "bash",
		"id":    "call-1",
		"input": map[string]any{"command": "echo hi"},
	})
	req, _ := json.Marshal(map[string]any{
		"type":        "extension_ui_request",
		"id":          "ui-1",
		"method":      "input",
		"title":       "fyr",
		"placeholder": string(payload),
	})
	p.push(string(req))

	select {
	case <-inBefore:
	case <-time.After(2 * time.Second):
		t.Fatal("BeforeTool was not entered")
	}

	p.Kill()
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session did not exit")
	}
	close(releaseBefore)
	// Give the goroutine a moment to proceed past BeforeTool.
	time.Sleep(50 * time.Millisecond)

	if permCalled.Load() {
		t.Fatal("Permission was called after session exited")
	}
	s.mu.Lock()
	n := len(s.openAsks)
	s.mu.Unlock()
	if n != 0 {
		t.Fatalf("openAsks has %d leaked entries after exit", n)
	}
}

// TestPermissionIsNotedFirst: the request is noted before Permission gets it,
// so the Cancel of an exit in between is not lost (V0.cancel-wins).
func TestPermissionIsNotedFirst(t *testing.T) {
	t.Parallel()
	p := newPiTestPipe()
	noted := make(chan string, 1)
	asked := make(chan bool, 1)
	s := open(p, spec{Session: "s1", Model: "p/m", PermissionMode: "default"}, cli.Handlers{
		Requested: func(id string) { noted <- id },
		Permission: func(r cli.PermissionRequest) cli.PermissionReply {
			select {
			case id := <-noted:
				asked <- id == r.ID
			default:
				asked <- false
			}
			return cli.Deny("no")
		},
	}, true)
	go func() {
		for range s.Events() {
		}
	}()
	t.Cleanup(func() { p.Kill(); <-s.Done() })
	p.push(`{"type":"extension_ui_request","id":"ui-1","method":"input","title":"fyr","placeholder":"{\"kind\":\"tool\",\"tool\":\"bash\",\"id\":\"c1\",\"input\":{\"command\":\"echo hi\"}}"}`)
	select {
	case ok := <-asked:
		if !ok {
			t.Fatal("Permission ran before its request was noted")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Permission was not called")
	}
}
