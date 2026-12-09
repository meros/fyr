package agycli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

func writeTranscriptLine(t *testing.T, path string, step map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(step)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
}

func waitForBatch(t *testing.T, ch <-chan cli.Batch, timeout time.Duration, pred func(cli.Event) bool) cli.Event {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case b, ok := <-ch:
			if !ok {
				t.Fatalf("events channel closed before expected event arrived")
			}
			for _, ev := range b.Events {
				if pred(ev) {
					return ev
				}
			}
		case <-deadline:
			t.Fatalf("timed out after %v waiting for expected event", timeout)
		}
	}
}

// V0.agy-subagents: invoke_subagent maps Role/TypeName/Prompt to Agent's
// canonical description, subagent_type, prompt, and run_in_background fields.
func TestTranslateInvokeSubagent(t *testing.T) {
	t.Parallel()
	name, in := translateToolCall("invoke_subagent", map[string]any{
		"TypeName": "research",
		"Role":     "Codebase Researcher",
		"Prompt":   "Inspect the API handlers",
	}, nil)
	if name != "Agent" {
		t.Fatalf("name = %q, want Agent", name)
	}
	if in["description"] != "Codebase Researcher" || in["subagent_type"] != "research" || in["prompt"] != "Inspect the API handlers" || in["run_in_background"] != true {
		t.Fatalf("unexpected translated input: %+v", in)
	}

	// Missing Role falls back to TypeName for description.
	_, fallback := translateToolCall("invoke_subagent", map[string]any{
		"TypeName": "research",
		"Prompt":   "Inspect",
	}, nil)
	if fallback["description"] != "research" {
		t.Fatalf("fallback description = %v, want research", fallback["description"])
	}
}

// V0.agy-subagents: parsers for invoke_subagent result, manage_subagents list,
// parent SYSTEM_MESSAGE handback, transcript JSON-encoded args, and incremental
// JSONL reading with partial lines and >64KB lines.
func TestSubagentTranscriptParsers(t *testing.T) {
	t.Parallel()

	convID, logPath := parseInvokeSubagentResult("Created At: 2026-01-01T00:00:00Z\nCreated the following subagent:\n{\n  \"conversationId\":  \"child-1\",\n  \"logAbsoluteUri\":  \"file:///tmp/brain/child-1/.system_generated/logs/transcript.jsonl\"\n}\nThe subagent will send you a message.")
	if convID != "child-1" || logPath != "/tmp/brain/child-1/.system_generated/logs/transcript.jsonl" {
		t.Fatalf("parseInvokeSubagentResult = (%q, %q)", convID, logPath)
	}

	listed, ok := parseManageSubagentsList("You have 1 active subagent(s):\n[{\"role\":\"Code Reviewer\",\"type\":\"self\",\"conversationId\":\"child-1\",\"transcript\":\"file:///tmp/t.jsonl\",\"state\":\"running\",\"stateDetail\":\"thinking\"}]")
	if !ok || len(listed) != 1 || listed[0].ConversationID != "child-1" || listed[0].StateDetail != "thinking" {
		t.Fatalf("parseManageSubagentsList = (%+v, %v)", listed, ok)
	}
	empty, ok := parseManageSubagentsList("You have 0 active subagent(s):")
	if !ok || len(empty) != 0 {
		t.Fatalf("empty list = (%+v, %v)", empty, ok)
	}

	sender, body, ok := parseSubagentMessage("<SYSTEM_MESSAGE>\n[Message] timestamp=2026-01-01T00:00:10Z sender=child-1 priority=MESSAGE_PRIORITY_HIGH content=Review complete\nAll checks passed.\n</SYSTEM_MESSAGE>")
	if !ok || sender != "child-1" || body != "Review complete\nAll checks passed." {
		t.Fatalf("parseSubagentMessage = (%q, %q, %v)", sender, body, ok)
	}

	decoded := decodeTranscriptArgs(map[string]any{
		"Path":          `"/work/acme/main.go"`,
		"BypassSandbox": "true",
		"WaitMs":        "5000",
		"Plain":         "already-plain",
	})
	if decoded["Path"] != "/work/acme/main.go" || decoded["BypassSandbox"] != true || decoded["WaitMs"] != float64(5000) || decoded["Plain"] != "already-plain" {
		t.Fatalf("decodeTranscriptArgs = %+v", decoded)
	}

	// Incremental JSONL reader handles >64KB lines and leaves partial trailing lines unread.
	p := filepath.Join(t.TempDir(), "transcript.jsonl")
	huge := strings.Repeat("x", 90*1024)
	line1, _ := json.Marshal(map[string]any{"step_index": 0, "source": "MODEL", "type": "GENERIC", "status": "DONE", "content": huge})
	partial := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE"`
	if err := os.WriteFile(p, append(append(line1, '\n'), []byte(partial)...), 0o600); err != nil {
		t.Fatal(err)
	}
	steps, off := readTranscriptLines(p, 0)
	if len(steps) != 1 || len(steps[0].Content) != len(huge) {
		t.Fatalf("got %d steps (len=%d), want 1 huge step", len(steps), len(steps[0].Content))
	}
	// Complete the second line and verify incremental read picks it up cleanly.
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`,"status":"DONE","content":"finished"}` + "\n")
	f.Close()
	steps2, off2 := readTranscriptLines(p, off)
	if len(steps2) != 1 || steps2[0].Content != "finished" || off2 <= off {
		t.Fatalf("incremental read got %+v (off %d -> %d)", steps2, off, off2)
	}
}

