package core

import "maps"

// taskLog is what the timeline keeps of a task's events
// (V0.foreground-command-quiet, V0.task-end-once). The CLI reports every
// foreground Bash as a local_bash task, and a command that exits non-zero ends
// "failed": that exit is the tool's result, which the agent reads and the
// timeline already shows, not a failed agent. So a foreground command's events
// are dropped, and the others carry the task's type (and description when
// missing), so the client names a background command a command, never an agent.
// A foreground Bash the agent moved to the background is background by the time
// it ends, so its end is kept. Duplicate blank or identical "ended" events are
// dropped once an "ended" event has been logged for the task's current run; an
// "ended" event with a new non-empty summary (such as a V0.stall-on-row
// hand-back) is kept.
func taskLog(t *Thread, id, prevSummary string, log []Event) []Event {
	k := findTask(t, id)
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
		kind, _ := d["kind"].(string)
		switch kind {
		case "started":
			k.EndLogged = false
		case "ended":
			sum, _ := d["summary"].(string)
			if k.EndLogged && (sum == "" || sum == prevSummary) {
				continue
			}
			k.EndLogged = true
			if sum != "" {
				prevSummary = sum
			}
		}
		needType := k.Type != ""
		desc, _ := d["description"].(string)
		needDesc := desc == "" && k.Description != ""
		if needType || needDesc {
			d = maps.Clone(d)
			if needType {
				d["type"] = k.Type
			}
			if needDesc {
				d["description"] = k.Description
			}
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
