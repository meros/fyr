package cli

import "encoding/json"

// Decision 0045 (3): a message in the content-block shape of Anthropic's
// Messages API, the shape the thread log keeps. ReadMessage keeps each
// block's JSON, so LogData gives back the same bytes.

// ReadMessage reads a message in the stored shape: {type, parent_tool_use_id,
// isSynthetic, message: {id, role, content}}.
func ReadMessage(msg Msg) Message {
	typ, _ := msg["type"].(string)
	inner, _ := msg["message"].(map[string]any)
	m := Message{Role: Role(typ), typ: msg["type"], parent: msg["parent_tool_use_id"], role: inner["role"], read: true}
	m.Parent, _ = msg["parent_tool_use_id"].(string)
	m.Synthetic, _ = msg["isSynthetic"].(bool)
	m.ID, _ = inner["id"].(string)
	switch c := inner["content"].(type) {
	case string:
		m.Text = c
	case []any:
		for _, x := range c {
			b, _ := x.(map[string]any)
			if b == nil {
				continue
			}
			m.Blocks = append(m.Blocks, readBlock(b))
		}
	}
	return m
}

func readBlock(b map[string]any) Block {
	raw, _ := json.Marshal(b)
	str := func(k string) string { s, _ := b[k].(string); return s }
	switch t := str("type"); t {
	case "text":
		return Text{Text: str("text"), raw: raw}
	case "thinking", "redacted_thinking":
		return Thinking{raw: raw}
	case "tool_use":
		in, _ := b["input"].(map[string]any)
		return ToolCall{ID: str("id"), Name: str("name"), Input: in, raw: raw}
	case "tool_result":
		r := ToolResult{ToolUseID: str("tool_use_id"), Text: resultText(b["content"]), raw: raw}
		r.IsError, _ = b["is_error"].(bool)
		return r
	case "image":
		src, _ := b["source"].(map[string]any)
		mt, _ := src["media_type"].(string)
		d, _ := src["data"].(string)
		return Image{MediaType: mt, Data: d, raw: raw}
	default:
		return Other{Type: t, raw: raw}
	}
}

// resultText is a tool result's content as text.
func resultText(c any) string {
	switch v := c.(type) {
	case string:
		return v
	case []any:
		s := ""
		for _, x := range v {
			if b, _ := x.(map[string]any); b["type"] == "text" {
				t, _ := b["text"].(string)
				s += t + "\n"
			}
		}
		return s
	}
	return ""
}