// V0.agy-subagents: reproduces the live agy ACP trace where invoke_subagent
// completes immediately with no rawOutput/content, the parent ends its turn,
// and the child runs in the background and wakes the parent via SYSTEM_MESSAGE.
func TestACPSubagentFullLifecycleNoACPOutput(t *testing.T) {
	t.Parallel()
	appDir := t.TempDir()
	parentID := "parent-conv-1"
	childID := "child-conv-1"
	parentLog := transcriptPathFor(appDir, parentID)
	childLog := transcriptPathFor(appDir, childID)

	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            parentID,
		AppDataDir:           appDir,
		SettleDelay:          40 * time.Millisecond,
		SubagentPollInterval: 15 * time.Millisecond,
	}, cli.Handlers{}, false)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "review branch"}}, "u1"); err != nil {
		t.Fatal(err)
	}
	req1 := nextWritten(t, p, 2*time.Second)

	// Parent invokes subagent; ACP omits rawOutput/content on tool_call_update.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-conv-1","update":{"sessionUpdate":"tool_call","toolCallId":"call_sub1","name":"invoke_subagent","args":{"TypeName":"self","Role":"Code Reviewer","Workspace":"inherit","Prompt":"Review acme diff"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-conv-1","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_sub1","name":"invoke_subagent","status":"completed"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-conv-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Waiting for reviewer."}}}}`)
	p.push(fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":{"stopReason":"end_turn"}}`, req1["id"]))

	// Drain Turn 1 and verify TaskStarted + BackgroundTasks arrived immediately.
	var sawStarted, sawBG bool
	for {
		b := <-sess.Events()
		var doneTurn bool
		for _, ev := range b.Events {
			switch e := ev.(type) {
			case cli.TaskChanged:
				if e.Phase == cli.TaskStarted && e.Task.ID == "call_sub1" && e.Task.ToolUseID == "call_sub1" && e.Task.Type == "local_agent" && e.Task.Description == "Code Reviewer" && e.Task.Background {
					sawStarted = true
				}
			case cli.BackgroundTasks:
				if len(e.Tasks) == 1 && e.Tasks[0].ID == "call_sub1" && e.Tasks[0].Type == "local_agent" {
					sawBG = true
				}
			case cli.TurnEnded:
				doneTurn = true
			}
		}
		if doneTurn {
			break
		}
	}
	if !sawStarted || !sawBG {
		t.Fatalf("missing initial subagent start events: started=%v bg=%v", sawStarted, sawBG)
	}

	// Write parent transcript birth step + child transcript tool steps.
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"tool_calls": []any{map[string]any{
			"name": "invoke_subagent",
			"args": map[string]any{"Role": `"Code Reviewer"`, "TypeName": `"self"`, "Prompt": `"Review acme diff"`},
		}},
	})
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE",
		"content": fmt.Sprintf("Created the following subagent:\n{\n  \"conversationId\": \"%s\",\n  \"logAbsoluteUri\": \"file://%s\"\n}\n", childID, childLog),
	})
	writeTranscriptLine(t, childLog, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"input_tokens": 15000, "cache_read_tokens": 5000, "output_tokens": 500,
		"tool_calls": []any{
			map[string]any{"name": "read_file", "args": map[string]any{"Path": `"/work/acme/handler.go"`}},
			map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": `"go test ./..."`, "toolSummary": `"Run unit tests"`}},
		},
	})

	// Expect child assistant message (Parent: call_sub1) and TaskProgress.
	var sawChildCall, sawProgress bool
	deadline := time.After(2 * time.Second)
	for !(sawChildCall && sawProgress) {
		select {
		case b := <-sess.Events():
			for _, ev := range b.Events {
				switch e := ev.(type) {
				case cli.Message:
					if e.Role == cli.Assistant && e.Parent == "call_sub1" && len(e.Blocks) == 2 {
						tc0, _ := e.Blocks[0].(cli.ToolCall)
						tc1, _ := e.Blocks[1].(cli.ToolCall)
						if tc0.Name == "Read" && tc0.Input["file_path"] == "/work/acme/handler.go" && tc1.Name == "Bash" && tc1.Input["description"] == "Run unit tests" {
							sawChildCall = true
						}
					}
				case cli.TaskChanged:
					if e.Phase == cli.TaskProgress && e.Task.ID == "call_sub1" && e.Task.ToolUses == 2 && e.Task.Tokens == 20500 && e.Task.Description == "Run unit tests" {
						sawProgress = true
					}
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for child timeline/progress: call=%v progress=%v", sawChildCall, sawProgress)
		}
	}

	// Child finishes both tool calls -> results stream and progress switches to Thinking.
	writeTranscriptLine(t, childLog, map[string]any{
		"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE",
		"content": "Created At: 2026-01-01T00:00:01Z\nCompleted At: 2026-01-01T00:00:01Z\npackage acme",
	})
	writeTranscriptLine(t, childLog, map[string]any{
		"step_index": 3, "source": "MODEL", "type": "GENERIC", "status": "DONE",
		"content": "Created At: 2026-01-01T00:00:02Z\nCompleted At: 2026-01-01T00:00:02Z\nok acme 0.1s",
	})
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskProgress && tc.Task.ID == "call_sub1" && tc.Task.Description == "Thinking"
	})

	// Parent receives completion SYSTEM_MESSAGE from child.
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 3, "source": "SYSTEM", "type": "SYSTEM_MESSAGE", "status": "DONE",
		"content": "<SYSTEM_MESSAGE>\n[Message] timestamp=2026-01-01T00:00:10Z sender=child-conv-1 priority=MESSAGE_PRIORITY_HIGH content=Verdict: READY TO MERGE\nZero blockers.\n</SYSTEM_MESSAGE>",
	})

	var sawEnded, sawBGEmpty bool
	deadline = time.After(2 * time.Second)
	for !(sawEnded && sawBGEmpty) {
		select {
		case b := <-sess.Events():
			for _, ev := range b.Events {
				switch e := ev.(type) {
				case cli.TaskChanged:
					if e.Phase == cli.TaskEnded && e.Task.ID == "call_sub1" && e.Task.Status == "completed" && e.Task.Summary == "Verdict: READY TO MERGE" {
						sawEnded = true
					}
				case cli.BackgroundTasks:
					if len(e.Tasks) == 0 {
						sawBGEmpty = true
					}
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for subagent completion: ended=%v bgEmpty=%v", sawEnded, sawBGEmpty)
		}
	}
}

// V0.agy-subagents: manage_subagents kill and kill_all mark running subagents
// stopped and remove them from BackgroundTasks.
func TestACPSubagentInlineResultAndManageKill(t *testing.T) {
	t.Parallel()
	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            "parent-kill",
		SubagentPollInterval: 15 * time.Millisecond,
	}, cli.Handlers{}, false)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	// Launch two subagents with inline ACP rawOutput carrying conversationIds.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-kill","update":{"sessionUpdate":"tool_call","toolCallId":"call_a","name":"invoke_subagent","args":{"TypeName":"self","Role":"Worker A","Prompt":"Task A"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-kill","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_a","name":"invoke_subagent","status":"completed","rawOutput":"Created the following subagent:\n{\"conversationId\":\"conv-a\"}"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-kill","update":{"sessionUpdate":"tool_call","toolCallId":"call_b","name":"invoke_subagent","args":{"TypeName":"research","Role":"Worker B","Prompt":"Task B"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-kill","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_b","name":"invoke_subagent","status":"completed","rawOutput":"Created the following subagent:\n{\"conversationId\":\"conv-b\"}"}}}`)

	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		bg, ok := ev.(cli.BackgroundTasks)
		return ok && len(bg.Tasks) == 2
	})

	// Kill only conv-a -> call_a becomes stopped; call_b remains running.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-kill","update":{"sessionUpdate":"tool_call","toolCallId":"call_k1","name":"manage_subagents","args":{"Action":"kill","ConversationIds":["conv-a"]},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-kill","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_k1","name":"manage_subagents","status":"completed"}}}`)

	var stoppedA, remainingB bool
	deadline := time.After(2 * time.Second)
	for !(stoppedA && remainingB) {
		select {
		case b := <-sess.Events():
			for _, ev := range b.Events {
				if tc, ok := ev.(cli.TaskChanged); ok && tc.Phase == cli.TaskEnded && tc.Task.ID == "call_a" && tc.Task.Status == "stopped" {
					stoppedA = true
				}
				if bg, ok := ev.(cli.BackgroundTasks); ok && len(bg.Tasks) == 1 && bg.Tasks[0].ID == "call_b" {
					remainingB = true
				}
			}
		case <-deadline:
			t.Fatalf("kill conv-a: stoppedA=%v remainingB=%v", stoppedA, remainingB)
		}
	}

	// Kill all remaining -> call_b becomes stopped and BackgroundTasks is empty.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-kill","update":{"sessionUpdate":"tool_call","toolCallId":"call_k2","name":"manage_subagents","args":{"Action":"kill_all"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-kill","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_k2","name":"manage_subagents","status":"completed"}}}`)

	var stoppedB, emptyBG bool
	deadline = time.After(2 * time.Second)
	for !(stoppedB && emptyBG) {
		select {
		case b := <-sess.Events():
			for _, ev := range b.Events {
				if tc, ok := ev.(cli.TaskChanged); ok && tc.Phase == cli.TaskEnded && tc.Task.ID == "call_b" && tc.Task.Status == "stopped" {
					stoppedB = true
				}
				if bg, ok := ev.(cli.BackgroundTasks); ok && len(bg.Tasks) == 0 {
					emptyBG = true
				}
			}
		case <-deadline:
			t.Fatalf("kill_all: stoppedB=%v emptyBG=%v", stoppedB, emptyBG)
		}
	}
}

