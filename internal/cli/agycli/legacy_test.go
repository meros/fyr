package agycli

import (
	"encoding/json"
	"sync"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/runner"
)

// V0.typed-events-adapters: the session emits typed events now. The tests
// below were written against the stream-json maps it emitted before; this
// writes each batch back as the map it replaced, so they still check the
// same behaviour.

var outs sync.Map // cli.Session → <-chan cli.Msg

// outOf is s's events as the stream-json maps they replaced, one per batch.
func outOf(s cli.Session) <-chan cli.Msg {
	if ch, ok := outs.Load(s); ok {
		return ch.(chan cli.Msg)
	}
	ch := make(chan cli.Msg, 256)
	if prev, loaded := outs.LoadOrStore(s, ch); loaded {
		return prev.(chan cli.Msg)
	}
	go func() {
		defer close(ch)
		for b := range s.Events() {
			if m := legacy(b); m != nil {
				ch <- m
			}
		}
	}()
	return ch
}

// legacy is the stream-json map a batch replaced: its last event that is
// not a TurnStarted (a delivery that starts a turn is the delivery).
func legacy(b cli.Batch) cli.Msg {
	var m cli.Msg
	for _, ev := range b.Events {
		switch e := ev.(type) {
		case cli.Delivery:
			m = cli.Msg{"type": "command_lifecycle", "command_uuid": e.MessageID, "state": string(e.State)}
		case cli.SessionStarted:
			m = cli.Msg{"type": "system", "subtype": "init", "session_id": e.SessionID, "model": e.Model}
		case cli.Message:
			var d cli.Msg
			j, _ := json.Marshal(e.LogData(0))
			json.Unmarshal(j, &d)
			if inner, _ := d["message"].(map[string]any); inner != nil {
				d["message"] = cli.Msg(inner)
				var content []any
				for _, x := range blocksWithThinking(e) {
					content = append(content, x)
				}
				inner["content"] = content
			}
			delete(d, "parent_tool_use_id")
			m = d
		case cli.BackgroundTasks:
			var tasks []any
			for _, t := range e.Tasks {
				tasks = append(tasks, cli.Msg{"task_id": t.ID, "task_type": t.Type, "description": t.Description})
			}
			m = cli.Msg{"type": "system", "subtype": "background_tasks_changed", "tasks": tasks}
		case cli.TaskChanged:
			switch e.Phase {
			case cli.TaskStarted:
				m = cli.Msg{"type": "system", "subtype": "task_started", "task_id": e.Task.ID, "tool_use_id": e.Task.ToolUseID,
					"task_type": e.Task.Type, "description": e.Task.Description, "is_backgrounded": e.Task.Background}
			case cli.TaskEnded:
				m = cli.Msg{"type": "system", "subtype": "task_notification", "task_id": e.Task.ID, "status": e.Task.Status, "summary": e.Task.Summary}
			}
		case cli.TurnEnded:
			m = cli.Msg{"type": "result", "subtype": e.Reason, "is_error": e.IsError, "result": e.Text}
			if e.Usage != nil {
				c := e.Usage.Models[""]
				m["usage"] = map[string]any{"inputTokens": float64(c.Input), "outputTokens": float64(c.Output),
					"cachedReadTokens": float64(c.CacheRead), "cachedWriteTokens": float64(c.CacheWrite5m), "thoughtTokens": float64(c.Thinking)}
			}
			if e.Duration > 0 {
				m["duration_ms"] = float64(e.Duration.Milliseconds())
			}
		}
	}
	if m != nil && b.Seq > 0 {
		m[runner.SeqKey] = b.Seq
	}
	return m
}

// blocksWithThinking is a message's blocks as maps, thinking kept (the log
// drops it; the old stream carried it).
func blocksWithThinking(m cli.Message) []any {
	var out []any
	for _, b := range m.Blocks {
		var v map[string]any
		json.Unmarshal(b.JSON(), &v)
		if _, ok := b.(cli.Thinking); ok {
			v = map[string]any{"type": "thinking", "thinking": ""}
		}
		out = append(out, cli.Msg(v))
	}
	return out
}
