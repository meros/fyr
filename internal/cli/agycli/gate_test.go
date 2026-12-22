package agycli

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// V0.cli-adapter-contract: agy runs in its default mode, so it asks before
// each command; Fyr's Bash gate runs on every one, and Fyr's own mode decides
// whether the owner is asked: auto and bypass run the command, default asks.
func TestAgyGatesEveryCommandAndAnswersByFyrsMode(t *testing.T) {
	t.Parallel()
	for mode, wantAsk := range map[string]bool{"auto": false, "bypassPermissions": false, "default": true} {
		p := newChanPipe()
		var checked, asked atomic.Int32
		s := openACP(p, acpSpec{SessionID: "s1", Model: "m1", PermissionMode: mode}, cli.Handlers{
			BeforeTool: func(c cli.ToolCheck) cli.Verdict {
				checked.Add(1)
				if c.Tool != "Bash" || c.Input["command"] != "echo hi" {
					t.Errorf("%s: checked %+v", mode, c)
				}
				return cli.Verdict{}
			},
			Permission: func(cli.PermissionRequest) cli.PermissionReply {
				asked.Add(1)
				return cli.Allow(nil)
			},
		}, true)
		go func() {
			for range s.Events() {
			}
		}()
		req, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 7, "method": "session/request_permission",
			"params": map[string]any{
				"sessionId": "s1",
				"toolCall":  map[string]any{"toolCallId": "call-1", "name": "run_command", "args": map[string]any{"CommandLine": "echo hi"}},
				"options": []any{
					map[string]any{"optionId": "allow", "kind": "allow_once"},
					map[string]any{"optionId": "deny", "kind": "reject_once"},
				},
			},
		})
		p.push(string(req))
		var reply string
		for reply == "" {
			select {
			case b := <-p.written:
				if strings.Contains(string(b), `"id":7`) {
					reply = string(b)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("%s: no reply to the permission request", mode)
			}
		}
		if !strings.Contains(reply, `"optionId":"allow"`) {
			t.Errorf("%s: reply %s", mode, reply)
		}
		if checked.Load() != 1 || (asked.Load() == 1) != wantAsk {
			t.Errorf("%s: checked %d asked %d, want ask %v", mode, checked.Load(), asked.Load(), wantAsk)
		}
		p.Kill()
		<-s.Done()
	}
	for mode, want := range map[string]string{"": "default", "auto": "default", "acceptEdits": "default", "bypassPermissions": "default", "dontAsk": "default", "default": "default", "plan": "plan"} {
		if got := mapPermissionMode(mode); got != want {
			t.Errorf("mapPermissionMode(%q) = %q, want %q", mode, got, want)
		}
	}
}