// V0.agy-subagents: child transcript ERROR marks task failed; child final
// PLANNER_RESPONSE without tool calls marks task completed even without a
// parent SYSTEM_MESSAGE.
func TestACPSubagentChildErrorAndDirectCompletion(t *testing.T) {
	t.Parallel()
	appDir := t.TempDir()
	errLog := transcriptPathFor(appDir, "conv-err")
	okLog := transcriptPathFor(appDir, "conv-ok")

	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            "parent-direct",
		AppDataDir:           appDir,
		SubagentPollInterval: 15 * time.Millisecond,
	}, cli.Handlers{}, false)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-direct","update":{"sessionUpdate":"tool_call","toolCallId":"call_err","name":"invoke_subagent","args":{"TypeName":"self","Role":"Failing Worker"},"status":"in_progress"}}}`)
	p.push(fmt.Sprintf(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-direct","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_err","name":"invoke_subagent","status":"completed","rawOutput":"{\"conversationId\":\"conv-err\",\"logAbsoluteUri\":\"file://%s\"}"}}}`, errLog))
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-direct","update":{"sessionUpdate":"tool_call","toolCallId":"call_ok","name":"invoke_subagent","args":{"TypeName":"self","Role":"Quick Worker"},"status":"in_progress"}}}`)
	p.push(fmt.Sprintf(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-direct","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_ok","name":"invoke_subagent","status":"completed","rawOutput":"{\"conversationId\":\"conv-ok\",\"logAbsoluteUri\":\"file://%s\"}"}}}`, okLog))

	writeTranscriptLine(t, errLog, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "ERROR", "error": "model quota exceeded",
	})
	writeTranscriptLine(t, okLog, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "content": "All checks passed.",
	})

	var sawFailed, sawCompleted bool
	deadline := time.After(2 * time.Second)
	for !(sawFailed && sawCompleted) {
		select {
		case b := <-sess.Events():
			for _, ev := range b.Events {
				if tc, ok := ev.(cli.TaskChanged); ok && tc.Phase == cli.TaskEnded {
					if tc.Task.ID == "call_err" && tc.Task.Status == "failed" && tc.Task.Summary == "model quota exceeded" {
						sawFailed = true
					}
					if tc.Task.ID == "call_ok" && tc.Task.Status == "completed" && tc.Task.Summary == "All checks passed." {
						sawCompleted = true
					}
				}
			}
		case <-deadline:
			t.Fatalf("failed=%v completed=%v", sawFailed, sawCompleted)
		}
	}
}

// V0.agy-subagents: send_message to a completed subagent re-opens it as running
// and tails its subsequent transcript steps.
func TestACPSubagentSendMessageReopensSubagent(t *testing.T) {
	t.Parallel()
	appDir := t.TempDir()
	childLog := transcriptPathFor(appDir, "conv-reuse")

	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            "parent-reuse",
		AppDataDir:           appDir,
		SubagentPollInterval: 15 * time.Millisecond,
	}, cli.Handlers{}, false)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-reuse","update":{"sessionUpdate":"tool_call","toolCallId":"call_r","name":"invoke_subagent","args":{"TypeName":"self","Role":"Reusable Reviewer"},"status":"in_progress"}}}`)
	p.push(fmt.Sprintf(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-reuse","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_r","name":"invoke_subagent","status":"completed","rawOutput":"{\"conversationId\":\"conv-reuse\",\"logAbsoluteUri\":\"file://%s\"}"}}}`, childLog))

	writeTranscriptLine(t, childLog, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "content": "First pass done.",
	})
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskEnded && tc.Task.ID == "call_r" && tc.Task.Summary == "First pass done."
	})

	// Parent sends a follow-up message to conv-reuse -> task restarts.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-reuse","update":{"sessionUpdate":"tool_call","toolCallId":"call_sm","name":"send_message","args":{"Recipient":"conv-reuse","Message":"Check edge case"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-reuse","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_sm","name":"send_message","status":"completed"}}}`)

	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskStarted && tc.Task.ID == "call_r"
	})

	writeTranscriptLine(t, childLog, map[string]any{
		"step_index": 2, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "content": "Second pass done.",
	})
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskEnded && tc.Task.ID == "call_r" && tc.Task.Summary == "Second pass done."
	})
}

