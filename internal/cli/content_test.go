package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// V0.typed-events-define: the stored message shape.

func decode(t *testing.T, s string) Msg {
	t.Helper()
	var m Msg
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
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
		m = ReadMessage(in)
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
