package cli

import (
	"encoding/json"
	"time"
)

// V0.typed-events-define (decision 0045 (5) step 1): the translation of the
// claude CLI's stream-json messages into Fyr's events. It sits here while
// both adapters still emit stream-json (agycli emulates it); it moves into
// claudecli once agycli emits events itself.

// StreamJSON translates stream-json messages. Usage reads a result's usage
// report (the adapter's own reader); nil leaves TurnEnded.Usage nil.
type StreamJSON struct {
	Usage UsageReader
}

// Translate is the events one stream-json message carries, in order: none
// for a message Fyr does not read.
func (t StreamJSON) Translate(msg Msg) []Event {
	typ, _ := msg["type"].(string)
	sub, _ := msg["subtype"].(string)
	switch typ {
	case "system":
		switch sub {
		case "init":
			sid, _ := msg["session_id"].(string)
			model, _ := msg["model"].(string)
			return []Event{TurnStarted{}, SessionStarted{SessionID: sid, Model: model}}
		case "api_retry":
			r := Retry{Attempt: int(Num(msg, "attempt")), Delay: time.Duration(Num(msg, "retry_delay_ms")) * time.Millisecond}
			r.Error, _ = msg["error"].(string)
			return []Event{r}
		case "background_tasks_changed":
			return []Event{BackgroundTasks{Tasks: taskList(msg)}}
		}
		if e, ok := taskEvent(msg, sub); ok {
			return []Event{e}
		}
		return nil
	case "assistant", "user":
		m := message(msg)
		if m.Role == Assistant && !m.FromSubagent() {
			return []Event{TurnStarted{}, m}
		}
		return []Event{m}
	case "command_lifecycle":
		id, _ := msg["command_uuid"].(string)
		if id == "" {
			id, _ = msg["uuid"].(string)
		}
		st, _ := msg["state"].(string)
		switch s := DeliveryState(st); s {
		case Queued, Started, Completed, Cancelled:
			if s == Started {
				return []Event{Delivery{MessageID: id, State: s}, TurnStarted{}}
			}
			return []Event{Delivery{MessageID: id, State: s}}
		}
		return nil
	case "rate_limit_event":
		info, _ := msg["rate_limit_info"].(map[string]any)
		if info == nil {
			return []Event{RateLimit{}}
		}
		return []Event{rateLimit(info)}
	case "result":
		e := TurnEnded{Duration: time.Duration(Num(msg, "duration_ms")) * time.Millisecond}
		e.IsError, _ = msg["is_error"].(bool)
		e.Text, _ = msg["result"].(string)
		e.Reason, _ = msg["subtype"].(string)
		if t.Usage != nil {
			if r, ok := t.Usage.Usage(msg); ok {
				e.Usage = &r
			}
		}
		return []Event{e}
	}
	return nil
}