// V0.agy-subagents: manage_subagents list updates initial stateDetail and
// reconciles subagents no longer listed as active.
func TestACPSubagentManageListReconciles(t *testing.T) {
	t.Parallel()
	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            "parent-list",
		SubagentPollInterval: 15 * time.Millisecond,
	}, cli.Handlers{}, false)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-list","update":{"sessionUpdate":"tool_call","toolCallId":"call_l","name":"invoke_subagent","args":{"TypeName":"self","Role":"Reviewer"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-list","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_l","name":"invoke_subagent","status":"completed"}}}`)
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskStarted && tc.Task.ID == "call_l"
	})

	// List shows Reviewer active and thinking -> binds convID and emits Thinking progress.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-list","update":{"sessionUpdate":"tool_call","toolCallId":"call_m1","name":"manage_subagents","args":{"Action":"list"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-list","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_m1","name":"manage_subagents","status":"completed","rawOutput":"You have 1 active subagent(s):\n[{\"role\":\"Reviewer\",\"type\":\"self\",\"conversationId\":\"conv-l\",\"state\":\"running\",\"stateDetail\":\"thinking\"}]"}}}`)
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskProgress && tc.Task.ID == "call_l" && tc.Task.Description == "Thinking"
	})

	// Later list shows 0 active subagents -> reconciles call_l as completed.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-list","update":{"sessionUpdate":"tool_call","toolCallId":"call_m2","name":"manage_subagents","args":{"Action":"list"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-list","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_m2","name":"manage_subagents","status":"completed","rawOutput":"You have 0 active subagent(s):"}}}`)
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskEnded && tc.Task.ID == "call_l" && tc.Task.Status == "completed"
	})
}

