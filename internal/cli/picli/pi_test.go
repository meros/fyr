package picli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// These tests run the real `pi` (skipped where it is not installed) against
// a fake OpenAI-compatible model server, so the adapter is proved against
// pi's own RPC, extension loading and tool calls.

// fakeModel answers chat completions: each request gets the next of the
// replies its script picks from the conversation so far.
type fakeModel struct {
	mu    sync.Mutex
	reqs  []map[string]any
	reply func(msgs []any) (text string, tool string, args string)
	hold  chan struct{} // when set, the first request waits for it
}

func (f *fakeModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("content-type", "application/json")
		io.WriteString(w, `{"data":[{"id":"fake-1"}]}`)
		return
	}
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	first := len(f.reqs) == 0
	f.reqs = append(f.reqs, body)
	hold := f.hold
	f.mu.Unlock()
	if first && hold != nil {
		<-hold
	}
	msgs, _ := body["messages"].([]any)
	text, tool, args := f.reply(msgs)
	w.Header().Set("content-type", "text/event-stream")
	ev := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	base := map[string]any{"id": "c1", "object": "chat.completion.chunk", "model": "fake-1"}
	with := func(choice map[string]any, extra ...map[string]any) map[string]any {
		m := map[string]any{"choices": []any{choice}}
		for k, v := range base {
			m[k] = v
		}
		for _, e := range extra {
			for k, v := range e {
				m[k] = v
			}
		}
		return m
	}
	usage := map[string]any{"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}}
	if tool != "" {
		ev(with(map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
			"index": 0, "id": fmt.Sprintf("call_%d", len(msgs)), "type": "function", "function": map[string]any{"name": tool, "arguments": args}}}}}))
		ev(with(map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"}, usage))
	} else {
		ev(with(map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": text}}))
		ev(with(map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}, usage))
	}
	io.WriteString(w, "data: [DONE]\n\n")
}

func (f *fakeModel) requests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any{}, f.reqs...)
}

// conv is a request's messages as one text, to look for what reached the model.
func conv(req map[string]any) string {
	b, _ := json.Marshal(req["messages"])
	return string(b)
}

func lastRole(msgs []any) string {
	if len(msgs) == 0 {
		return ""
	}
	m, _ := msgs[len(msgs)-1].(map[string]any)
	r, _ := m["role"].(string)
	return r
}

func hasTool(msgs []any) bool {
	for _, x := range msgs {
		if m, _ := x.(map[string]any); m["role"] == "tool" {
			return true
		}
	}
	return false
}

// offline keeps pi from reaching pi.dev at start.
var offline = []string{"PI_OFFLINE=1"}

// setup is a pi config folder whose one provider is the fake model server.
func setup(t *testing.T, f *fakeModel) (agentDir, work string) {
	t.Helper()
	if _, err := exec.LookPath("pi"); err != nil {
		t.Skip("pi is not installed")
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	agentDir, work = t.TempDir(), t.TempDir()
	models := fmt.Sprintf(`{"providers":{"fake":{"baseUrl":%q,"api":"openai-completions","apiKey":"x","models":[{"id":"fake-1","reasoning":true}]}}}`, srv.URL+"/v1")
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), []byte(models), 0o600); err != nil {
		t.Fatal(err)
	}
	return agentDir, work
}

// collect reads a session's events until the n-th TurnEnded or the timeout.
func collect(t *testing.T, s cli.Session, n int) []cli.Event {
	t.Helper()
	var out []cli.Event
	deadline := time.After(60 * time.Second)
	for ended := 0; ended < n; {
		select {
		case b, ok := <-s.Events():
			if !ok {
				t.Fatalf("events ended early: %v (%v)", out, s.Err())
			}
			for _, ev := range b.Events {
				out = append(out, ev)
				if _, ok := ev.(cli.TurnEnded); ok {
					ended++
				}
			}
		case <-deadline:
			t.Fatalf("no TurnEnded in time: %#v", out)
		}
	}
	return out
}

