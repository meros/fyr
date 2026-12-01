package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// V0.typed-events-define: stream-json into Fyr's events.

func decode(t *testing.T, s string) Msg {
	t.Helper()
	var m Msg
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

type usageStub struct{}

func (usageStub) Usage(m Msg) (UsageReport, bool) {
	id, _ := m["uuid"].(string)
	if id == "" {
		return UsageReport{}, false
	}
	return UsageReport{ID: id, Scope: PerTurn, Models: map[string]TokenCount{"m": {Input: 3}}}, true
}

func TestStreamJSONTranslate(t *testing.T) {
	tr := StreamJSON{Usage: usageStub{}}
	cases := []struct {
		name string
		in   string
		want []Event
	}{
		{"init", `{"type":"system","subtype":"init","session_id":"s1","model":"opus"}`,
			[]Event{TurnStarted{}, SessionStarted{SessionID: "s1", Model: "opus"}}},
		{"retry", `{"type":"system","subtype":"api_retry","attempt":2,"retry_delay_ms":1500,"error":"overloaded"}`,
			[]Event{Retry{Attempt: 2, Delay: 1500 * time.Millisecond, Error: "overloaded"}}},
		{"other system", `{"type":"system","subtype":"compact_boundary"}`, nil},
		{"queued", `{"type":"command_lifecycle","command_uuid":"u1","state":"queued"}`,
			[]Event{Delivery{MessageID: "u1", State: Queued}}},
		{"started by uuid", `{"type":"command_lifecycle","uuid":"u2","state":"started"}`,
			[]Event{Delivery{MessageID: "u2", State: Started}, TurnStarted{}}},
		{"cancelled", `{"type":"command_lifecycle","command_uuid":"u3","state":"cancelled"}`,
			[]Event{Delivery{MessageID: "u3", State: Cancelled}}},
		{"unknown state", `{"type":"command_lifecycle","command_uuid":"u4","state":"odd"}`, nil},
		{"rate limit", `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","utilization":0.4,"resetsAt":1700000000}}`,
			[]Event{RateLimit{Status: "allowed", Windows: []RateWindow{{Type: "five_hour", Used: 0.4, ResetsAt: time.Unix(1700000000, 0).UTC()}}}}},
		{"rate limit unified", `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"seven_day":{"utilization":0.5}}}}`,
			[]Event{RateLimit{Status: "allowed", Windows: []RateWindow{{Type: "seven_day", Used: 0.5}}}}},
		{"rate limit bare", `{"type":"rate_limit_event"}`, []Event{RateLimit{}}},
		{"task started", `{"type":"system","subtype":"task_started","task_id":"t1","description":"build","task_type":"local_bash","is_backgrounded":true,"tool_use_id":"c1"}`,
			[]Event{TaskChanged{Phase: TaskStarted, Task: Task{ID: "t1", Description: "build", Type: "local_bash", Background: true, ToolUseID: "c1", ToolUses: -1, Tokens: -1}}}},
		{"task progress", `{"type":"system","subtype":"task_progress","task_id":"t1","description":"reading","last_tool_name":"Read","usage":{"tool_uses":3,"total_tokens":900}}`,
			[]Event{TaskChanged{Phase: TaskProgress, Task: Task{ID: "t1", Description: "reading", LastTool: "Read", ToolUses: 3, Tokens: 900}}}},
		{"task updated", `{"type":"system","subtype":"task_updated","task_id":"t1","patch":{"status":"killed"}}`,
			[]Event{TaskChanged{Phase: TaskUpdated, Task: Task{ID: "t1", Status: "killed", ToolUses: -1, Tokens: -1}}}},
		{"task ended", `{"type":"system","subtype":"task_notification","task_id":"t1","status":"completed","summary":"done"}`,
			[]Event{TaskChanged{Phase: TaskEnded, Task: Task{ID: "t1", Status: "completed", Summary: "done", ToolUses: -1, Tokens: -1}}}},
		{"task without id", `{"type":"system","subtype":"task_started"}`, nil},
		{"background", `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"t1","description":"d","task_type":"local_bash"},{"description":"no id"}]}`,
			[]Event{BackgroundTasks{Tasks: []Task{{ID: "t1", Description: "d", Type: "local_bash", Background: true, ToolUses: -1, Tokens: -1}}}}},
		{"result", `{"type":"result","subtype":"success","is_error":false,"result":"all done","duration_ms":2500,"uuid":"r1"}`,
			[]Event{TurnEnded{Text: "all done", Reason: "success", Duration: 2500 * time.Millisecond,
				Usage: &UsageReport{ID: "r1", Scope: PerTurn, Models: map[string]TokenCount{"m": {Input: 3}}}}}},
		{"error result", `{"type":"result","subtype":"error_during_execution","is_error":true}`,
			[]Event{TurnEnded{IsError: true, Reason: "error_during_execution"}}},
		{"unknown", `{"type":"stream_event"}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := tr.Translate(decode(t, c.in))
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %#v\nwant %#v", got, c.want)
			}
		})
	}
}

func TestStreamJSONMessage(t *testing.T) {
	tr := StreamJSON{}
	in := decode(t, `{"type":"assistant","parent_tool_use_id":null,"message":{"id":"msg_1","role":"assistant",
		"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":20},
		"content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"Looking."},
		{"type":"tool_use","id":"c1","name":"Bash","input":{"command":"ls"}},{"type":"server_tool_use","id":"s1","name":"web_search"}]}}`)
	evs := tr.Translate(in)
	if len(evs) != 2 || evs[0] != (TurnStarted{}) {
		t.Fatalf("events %#v", evs)
	}
	m := evs[1].(Message)
	if m.Role != Assistant || m.ID != "msg_1" || m.FromSubagent() || m.Synthetic {
		t.Fatalf("message %#v", m)
	}
	if want := (TokenCount{Input: 10, Output: 5, CacheRead: 100, CacheWrite5m: 20}); m.Request == nil || *m.Request != want {
		t.Fatalf("request %#v", m.Request)
	}
	if len(m.Blocks) != 4 {
		t.Fatalf("blocks %#v", m.Blocks)
	}
	if _, ok := m.Blocks[0].(Thinking); !ok {
		t.Fatalf("block 0 %#v", m.Blocks[0])
	}
	if b := m.Blocks[1].(Text); b.Text != "Looking." {
		t.Fatalf("block 1 %#v", b)
	}
	if b := m.Blocks[2].(ToolCall); b.ID != "c1" || b.Name != "Bash" || b.Input["command"] != "ls" {
		t.Fatalf("block 2 %#v", b)
	}
	if b := m.Blocks[3].(Other); b.Type != "server_tool_use" {
		t.Fatalf("block 3 %#v", b)
	}
	if m.PlainText() != "Looking." {
		t.Fatalf("text %q", m.PlainText())
	}

	sub := tr.Translate(decode(t, `{"type":"assistant","parent_tool_use_id":"c9","message":{"role":"assistant","content":[{"type":"text","text":"x"}]}}`))
	if len(sub) != 1 || !sub[0].(Message).FromSubagent() {
		t.Fatalf("a subagent's message starts no turn: %#v", sub)
	}

	syn := tr.Translate(decode(t, `{"type":"user","isSynthetic":true,"message":{"role":"user","content":"Stop hook says"}}`))
	if s := syn[0].(Message); !s.Synthetic || s.PlainText() != "Stop hook says" || s.Role != User {
		t.Fatalf("synthetic %#v", s)
	}

	res := tr.Translate(decode(t, `{"type":"user","message":{"role":"user","content":[
		{"type":"tool_result","tool_use_id":"c1","is_error":true,"content":"denied"},
		{"type":"tool_result","tool_use_id":"c2","content":[{"type":"text","text":"a"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA"}}]}]}}`))
	um := res[0].(Message)
	if b := um.Blocks[0].(ToolResult); b.ToolUseID != "c1" || !b.IsError || b.Text != "denied" {
		t.Fatalf("result 0 %#v", b)
	}
	if b := um.Blocks[1].(ToolResult); b.ToolUseID != "c2" || b.IsError || b.Text != "a\n" {
		t.Fatalf("result 1 %#v", b)
	}
}

// trimMsgAtMain is internal/agent's trimMsg as it was when the log shape
// became a contract (decision 0045 (3)): the reference LogData must match.
func trimMsgAtMain(msg Msg) Msg {
	out := Msg{"type": msg["type"], "parent_tool_use_id": msg["parent_tool_use_id"]}
	inner, _ := msg["message"].(map[string]any)
	blocks, _ := inner["content"].([]any)
	var kept []any
	for _, x := range blocks {
		b, _ := x.(map[string]any)
		if b["type"] == "tool_result" {
			if s, ok := b["content"].(string); ok && len(s) > 20000 {
				c := make(map[string]any, len(b))
				for k, v := range b {
					c[k] = v
				}
				b = c
				b["content"] = s[:20000] + "\n… (cut by Fyr)"
			}
		}
		if b["type"] == "thinking" {
			continue
		}
		kept = append(kept, b)
	}
	out["message"] = Msg{"role": inner["role"], "content": kept}
	return out
}

// The log keeps a message byte for byte as before (decision 0045 (3)):
// a log written either side of the change reads the same.
func TestLogDataMatchesTheStoredShape(t *testing.T) {
	long := strings.Repeat("x", 20050)
	msgs := []string{
		`{"type":"assistant","parent_tool_use_id":null,"uuid":"u","session_id":"s","message":{"id":"m","role":"assistant","model":"opus","usage":{"input_tokens":1},
			"content":[{"type":"thinking","thinking":"t","signature":"sig"},{"type":"text","text":"hi","citations":null},
			{"type":"tool_use","id":"c1","name":"Read","input":{"file_path":"/a"},"caller":{"type":"direct"}},{"type":"server_tool_use","id":"s","name":"web_search","input":{}}]}}`,
		`{"type":"user","parent_tool_use_id":"c7","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":"` + long + `"},
			{"type":"tool_result","tool_use_id":"c2","is_error":false,"content":[{"type":"text","text":"shot"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBO"}}]}]}}`,
		`{"type":"user","parent_tool_use_id":"","message":{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"/9j/"}},{"type":"text","text":"look"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"no role"}]}}`,
	}
	for i, s := range msgs {
		in := decode(t, s)
		var m Message
		for _, e := range (StreamJSON{}).Translate(in) {
			if x, ok := e.(Message); ok {
				m = x
			}
		}
		got, _ := json.Marshal(m.LogData(20000))
		want, _ := json.Marshal(trimMsgAtMain(decode(t, s)))
		if string(got) != string(want) {
			t.Fatalf("message %d:\ngot  %.600s\nwant %.600s", i, got, want)
		}
	}
}

// A block an adapter builds itself (no protocol JSON behind it) encodes to
// the stored shape too.
func TestBuiltBlocksEncodeToTheStoredShape(t *testing.T) {
	m := Message{Role: Assistant, Blocks: []Block{
		Thinking{},
		Text{Text: "hi"},
		ToolCall{ID: "c1", Name: "Bash", Input: map[string]any{"command": "ls"}},
		ToolResult{ToolUseID: "c1", Text: strings.Repeat("y", 30), IsError: true},
		Image{MediaType: "image/png", Data: "AA"},
	}}
	got, _ := json.Marshal(m.LogData(10))
	want := `{"message":{"content":[{"text":"hi","type":"text"},{"id":"c1","input":{"command":"ls"},"name":"Bash","type":"tool_use"},` +
		`{"content":"yyyyyyyyyy\n… (cut by Fyr)","is_error":true,"tool_use_id":"c1","type":"tool_result"},` +
		`{"source":{"data":"AA","media_type":"image/png","type":"base64"},"type":"image"}],"role":"assistant"},"parent_tool_use_id":null,"type":"assistant"}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	sub := Message{Role: User, Parent: "c9"}
	if d := sub.LogData(0); d["parent_tool_use_id"] != "c9" {
		t.Fatalf("parent %#v", d)
	}
}

func TestAPIUsage(t *testing.T) {
	u := decode(t, `{"input_tokens":1,"output_tokens":2,"cache_read_input_tokens":3,"cache_creation_input_tokens":9,
		"cache_creation":{"ephemeral_5m_input_tokens":4,"ephemeral_1h_input_tokens":5},"output_tokens_details":{"thinking_tokens":6},
		"server_tool_use":{"web_search_requests":7,"web_fetch_requests":8}}`)
	want := TokenCount{Input: 1, Output: 2, CacheRead: 3, CacheWrite5m: 4, CacheWrite1h: 5, Thinking: 6, WebSearch: 7, WebFetch: 8}
	if got := APIUsage(u); got != want {
		t.Fatalf("got %#v", got)
	}
	if got := APIUsage(decode(t, `{"cache_creation_input_tokens":9}`)); got.CacheWrite5m != 9 {
		t.Fatalf("an older CLI's unsplit cache write: %#v", got)
	}
}
