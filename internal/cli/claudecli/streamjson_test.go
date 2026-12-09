package claudecli

import (
	"encoding/json"
	"github.com/meros/fyr/internal/tokens"
	"reflect"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// V0.typed-events-define: stream-json into Fyr's events.

func decode(t *testing.T, s string) cli.Msg {
	t.Helper()
	var m cli.Msg
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStreamJSONTranslate(t *testing.T) {

	cases := []struct {
		name string
		in   string
		want []cli.Event
	}{
		{"init", `{"type":"system","subtype":"init","session_id":"s1","model":"opus"}`,
			[]cli.Event{cli.TurnStarted{}, cli.SessionStarted{SessionID: "s1", Model: "opus", Reads: cli.ReadsAtStep}}},
		{"retry", `{"type":"system","subtype":"api_retry","attempt":2,"retry_delay_ms":1500,"error":"overloaded"}`,
			[]cli.Event{cli.Retry{Attempt: 2, Delay: 1500 * time.Millisecond, Error: "overloaded"}}},
		{"other system", `{"type":"system","subtype":"compact_boundary"}`, nil},
		{"queued", `{"type":"command_lifecycle","command_uuid":"u1","state":"queued"}`,
			[]cli.Event{cli.Delivery{MessageID: "u1", State: cli.Queued}}},
		{"started by uuid", `{"type":"command_lifecycle","uuid":"u2","state":"started"}`,
			[]cli.Event{cli.Delivery{MessageID: "u2", State: cli.Started}, cli.TurnStarted{}}},
		{"cancelled", `{"type":"command_lifecycle","command_uuid":"u3","state":"cancelled"}`,
			[]cli.Event{cli.Delivery{MessageID: "u3", State: cli.Cancelled}}},
		{"unknown state", `{"type":"command_lifecycle","command_uuid":"u4","state":"odd"}`, nil},
		{"rate limit", `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","utilization":0.4,"resetsAt":1700000000}}`,
			[]cli.Event{cli.RateLimit{Status: "allowed", Windows: []cli.RateWindow{{Type: "five_hour", Used: 0.4, ResetsAt: time.Unix(1700000000, 0).UTC()}}}}},
		{"rate limit unified", `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"seven_day":{"utilization":0.5}}}}`,
			[]cli.Event{cli.RateLimit{Status: "allowed", Windows: []cli.RateWindow{{Type: "seven_day", Used: 0.5}}}}},
		{"rate limit bare", `{"type":"rate_limit_event"}`, []cli.Event{cli.RateLimit{}}},
		{"task started", `{"type":"system","subtype":"task_started","task_id":"t1","description":"build","task_type":"local_bash","is_backgrounded":true,"tool_use_id":"c1"}`,
			[]cli.Event{cli.TaskChanged{Phase: cli.TaskStarted, Task: cli.Task{ID: "t1", Description: "build", Type: "local_bash", Background: true, ToolUseID: "c1", ToolUses: -1, Tokens: -1}}}},
		{"task progress", `{"type":"system","subtype":"task_progress","task_id":"t1","description":"reading","last_tool_name":"Read","usage":{"tool_uses":3,"total_tokens":900}}`,
			[]cli.Event{cli.TaskChanged{Phase: cli.TaskProgress, Task: cli.Task{ID: "t1", Description: "reading", LastTool: "Read", ToolUses: 3, Tokens: 900}}}},
		{"task updated", `{"type":"system","subtype":"task_updated","task_id":"t1","patch":{"status":"killed"}}`,
			[]cli.Event{cli.TaskChanged{Phase: cli.TaskUpdated, Task: cli.Task{ID: "t1", Status: "killed", ToolUses: -1, Tokens: -1}}}},
		{"task ended", `{"type":"system","subtype":"task_notification","task_id":"t1","status":"completed","summary":"done"}`,
			[]cli.Event{cli.TaskChanged{Phase: cli.TaskEnded, Task: cli.Task{ID: "t1", Status: "completed", Summary: "done", ToolUses: -1, Tokens: -1}}}},
		{"task without id", `{"type":"system","subtype":"task_started"}`, nil},
		{"background", `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"t1","description":"d","task_type":"local_bash"},{"description":"no id"}]}`,
			[]cli.Event{cli.BackgroundTasks{Tasks: []cli.Task{{ID: "t1", Description: "d", Type: "local_bash", Background: true, ToolUses: -1, Tokens: -1}}}}},
		{"result", `{"type":"result","subtype":"success","is_error":false,"result":"all done","duration_ms":2500,"uuid":"r1","session_id":"s1","modelUsage":{"m":{"inputTokens":3}}}`,
			[]cli.Event{cli.TurnEnded{Text: "all done", Reason: "success", Duration: 2500 * time.Millisecond,
				Usage: &tokens.Report{ID: "r1", Session: "s1", Scope: tokens.Cumulative, Models: map[string]tokens.Count{"m": {Input: 3}}}}}},
		{"error result", `{"type":"result","subtype":"error_during_execution","is_error":true}`,
			[]cli.Event{cli.TurnEnded{IsError: true, Reason: "error_during_execution"}}},
		{"unknown", `{"type":"stream_event"}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Translate(decode(t, c.in))
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %#v\nwant %#v", got, c.want)
			}
		})
	}
}

func TestStreamJSONMessage(t *testing.T) {

	in := decode(t, `{"type":"assistant","parent_tool_use_id":null,"message":{"id":"msg_1","role":"assistant",
		"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":20},
		"content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"Looking."},
		{"type":"tool_use","id":"c1","name":"Bash","input":{"command":"ls"}},{"type":"server_tool_use","id":"s1","name":"web_search"}]}}`)
	evs := Translate(in)
	if len(evs) != 2 || evs[0] != (cli.TurnStarted{}) {
		t.Fatalf("events %#v", evs)
	}
	m := evs[1].(cli.Message)
	if m.Role != cli.Assistant || m.ID != "msg_1" || m.FromSubagent() || m.Synthetic {
		t.Fatalf("message %#v", m)
	}
	if want := (tokens.Count{Input: 10, Output: 5, CacheRead: 100, CacheWrite5m: 20}); m.Request == nil || *m.Request != want {
		t.Fatalf("request %#v", m.Request)
	}
	if len(m.Blocks) != 4 {
		t.Fatalf("blocks %#v", m.Blocks)
	}
	if _, ok := m.Blocks[0].(cli.Thinking); !ok {
		t.Fatalf("block 0 %#v", m.Blocks[0])
	}
	if b := m.Blocks[1].(cli.Text); b.Text != "Looking." {
		t.Fatalf("block 1 %#v", b)
	}
	if b := m.Blocks[2].(cli.ToolCall); b.ID != "c1" || b.Name != "Bash" || b.Input["command"] != "ls" {
		t.Fatalf("block 2 %#v", b)
	}
	if b := m.Blocks[3].(cli.Other); b.Type != "server_tool_use" {
		t.Fatalf("block 3 %#v", b)
	}
	if m.PlainText() != "Looking." {
		t.Fatalf("text %q", m.PlainText())
	}

	sub := Translate(decode(t, `{"type":"assistant","parent_tool_use_id":"c9","message":{"role":"assistant","content":[{"type":"text","text":"x"}]}}`))
	if len(sub) != 1 || !sub[0].(cli.Message).FromSubagent() {
		t.Fatalf("a subagent's message starts no turn: %#v", sub)
	}

	syn := Translate(decode(t, `{"type":"user","isSynthetic":true,"message":{"role":"user","content":"Stop hook says"}}`))
	if s := syn[0].(cli.Message); !s.Synthetic || s.PlainText() != "Stop hook says" || s.Role != cli.User {
		t.Fatalf("synthetic %#v", s)
	}

	res := Translate(decode(t, `{"type":"user","message":{"role":"user","content":[
		{"type":"tool_result","tool_use_id":"c1","is_error":true,"content":"denied"},
		{"type":"tool_result","tool_use_id":"c2","content":[{"type":"text","text":"a"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA"}}]}]}}`))
	um := res[0].(cli.Message)
	if b := um.Blocks[0].(cli.ToolResult); b.ToolUseID != "c1" || !b.IsError || b.Text != "denied" {
		t.Fatalf("result 0 %#v", b)
	}
	if b := um.Blocks[1].(cli.ToolResult); b.ToolUseID != "c2" || b.IsError || b.Text != "a\n" {
		t.Fatalf("result 1 %#v", b)
	}
}

func TestAPIUsage(t *testing.T) {
	u := decode(t, `{"input_tokens":1,"output_tokens":2,"cache_read_input_tokens":3,"cache_creation_input_tokens":9,
		"cache_creation":{"ephemeral_5m_input_tokens":4,"ephemeral_1h_input_tokens":5},"output_tokens_details":{"thinking_tokens":6},
		"server_tool_use":{"web_search_requests":7,"web_fetch_requests":8}}`)
	want := tokens.Count{Input: 1, Output: 2, CacheRead: 3, CacheWrite5m: 4, CacheWrite1h: 5, Thinking: 6, WebSearch: 7, WebFetch: 8}
	if got := APIUsage(u); got != want {
		t.Fatalf("got %#v", got)
	}
	if got := APIUsage(decode(t, `{"cache_creation_input_tokens":9}`)); got.CacheWrite5m != 9 {
		t.Fatalf("an older CLI's unsplit cache write: %#v", got)
	}
}