// V0.agy-subagents: ReattachSession restores running subagents, fast-forwards
// pre-restart child transcript steps without duplicating messages, streams new
// steps with accurate tool counts, and finishes cleanly.
func TestACPSubagentReattachFastForwardsWithoutDuplicates(t *testing.T) {
	t.Parallel()
	gdir := t.TempDir()
	appDir := AppDataDir(gdir)
	parentID := "parent-reattach"
	childID := "child-reattach"
	parentLog := transcriptPathFor(appDir, parentID)
	childLog := transcriptPathFor(appDir, childID)

	// Pre-restart transcript already has the subagent launch and 1 completed tool call.
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"tool_calls": []any{map[string]any{"name": "invoke_subagent", "args": map[string]any{"Role": `"Reviewer"`}}},
	})
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE",
		"content": fmt.Sprintf("Created the following subagent:\n{\"conversationId\":\"%s\",\"logAbsoluteUri\":\"file://%s\"}", childID, childLog),
	})
	writeTranscriptLine(t, childLog, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"input_tokens": 10000, "output_tokens": 200,
		"tool_calls": []any{map[string]any{"name": "read_file", "args": map[string]any{"Path": `"/work/old.go"`}}},
	})
	writeTranscriptLine(t, childLog, map[string]any{
		"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE", "content": "old file content",
	})

	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            parentID,
		AppDataDir:           appDir,
		SubagentPollInterval: 15 * time.Millisecond,
		ReattachTasks: []cli.Task{{
			ID: "call_re1", ToolUseID: "call_re1", Type: "local_agent",
			Description: "Reviewer", Background: true, ToolUses: 1, Tokens: 10200,
		}},
	}, cli.Handlers{}, true)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	// Wait for fast-forward progress ("Thinking", toolUses == 1, NOT double-counted as 2).
	deadline := time.After(2 * time.Second)
	for {
		select {
		case b := <-sess.Events():
			var gotFF bool
			for _, ev := range b.Events {
				if m, ok := ev.(cli.Message); ok && m.Parent == "call_re1" {
					t.Fatalf("reattach fast-forward must not re-emit pre-restart child message: %+v", m)
				}
				if tc, ok := ev.(cli.TaskChanged); ok && tc.Phase == cli.TaskProgress && tc.Task.ID == "call_re1" {
					if tc.Task.ToolUses != 1 {
						t.Fatalf("reattach toolUses = %d, want 1 (must not double-count)", tc.Task.ToolUses)
					}
					gotFF = true
				}
			}
			if gotFF {
				goto afterFF
			}
		case <-deadline:
			t.Fatal("timed out waiting for reattach fast-forward progress")
		}
	}

