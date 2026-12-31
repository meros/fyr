package agycli

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// TestSendAndCancelDuringExitNoPanic hammers SendUser (steer + queued) and
// CancelMessage concurrently with process exit. Before using a close-safe
// emitter and holding promptMu/emitMu, this panicked with "send on closed channel".
func TestSendAndCancelDuringExitNoPanic(t *testing.T) {
	t.Parallel()
	for iter := 0; iter < 100; iter++ {
		p := newChanPipe()
		s := openACP(p, acpSpec{
			SessionID:       "s1",
			Model:           "m1",
			Steers:          true,
			ReattachRunning: true,
		}, cli.Handlers{}, true)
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

// TestPermissionAfterExitBeforeTool verifies that if the ACP process exits
// while BeforeTool is blocking, handleServerRequest checks session liveness
// before recording openPerms or calling Permission.
func TestPermissionAfterExitBeforeTool(t *testing.T) {
	t.Parallel()
	p := newChanPipe()
	inBefore := make(chan struct{})
	releaseBefore := make(chan struct{})
	var permCalled atomic.Bool

	s := openACP(p, acpSpec{
		SessionID: "s1",
		Model:     "m1",
	}, cli.Handlers{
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

	req, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "session/request_permission",
		"params": map[string]any{
			"sessionId": "s1",
			"toolCall": map[string]any{
				"toolCallId": "call-1",
				"name":       "run_command",
				"args":       map[string]any{"CommandLine": "echo hi"},
			},
			"options": []any{
				map[string]any{"optionId": "allow", "kind": "allow_once"},
				map[string]any{"optionId": "deny", "kind": "reject_once"},
			},
		},
	})
	p.push(string(req))

	select {
	case <-inBefore:
	case <-time.After(hangLimit):
		t.Fatal("BeforeTool was not entered")
	}

	p.Kill()
	select {
	case <-s.Done():
	case <-time.After(hangLimit):
		t.Fatal("session did not exit")
	}
	close(releaseBefore)
	time.Sleep(50 * time.Millisecond)

	if permCalled.Load() {
		t.Fatal("Permission was called after session exited")
	}
	s.mu.Lock()
	n := len(s.openPerms)
	s.mu.Unlock()
	if n != 0 {
		t.Fatalf("openPerms has %d leaked entries after exit", n)
	}
}

// TestPermissionIsNotedFirst: the request is noted before Permission gets it,
// so the Cancel of an exit in between is not lost (V0.cancel-wins).
func TestPermissionIsNotedFirst(t *testing.T) {
	t.Parallel()
	p := newChanPipe()
	noted := make(chan string, 1)
	asked := make(chan bool, 1)
	s := openACP(p, acpSpec{SessionID: "s1", Model: "m1", PermissionMode: "default"}, cli.Handlers{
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
	p.push(`{"jsonrpc":"2.0","id":7,"method":"session/request_permission","params":{"sessionId":"s1","toolCall":{"toolCallId":"c1","name":"run_command","args":{"CommandLine":"echo hi"}},"options":[{"optionId":"deny","kind":"reject_once"}]}}`)
	select {
	case ok := <-asked:
		if !ok {
			t.Fatal("Permission ran before its request was noted")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Permission was not called")
	}
}