// message reads an assistant or user message.
func message(msg Msg) Message {
	typ, _ := msg["type"].(string)
	inner, _ := msg["message"].(map[string]any)
	m := Message{Role: Role(typ), typ: msg["type"], parent: msg["parent_tool_use_id"], role: inner["role"], read: true}
	m.Parent, _ = msg["parent_tool_use_id"].(string)
	m.Synthetic, _ = msg["isSynthetic"].(bool)
	m.ID, _ = inner["id"].(string)
	if u, _ := inner["usage"].(map[string]any); u != nil && typ == "assistant" {
		c := APIUsage(u)
		m.Request = &c
	}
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

// taskEvent reads a task message (SPEC 0.5 V0.16).
func taskEvent(m Msg, sub string) (TaskChanged, bool) {
	str := func(x map[string]any, k string) string { s, _ := x[k].(string); return s }
	k := Task{ID: str(m, "task_id"), ToolUseID: str(m, "tool_use_id"), ToolUses: -1, Tokens: -1}
	if k.ID == "" {
		return TaskChanged{}, false
	}
	switch sub {
	case "task_started":
		k.Description, k.Type = str(m, "description"), str(m, "task_type")
		k.Background, _ = m["is_backgrounded"].(bool)
		return TaskChanged{Phase: TaskStarted, Task: k}, true
	case "task_progress":
		k.Description, k.LastTool = str(m, "description"), str(m, "last_tool_name")
		if u, _ := m["usage"].(map[string]any); u != nil {
			if n, ok := u["tool_uses"].(float64); ok {
				k.ToolUses = int(n)
			}
			if n, ok := u["total_tokens"].(float64); ok {
				k.Tokens = int(n)
			}
		}
		return TaskChanged{Phase: TaskProgress, Task: k}, true
	case "task_updated":
		p, _ := m["patch"].(map[string]any)
		k.Status = str(p, "status")
		return TaskChanged{Phase: TaskUpdated, Task: k}, true
	case "task_notification":
		k.Status, k.Summary = str(m, "status"), str(m, "summary")
		return TaskChanged{Phase: TaskEnded, Task: k}, true
	}
	return TaskChanged{}, false
}

// taskList reads background_tasks_changed.
func taskList(m Msg) []Task {
	raw, _ := m["tasks"].([]any)
	var out []Task
	for _, x := range raw {
		t, _ := x.(map[string]any)
		id, _ := t["task_id"].(string)
		if id == "" {
			continue
		}
		d, _ := t["description"].(string)
		ty, _ := t["task_type"].(string)
		out = append(out, Task{ID: id, Description: d, Type: ty, Background: true, ToolUses: -1, Tokens: -1})
	}
	return out
}

// rateLimit reads rate_limit_info: utilization is a fraction (0–1) and
// resetsAt Unix seconds; unifiedWindows, when there, names every window.
func rateLimit(info map[string]any) RateLimit {
	r := RateLimit{}
	r.Status, _ = info["status"].(string)
	win := func(typ string, w map[string]any) (RateWindow, bool) {
		u, ok := w["utilization"].(float64)
		if !ok {
			return RateWindow{}, false
		}
		rw := RateWindow{Type: typ, Used: u}
		if f, ok := w["resetsAt"].(float64); ok && f > 0 {
			rw.ResetsAt = time.Unix(int64(f), 0).UTC()
		}
		return rw, true
	}
	if uw, ok := info["unifiedWindows"].(map[string]any); ok {
		for key, v := range uw {
			if w, ok := v.(map[string]any); ok {
				if rw, ok := win(key, w); ok {
					r.Windows = append(r.Windows, rw)
				}
			}
		}
		if len(r.Windows) > 0 {
			return r
		}
	}
	typ, _ := info["rateLimitType"].(string)
	if rw, ok := win(typ, info); ok {
		r.Windows = append(r.Windows, rw)
	}
	return r
}

// APIUsage reads the usage shape of Anthropic's API (a result's usage, an
// assistant message's usage).
func APIUsage(u map[string]any) TokenCount {
	c := TokenCount{Input: Num(u, "input_tokens"), Output: Num(u, "output_tokens"), CacheRead: Num(u, "cache_read_input_tokens")}
	if cc, _ := u["cache_creation"].(map[string]any); cc != nil {
		c.CacheWrite5m, c.CacheWrite1h = Num(cc, "ephemeral_5m_input_tokens"), Num(cc, "ephemeral_1h_input_tokens")
	}
	if all := Num(u, "cache_creation_input_tokens"); c.CacheWrite5m+c.CacheWrite1h < all {
		c.CacheWrite5m += all - c.CacheWrite5m - c.CacheWrite1h // an older CLI: no split, the API's default TTL
	}
	if d, _ := u["output_tokens_details"].(map[string]any); d != nil {
		c.Thinking = Num(d, "thinking_tokens")
	}
	if s, _ := u["server_tool_use"].(map[string]any); s != nil {
		c.WebSearch, c.WebFetch = Num(s, "web_search_requests"), Num(s, "web_fetch_requests")
	}
	return c
}