afterFF:
	// Append a new post-restart child step and completion -> must emit live.
	writeTranscriptLine(t, childLog, map[string]any{
		"step_index": 3, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"input_tokens": 12000, "output_tokens": 300,
		"tool_calls": []any{map[string]any{"name": "read_file", "args": map[string]any{"Path": `"/work/new.go"`}}},
	})
	var sawNewMsg, sawTool2 bool
	deadline = time.After(2 * time.Second)
	for !(sawNewMsg && sawTool2) {
		select {
		case b := <-sess.Events():
			for _, ev := range b.Events {
				if m, ok := ev.(cli.Message); ok && m.Parent == "call_re1" && m.Role == cli.Assistant {
					if tc, ok := m.Blocks[0].(cli.ToolCall); ok && tc.Input["file_path"] == "/work/new.go" {
						sawNewMsg = true
					}
				}
				if tc, ok := ev.(cli.TaskChanged); ok && tc.Phase == cli.TaskProgress && tc.Task.ToolUses == 2 {
					sawTool2 = true
				}
			}
		case <-deadline:
			t.Fatalf("post-restart step: newMsg=%v tool2=%v", sawNewMsg, sawTool2)
		}
	}

	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 3, "source": "SYSTEM", "type": "SYSTEM_MESSAGE", "status": "DONE",
		"content": "<SYSTEM_MESSAGE>\n[Message] timestamp=2026-01-01T00:01:00Z sender=child-reattach priority=MESSAGE_PRIORITY_HIGH content=Done after restart\n</SYSTEM_MESSAGE>",
	})
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskEnded && tc.Task.ID == "call_re1" && tc.Task.Summary == "Done after restart"
	})
}

