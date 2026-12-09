package agycli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// Decision 0045 (3), V0.typed-events-adapters: agy builds its messages as
// typed events now. The thread log must keep them as it kept the maps agy
// emitted before (the JSON below is what the old trimMsg wrote for those
// maps), so a log reads the same across an upgrade and a rollback.
func TestAgyMessagesLogAsBefore(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("z", 20005)
	cases := []struct {
		m    cli.Message
		want string
	}{
		{cli.Message{Role: cli.Assistant, Blocks: []cli.Block{cli.Text{Text: "hi"}}},
			`{"message":{"content":[{"text":"hi","type":"text"}],"role":"assistant"},"parent_tool_use_id":null,"type":"assistant"}`},
		{cli.Message{Role: cli.Assistant, Blocks: []cli.Block{cli.Thinking{}}},
			`{"message":{"content":null,"role":"assistant"},"parent_tool_use_id":null,"type":"assistant"}`},
		{cli.Message{Role: cli.Assistant, Blocks: []cli.Block{cli.ToolCall{ID: "c1", Name: "Bash", Input: map[string]any{"command": "ls"}}}},
			`{"message":{"content":[{"id":"c1","input":{"command":"ls"},"name":"Bash","type":"tool_use"}],"role":"assistant"},"parent_tool_use_id":null,"type":"assistant"}`},
		{cli.Message{Role: cli.Assistant, Blocks: []cli.Block{cli.ToolCall{ID: "c2", Name: "Read"}}},
			`{"message":{"content":[{"id":"c2","input":null,"name":"Read","type":"tool_use"}],"role":"assistant"},"parent_tool_use_id":null,"type":"assistant"}`},
		{cli.Message{Role: cli.User, Blocks: []cli.Block{cli.ToolResult{ToolUseID: "c1", Text: "out"}}},
			`{"message":{"content":[{"content":"out","is_error":false,"tool_use_id":"c1","type":"tool_result"}],"role":"user"},"parent_tool_use_id":null,"type":"user"}`},
		{cli.Message{Role: cli.User, Blocks: []cli.Block{cli.ToolResult{ToolUseID: "c3", Text: long, IsError: true}}},
			`{"message":{"content":[{"content":"` + long[:20000] + `\n… (cut by Fyr)","is_error":true,"tool_use_id":"c3","type":"tool_result"}],"role":"user"},"parent_tool_use_id":null,"type":"user"}`},
	}
	for i, c := range cases {
		got, _ := json.Marshal(c.m.LogData(20000))
		want, _ := json.Marshal(json.RawMessage(c.want)) // the same escaping as the log
		var w any
		json.Unmarshal(want, &w)
		want, _ = json.Marshal(w)
		if string(got) != string(want) {
			t.Fatalf("message %d:\ngot  %.300s\nwant %.300s", i, got, want)
		}
	}
}
