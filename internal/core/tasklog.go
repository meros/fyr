package core

import "maps"

// taskLog is what the timeline keeps of a task's events
// (V0.foreground-command-quiet). The CLI reports every foreground Bash as a
// local_bash task, and a command that exits non-zero ends "failed": that exit
// is the tool's result, which the agent reads and the timeline already shows,
// not a failed agent. So a foreground command's events are dropped, and the
// others carry the task's type, so the client names a background command a
// command, never an agent. A foreground Bash the agent moved to the
// background is background by the time it ends, so its end is kept.
func taskLog(t *Thread, id string, log []Event) []Event {
	var k *Task
	for i := range t.Tasks {
		if t.Tasks[i].ID == id {
			k = &t.Tasks[i]
			break
		}
	}
	if k == nil || len(log) == 0 {
		return log
	}
	out := make([]Event, 0, len(log))
	for _, ev := range log {
		d, ok := ev.Data.(map[string]any)
		if ev.Type != "task" || !ok {
			out = append(out, ev)
			continue
		}
		if foregroundCommand(*k) {
			continue
		}
		if k.Type != "" {
			d = maps.Clone(d)
			d["type"] = k.Type
			ev.Data = d
		}
		out = append(out, ev)
	}
	return out
}

// foregroundCommand: a Bash the agent waits on in its turn, which the CLI
// reports as a task as well.
func foregroundCommand(k Task) bool {
	return k.Type == "local_bash" && !k.Background && k.Tool != "Monitor"
}