// V0.agy-subagents: while agy holds session/prompt open waiting for a running
// subagent, usage_update flushes the parent's interim assistant message right
// away instead of buffering it until the subagent finishes.
func TestACPSubagentFlushesInterimTextOnUsageUpdate(t *testing.T) {
	t.Parallel()
	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            "parent-flush",
		SubagentPollInterval: 50 * time.Millisecond,
	}, cli.Handlers{}, false)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "go"}}, "u1"); err != nil {
		t.Fatal(err)
	}
	_ = nextWritten(t, p, 2*time.Second)

	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-flush","update":{"sessionUpdate":"tool_call","toolCallId":"call_s","name":"invoke_subagent","args":{"TypeName":"self","Role":"Reviewer"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-flush","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_s","name":"invoke_subagent","status":"completed"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-flush","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Waiting for the reviewer."}}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-flush","update":{"sessionUpdate":"usage_update","used":1000,"size":1048576}}}`)

	// Even though session/prompt has NOT returned stopReason yet, the interim
	// text must flush immediately on usage_update.
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		m, ok := ev.(cli.Message)
		return ok && m.Role == cli.Assistant && m.Parent == "" && m.PlainText() == "Waiting for the reviewer."
	})
}

// V0.agy-subagents: a failed invoke_subagent launch must not start a task, and a
// running subagent must coexist with a background run_command in BackgroundTasks.
func TestACPSubagentFailedLaunchAndCoexistsWithBackgroundBash(t *testing.T) {
	t.Parallel()
	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            "parent-coexist",
		SubagentPollInterval: 50 * time.Millisecond,
	}, cli.Handlers{}, false)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "run"}}, "u1"); err != nil {
		t.Fatal(err)
	}
	req1 := nextWritten(t, p, 2*time.Second)

	// Failed invoke_subagent must not emit TaskStarted.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-coexist","update":{"sessionUpdate":"tool_call","toolCallId":"call_bad","name":"invoke_subagent","args":{"TypeName":"missing","Role":"Bad"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-coexist","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_bad","name":"invoke_subagent","status":"failed","rawOutput":"unknown subagent type"}}}`)

	// Successful invoke_subagent + open run_command promoted at turn end.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-coexist","update":{"sessionUpdate":"tool_call","toolCallId":"call_good","name":"invoke_subagent","args":{"TypeName":"self","Role":"Good"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-coexist","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_good","name":"invoke_subagent","status":"completed"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-coexist","update":{"sessionUpdate":"tool_call","toolCallId":"call_cmd","name":"run_command","args":{"CommandLine":"sleep 60","toolSummary":"Long cmd"},"status":"in_progress"}}}`)
	p.push(fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":{"stopReason":"end_turn"}}`, req1["id"]))

	var sawBoth bool
	for {
		b := <-sess.Events()
		var doneTurn bool
		for _, ev := range b.Events {
			if tc, ok := ev.(cli.TaskChanged); ok && tc.Task.ID == "call_bad" {
				t.Fatalf("failed invoke_subagent emitted TaskChanged: %+v", tc)
			}
			if bg, ok := ev.(cli.BackgroundTasks); ok && len(bg.Tasks) == 2 {
				sawBoth = true
			}
			if _, ok := ev.(cli.TurnEnded); ok {
				doneTurn = true
			}
		}
		if doneTurn {
			break
		}
	}
	if !sawBoth {
		t.Fatal("expected BackgroundTasks to contain both call_good and call_cmd")
	}

	// Completing call_cmd must leave call_good in BackgroundTasks.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-coexist","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_cmd","name":"run_command","status":"completed","rawOutput":{"output":"done"}}}}`)
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		bg, ok := ev.(cli.BackgroundTasks)
		return ok && len(bg.Tasks) == 1 && bg.Tasks[0].ID == "call_good"
	})
}