func TestPiTurnWithGates(t *testing.T) {
	t.Parallel()
	f := &fakeModel{}
	f.reply = func(msgs []any) (string, string, string) {
		switch {
		case !hasTool(msgs):
			return "", "bash", `{"command":"echo pi-says-hi"}`
		case !strings.Contains(fmt.Sprint(msgs), "go on please"):
			return "done", "", ""
		default:
			return "finished", "", ""
		}
	}
	agentDir, work := setup(t, f)
	var mu sync.Mutex
	var checked, asked []string
	stops := 0
	h := cli.Handlers{
		BeforeTool: func(c cli.ToolCheck) cli.Verdict {
			mu.Lock()
			defer mu.Unlock()
			checked = append(checked, c.Tool+":"+fmt.Sprint(c.Input["command"]))
			return cli.Verdict{Note: "NOTE-BEFORE"}
		},
		Permission: func(r cli.PermissionRequest) cli.PermissionReply {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, r.Tool)
			return cli.Allow(r.Input)
		},
		AfterTool: func(cli.ToolDone) string { return "NOTE-AFTER" },
		Stop: func(c cli.StopCheck) string {
			mu.Lock()
			defer mu.Unlock()
			stops++
			if stops == 1 {
				if c.LastText != "done" || c.Again {
					t.Errorf("first stop check %+v", c)
				}
				return "go on please"
			}
			return ""
		},
	}
	sid := "11111111-2222-3333-4444-555555555555"
	s, err := Adapter{}.Start(cli.Launch{Env: offline, Dir: work, Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: agentDir}, Model: "fake/fake-1",
		Effort: "low", Session: sid, PermissionMode: "default", SystemPrompt: "FYR-PROMPT-MARK"}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Kill(); <-s.Done() }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.Initialize(ctx, cli.Checkpoints{BeforeTool: []string{"Bash"}, AfterTool: true, Stop: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SendUser([]cli.Msg{{"type": "text", "text": "run it"}}, "m1"); err != nil {
		t.Fatal(err)
	}
	evs := collect(t, s, 1)

	var started, completed, sessionStarted bool
	var bash, result bool
	var end cli.TurnEnded
	for _, ev := range evs {
		switch e := ev.(type) {
		case cli.Delivery:
			started = started || (e.MessageID == "m1" && e.State == cli.Started)
			completed = completed || (e.MessageID == "m1" && e.State == cli.Completed)
		case cli.SessionStarted:
			sessionStarted = e.SessionID == sid && e.Model == "fake/fake-1" && e.Reads == cli.ReadsAtStep
		case cli.Message:
			for _, b := range e.Blocks {
				switch x := b.(type) {
				case cli.ToolCall:
					bash = bash || (x.Name == "Bash" && x.Input["command"] == "echo pi-says-hi")
				case cli.ToolResult:
					result = result || strings.Contains(x.Text, "pi-says-hi")
				}
			}
		case cli.TurnEnded:
			end = e
		}
	}
	if !started || !completed || !sessionStarted || !bash || !result {
		t.Fatalf("started %v completed %v session %v bash %v result %v: %#v", started, completed, sessionStarted, bash, result, evs)
	}
	if end.IsError || end.Text != "finished" || end.Usage == nil || end.Usage.Models["fake/fake-1"].Input == 0 {
		t.Fatalf("turn ended %+v", end)
	}
	mu.Lock()
	if len(checked) != 1 || checked[0] != "Bash:echo pi-says-hi" || len(asked) != 1 || asked[0] != "Bash" || stops != 2 {
		t.Fatalf("checked %v asked %v stops %d", checked, asked, stops)
	}
	mu.Unlock()
	reqs := f.requests()
	if len(reqs) != 3 {
		t.Fatalf("%d model requests", len(reqs))
	}
	if !strings.Contains(conv(reqs[0]), "FYR-PROMPT-MARK") {
		t.Fatal("Fyr's prompt did not reach the model")
	}
	if c := conv(reqs[1]); !strings.Contains(c, "NOTE-BEFORE") || !strings.Contains(c, "NOTE-AFTER") {
		t.Fatalf("the notes did not go with the tool's result: %s", c)
	}
	if got := SessionFile(SessionsDir(cli.Auth{ConfigDir: agentDir}), work, sid); got == "" {
		t.Fatal("pi kept no session where Fyr looks for it")
	}
}

func TestPiDenyAndSteer(t *testing.T) {
	t.Parallel()
	hold := make(chan struct{})
	f := &fakeModel{hold: hold}
	f.reply = func(msgs []any) (string, string, string) {
		if !hasTool(msgs) {
			return "", "bash", `{"command":"gh pr merge 1"}`
		}
		return "ok", "", ""
	}
	agentDir, work := setup(t, f)
	h := cli.Handlers{BeforeTool: func(c cli.ToolCheck) cli.Verdict { return cli.Verdict{Deny: "GATE-SAYS-NO"} }}
	s, err := Adapter{}.Start(cli.Launch{Env: offline, Dir: work, Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: agentDir}, Model: "fake/fake-1",
		Session: "22222222-2222-3333-4444-555555555555"}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Kill(); <-s.Done() }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.Initialize(ctx, cli.Checkpoints{BeforeTool: []string{"Bash"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SendUser([]cli.Msg{{"type": "text", "text": "merge it"}}, "m1"); err != nil {
		t.Fatal(err)
	}
	// Wait until the model has the request, then steer.
	for len(f.requests()) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if err := s.SendUser([]cli.Msg{{"type": "text", "text": "STEER-TEXT"}}, "m2"); err != nil {
		t.Fatal(err)
	}
	if err := s.SendUser([]cli.Msg{{"type": "text", "text": "/compact"}}, "m3"); err != nil {
		t.Fatal(err)
	}
	// Release the model once pi has answered both: the steer is in its queue.
	ps := s.(*session)
	for deadline := time.Now().Add(30 * time.Second); ; {
		ps.pmu.Lock()
		n := len(ps.pending)
		ps.pmu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pi did not answer the steer")
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(hold)
	evs := collect(t, s, 1)
	states := map[string][]cli.DeliveryState{}
	denied := false
	for _, ev := range evs {
		switch e := ev.(type) {
		case cli.Delivery:
			states[e.MessageID] = append(states[e.MessageID], e.State)
		case cli.Message:
			for _, b := range e.Blocks {
				if r, ok := b.(cli.ToolResult); ok && r.IsError && strings.Contains(r.Text, "GATE-SAYS-NO") {
					denied = true
				}
			}
		}
	}
	if !denied {
		t.Fatalf("the gate's refusal did not reach the agent: %#v", evs)
	}
	if got := fmt.Sprint(states["m2"]); got != "[accepted started completed]" {
		t.Fatalf("steer m2: %s", got)
	}
	if got := fmt.Sprint(states["m3"]); got != "[queued]" {
		t.Fatalf("command m3 during the run: %s", got)
	}
	reqs := f.requests()
	if !strings.Contains(conv(reqs[len(reqs)-1]), "STEER-TEXT") {
		t.Fatal("the steer did not reach the model in the same run")
	}
}

func TestPiPrintAndModels(t *testing.T) {
	t.Parallel()
	f := &fakeModel{reply: func(msgs []any) (string, string, string) { return " PONG ", "", "" }}
	agentDir, _ := setup(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var used *cli.TurnEnded
	out, err := Adapter{}.Print(ctx, cli.Launch{Env: offline, Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: agentDir}, Model: "fake/fake-1",
		Result: func(e cli.TurnEnded) { used = &e }}, "SYSTEM-MARK", "ping")
	if err != nil || out != "PONG" {
		t.Fatalf("Print = %q, %v", out, err)
	}
	if used == nil || used.Usage == nil {
		t.Fatal("Print reported no usage")
	}
	reqs := f.requests()
	if c := conv(reqs[0]); !strings.Contains(c, "SYSTEM-MARK") {
		t.Fatalf("the system prompt did not reach the model: %s", c)
	}
	if tools, _ := reqs[0]["tools"].([]any); len(tools) > 0 {
		t.Fatalf("a print run offered %d tools", len(tools))
	}
	lst, err := Adapter{}.ListModels(ctx, cli.Launch{Env: offline, Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: agentDir}})
	if err != nil {
		t.Fatal(err)
	}
	if len(lst.Models) == 0 || lst.Models[0].ID != "fake/fake-1" || len(lst.Models[0].Efforts) == 0 {
		t.Fatalf("models %+v", lst.Models)
	}
}
