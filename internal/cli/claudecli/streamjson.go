package claudecli

import (
	"github.com/meros/fyr/internal/tokens"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// Decision 0045, V0.typed-events-define, V0.typed-events-adapters: the
// translation of the claude CLI's stream-json messages into Fyr's events.

// Translate is the events one stream-json message carries, in order: none
// for a message Fyr does not read.
func Translate(msg cli.Msg) []cli.Event {
	typ, _ := msg["type"].(string)
	sub, _ := msg["subtype"].(string)
	switch typ {
	case "system":
		switch sub {
		case "init":
			sid, _ := msg["session_id"].(string)
			model, _ := msg["model"].(string)
			return []cli.Event{cli.TurnStarted{}, cli.SessionStarted{SessionID: sid, Model: model, Reads: cli.ReadsAtStep}}
		case "api_retry":
			r := cli.Retry{Attempt: int(tokens.Num(msg, "attempt")), Delay: time.Duration(tokens.Num(msg, "retry_delay_ms")) * time.Millisecond}
			r.Error, _ = msg["error"].(string)
			return []cli.Event{r}
		case "background_tasks_changed":
			return []cli.Event{cli.BackgroundTasks{Tasks: taskList(msg)}}
		}
		if e, ok := taskEvent(msg, sub); ok {
			return []cli.Event{e}
		}
		return nil
	case "assistant", "user":
		m := message(msg)
		if m.Role == cli.Assistant && !m.FromSubagent() {
			out := []cli.Event{cli.TurnStarted{}, m}
			if p, ok := todoPlan(m); ok {
				out = append(out, p)
			}
			return out
		}
		return []cli.Event{m}
	case "command_lifecycle":
		id, _ := msg["command_uuid"].(string)
		if id == "" {
			id, _ = msg["uuid"].(string)
		}
		st, _ := msg["state"].(string)
		switch s := cli.DeliveryState(st); s {
		case cli.Queued, cli.Started, cli.Completed, cli.Cancelled:
			if s == cli.Started {
				return []cli.Event{cli.Delivery{MessageID: id, State: s}, cli.TurnStarted{}}
			}
			return []cli.Event{cli.Delivery{MessageID: id, State: s}}
		}
		return nil
	case "rate_limit_event":
		info, _ := msg["rate_limit_info"].(map[string]any)
		if info == nil {
			return []cli.Event{cli.RateLimit{}}
		}
		return []cli.Event{rateLimit(info)}
	case "result":
		e := cli.TurnEnded{Duration: time.Duration(tokens.Num(msg, "duration_ms")) * time.Millisecond, Turns: int(tokens.Num(msg, "num_turns"))}
		e.IsError, _ = msg["is_error"].(bool)
		e.Text, _ = msg["result"].(string)
		e.Reason, _ = msg["subtype"].(string)
		if r, ok := usage(msg); ok {
			e.Usage = &r
		}
		return []cli.Event{e}
	}
	return nil
}

// resultEvent is the TurnEnded of a result message.
func resultEvent(res cli.Msg) cli.TurnEnded {
	for _, e := range Translate(res) {
		if t, ok := e.(cli.TurnEnded); ok {
			return t
		}
	}
	return cli.TurnEnded{}
}

// message reads an assistant or user message.
func message(msg cli.Msg) cli.Message {
	m := cli.ReadMessage(msg)
	inner, _ := msg["message"].(map[string]any)
	if u, _ := inner["usage"].(map[string]any); u != nil && m.Role == cli.Assistant {
		c := APIUsage(u)
		m.Request = &c
	}
	return m
}

// todoPlan is the main agent's to-do list as a Plan (V0.agent-plan): the
// last TodoWrite call of the message, whose input is the whole list.
func todoPlan(m cli.Message) (cli.Plan, bool) {
	var p cli.Plan
	found := false
	for _, b := range m.Blocks {
		c, ok := b.(cli.ToolCall)
		if !ok || c.Name != "TodoWrite" {
			continue
		}
		todos, ok := c.Input["todos"].([]any)
		if !ok {
			continue
		}
		p, found = cli.Plan{}, true
		for _, x := range todos {
			t, _ := x.(map[string]any)
			text, _ := t["content"].(string)
			st, _ := t["status"].(string)
			if s, _ := t["activeForm"].(string); s != "" && cli.StepStatusOf(st) == cli.StepActive {
				text = s // the present-tense form of the step that runs
			}
			if text == "" {
				continue
			}
			p.Steps = append(p.Steps, cli.PlanStep{Text: text, Status: cli.StepStatusOf(st)})
		}
	}
	return p, found
}

// taskEvent reads a task message (SPEC 0.5 V0.16).
func taskEvent(m cli.Msg, sub string) (cli.TaskChanged, bool) {
	str := func(x map[string]any, k string) string { s, _ := x[k].(string); return s }
	k := cli.Task{ID: str(m, "task_id"), ToolUseID: str(m, "tool_use_id"), ToolUses: -1, Tokens: -1}
	if k.ID == "" {
		return cli.TaskChanged{}, false
	}
	switch sub {
	case "task_started":
		k.Description, k.Type = str(m, "description"), str(m, "task_type")
		k.Background, _ = m["is_backgrounded"].(bool)
		return cli.TaskChanged{Phase: cli.TaskStarted, Task: k}, true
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
		return cli.TaskChanged{Phase: cli.TaskProgress, Task: k}, true
	case "task_updated":
		p, _ := m["patch"].(map[string]any)
		k.Status = str(p, "status")
		return cli.TaskChanged{Phase: cli.TaskUpdated, Task: k}, true
	case "task_notification":
		k.Status, k.Summary = str(m, "status"), str(m, "summary")
		return cli.TaskChanged{Phase: cli.TaskEnded, Task: k}, true
	}
	return cli.TaskChanged{}, false
}

// taskList reads background_tasks_changed.
func taskList(m cli.Msg) []cli.Task {
	raw, _ := m["tasks"].([]any)
	var out []cli.Task
	for _, x := range raw {
		t, _ := x.(map[string]any)
		id, _ := t["task_id"].(string)
		if id == "" {
			continue
		}
		d, _ := t["description"].(string)
		ty, _ := t["task_type"].(string)
		out = append(out, cli.Task{ID: id, Description: d, Type: ty, Background: true, ToolUses: -1, Tokens: -1})
	}
	return out
}

// rateLimit reads rate_limit_info: utilization is a fraction (0–1) and
// resetsAt Unix seconds; unifiedWindows, when there, names every window.
func rateLimit(info map[string]any) cli.RateLimit {
	r := cli.RateLimit{}
	r.Status, _ = info["status"].(string)
	win := func(typ string, w map[string]any) (cli.RateWindow, bool) {
		u, ok := w["utilization"].(float64)
		if !ok {
			return cli.RateWindow{}, false
		}
		rw := cli.RateWindow{Type: typ, Used: u}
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
func APIUsage(u map[string]any) tokens.Count {
	c := tokens.Count{Input: tokens.Num(u, "input_tokens"), Output: tokens.Num(u, "output_tokens"), CacheRead: tokens.Num(u, "cache_read_input_tokens")}
	if cc, _ := u["cache_creation"].(map[string]any); cc != nil {
		c.CacheWrite5m, c.CacheWrite1h = tokens.Num(cc, "ephemeral_5m_input_tokens"), tokens.Num(cc, "ephemeral_1h_input_tokens")
	}
	if all := tokens.Num(u, "cache_creation_input_tokens"); c.CacheWrite5m+c.CacheWrite1h < all {
		c.CacheWrite5m += all - c.CacheWrite5m - c.CacheWrite1h // an older CLI: no split, the API's default TTL
	}
	if d, _ := u["output_tokens_details"].(map[string]any); d != nil {
		c.Thinking = tokens.Num(d, "thinking_tokens")
	}
	if s, _ := u["server_tool_use"].(map[string]any); s != nil {
		c.WebSearch, c.WebFetch = tokens.Num(s, "web_search_requests"), tokens.Num(s, "web_fetch_requests")
	}
	return c
}