// V0.agy-subagents: a reattached session with no pre-restart running subagents
// must skip pre-restart completed subagents in the parent transcript and bind a
// newly launched subagent (even with the same Role) only to its own birth.
func TestACPSubagentReattachSkipsPreRestartCompletedSubagents(t *testing.T) {
	t.Parallel()
	appDir := t.TempDir()
	parentID := "parent-reattach-clean"
	parentLog := transcriptPathFor(appDir, parentID)
	childNewLog := transcriptPathFor(appDir, "conv-new")

	// Pre-restart transcript already has a completed subagent with the same Role.
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"tool_calls": []any{map[string]any{"name": "invoke_subagent", "args": map[string]any{"Role": `"Code Reviewer"`}}},
	})
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE",
		"content": "Created the following subagent:\n{\"conversationId\":\"conv-old\"}",
	})
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 3, "source": "SYSTEM", "type": "SYSTEM_MESSAGE", "status": "DONE",
		"content": "<SYSTEM_MESSAGE>\n[Message] timestamp=2026-01-01T00:00:05Z sender=conv-old priority=MESSAGE_PRIORITY_HIGH content=Old done\n</SYSTEM_MESSAGE>",
	})

	p := newChanPipe()
	sess := openACP(p, acpSpec{
		SessionID:            parentID,
		AppDataDir:           appDir,
		SubagentPollInterval: 15 * time.Millisecond,
	}, cli.Handlers{}, true)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()

	// Launch a new subagent with the same Role after reattach; its birth is not
	// flushed to parentLog yet.
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-reattach-clean","update":{"sessionUpdate":"tool_call","toolCallId":"call_new","name":"invoke_subagent","args":{"TypeName":"self","Role":"Code Reviewer"},"status":"in_progress"}}}`)
	p.push(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"parent-reattach-clean","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_new","name":"invoke_subagent","status":"completed"}}}`)

	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskStarted && tc.Task.ID == "call_new"
	})

	// Allow several poll ticks before the new birth is flushed; call_new must
	// NOT bind to conv-old or complete prematurely.
	select {
	case b := <-sess.Events():
		for _, ev := range b.Events {
			if tc, ok := ev.(cli.TaskChanged); ok && tc.Phase == cli.TaskEnded {
				t.Fatalf("new subagent wrongly bound to pre-restart completed subagent: %+v", tc)
			}
		}
	case <-time.After(60 * time.Millisecond):
	}

	// Now flush the new birth and completion; call_new completes with the new summary.
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 4, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"tool_calls": []any{map[string]any{"name": "invoke_subagent", "args": map[string]any{"Role": `"Code Reviewer"`}}},
	})
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 5, "source": "MODEL", "type": "GENERIC", "status": "DONE",
		"content": fmt.Sprintf("Created the following subagent:\n{\"conversationId\":\"conv-new\",\"logAbsoluteUri\":\"file://%s\"}", childNewLog),
	})
	writeTranscriptLine(t, parentLog, map[string]any{
		"step_index": 6, "source": "SYSTEM", "type": "SYSTEM_MESSAGE", "status": "DONE",
		"content": "<SYSTEM_MESSAGE>\n[Message] timestamp=2026-01-01T00:05:00Z sender=conv-new priority=MESSAGE_PRIORITY_HIGH content=New review ready\n</SYSTEM_MESSAGE>",
	})
	waitForBatch(t, sess.Events(), 2*time.Second, func(ev cli.Event) bool {
		tc, ok := ev.(cli.TaskChanged)
		return ok && tc.Phase == cli.TaskEnded && tc.Task.ID == "call_new" && tc.Task.Summary == "New review ready"
	})
}
