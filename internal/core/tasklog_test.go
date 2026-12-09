package core

import (
	"testing"
	"time"
)

func taskStep(t *testing.T, th *Thread, k Task, log []Event, now time.Time) (*Thread, Result) {
	t.Helper()
	return fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindTask, Args: TaskArgs{Task: k, Log: log}}, now)
}

func endedEvents(evs []Event) []map[string]any {
	var out []map[string]any
	for _, ev := range evs {
		d, ok := ev.Data.(map[string]any)
		if ev.Type == "task" && ok && d["kind"] == "ended" {
			out = append(out, d)
		}
	}
	return out
}

// V0.foreground-command-quiet: a foreground local_bash task gets no timeline
// lines; a background local_bash task keeps them and carries its type.
func TestTaskLogForegroundQuietAndType(t *testing.T) {
	t.Parallel()
	th := &Thread{ID: "t", Title: "x"}

	fg := Task{ID: "f1", Description: "Check dir", Type: "local_bash", Status: TaskRunning, Background: false}
	th, res := taskStep(t, th, fg, []Event{{"task", map[string]any{"kind": "started", "id": "f1", "description": "Check dir", "status": TaskRunning}}}, ct0)
	if len(res.Events) != 0 {
		t.Fatalf("foreground start logged: %+v", res.Events)
	}
	th, res = taskStep(t, th, Task{ID: "f1", Status: TaskFailed, Summary: "exit 2"}, []Event{{"task", map[string]any{"kind": "ended", "id": "f1", "status": TaskFailed, "summary": "exit 2"}}}, ct0.Add(time.Second))
	if len(res.Events) != 0 {
		t.Fatalf("foreground end logged: %+v", res.Events)
	}

	bg := Task{ID: "b1", Description: "Run build", Type: "local_bash", Status: TaskRunning, Background: true}
	th, res = taskStep(t, th, bg, []Event{{"task", map[string]any{"kind": "started", "id": "b1", "description": "Run build", "status": TaskRunning}}}, ct0.Add(2*time.Second))
	if len(res.Events) != 1 {
		t.Fatalf("background start events: %+v", res.Events)
	}
	d := res.Events[0].Data.(map[string]any)
	if d["type"] != "local_bash" {
		t.Fatalf("background start missing type: %+v", d)
	}
}

// V0.task-end-once: a background task that has already logged an "ended"
// timeline event drops duplicate blank or identical "ended" events, fills a
// missing description from the task, preserves V0.stall-on-row hand-back
// summaries, and logs again if the same task restarts.
func TestTaskLogDeduplicatesEndedAndPreservesHandback(t *testing.T) {
	t.Parallel()
	th := &Thread{ID: "t", Title: "x"}

	// Start a background command and end it with its real summary.
	th, _ = taskStep(t, th, Task{ID: "b1", Description: "Run tests", Type: "local_bash", Status: TaskRunning, Background: true},
		[]Event{{"task", map[string]any{"kind": "started", "id": "b1", "description": "Run tests", "status": TaskRunning}}}, ct0)
	summary := `Background command "make test" failed with exit code 1`
	th, res := taskStep(t, th, Task{ID: "b1", Status: TaskFailed, Summary: summary},
		[]Event{{"task", map[string]any{"kind": "ended", "id": "b1", "description": "", "status": TaskFailed, "summary": summary}}}, ct0.Add(time.Second))
	ends := endedEvents(res.Events)
	if len(ends) != 1 || ends[0]["summary"] != summary || ends[0]["type"] != "local_bash" || ends[0]["description"] != "Run tests" {
		t.Fatalf("first end: %+v", ends)
	}

	// A blank duplicate "ended" event (e.g. out-of-order task_updated) is dropped.
	th, res = taskStep(t, th, Task{ID: "b1", Status: TaskFailed},
		[]Event{{"task", map[string]any{"kind": "ended", "id": "b1", "description": "", "status": TaskFailed, "summary": ""}}}, ct0.Add(2*time.Second))
	if got := endedEvents(res.Events); len(got) != 0 {
		t.Fatalf("blank duplicate logged: %+v", got)
	}

	// An identical duplicate "ended" event (same summary) is also dropped.
	th, res = taskStep(t, th, Task{ID: "b1", Status: TaskFailed, Summary: summary},
		[]Event{{"task", map[string]any{"kind": "ended", "id": "b1", "description": "", "status": TaskFailed, "summary": summary}}}, ct0.Add(3*time.Second))
	if got := endedEvents(res.Events); len(got) != 0 {
		t.Fatalf("identical duplicate logged: %+v", got)
	}

	// V0.stall-on-row: a subagent ends saying its report comes later, then
	// delivers the report via a second "ended" event with a new summary.
	th, _ = taskStep(t, th, Task{ID: "a1", Description: "Audit checks", Type: "local_agent", Status: TaskRunning, Background: true},
		[]Event{{"task", map[string]any{"kind": "started", "id": "a1", "description": "Audit checks", "status": TaskRunning}}}, ct0.Add(4*time.Second))
	later := "This agent has not reported yet: it is waiting on its own background work and will deliver its report through SubagentHandback when that finishes."
	th, res = taskStep(t, th, Task{ID: "a1", Status: TaskCompleted, Summary: later},
		[]Event{{"task", map[string]any{"kind": "ended", "id": "a1", "status": TaskCompleted, "summary": later}}}, ct0.Add(5*time.Second))
	if got := endedEvents(res.Events); len(got) != 1 || got[0]["summary"] != later {
		t.Fatalf("report-later end: %+v", got)
	}
	if findTask(th, "a1").ReportDue == nil {
		t.Fatal("reportDue not set")
	}
	delivered := `This agent's report was delivered to you as a message from "a1" (its SubagentHandback call).`
	th, res = taskStep(t, th, Task{ID: "a1", Status: TaskCompleted, Summary: delivered},
		[]Event{{"task", map[string]any{"kind": "ended", "id": "a1", "status": TaskCompleted, "summary": delivered}}}, ct0.Add(6*time.Second))
	if got := endedEvents(res.Events); len(got) != 1 || got[0]["summary"] != delivered {
		t.Fatalf("hand-back end dropped: %+v", got)
	}
	if findTask(th, "a1").ReportDue != nil {
		t.Fatal("reportDue not cleared on hand-back")
	}

	// A resumed task (started again under the same id) can log "ended" again.
	th, _ = taskStep(t, th, Task{ID: "a1", Description: "Audit checks", Type: "local_agent", Status: TaskRunning, Background: true},
		[]Event{{"task", map[string]any{"kind": "started", "id": "a1", "description": "Audit checks", "status": TaskRunning}}}, ct0.Add(7*time.Second))
	th, res = taskStep(t, th, Task{ID: "a1", Status: TaskCompleted, Summary: delivered},
		[]Event{{"task", map[string]any{"kind": "ended", "id": "a1", "status": TaskCompleted, "summary": delivered}}}, ct0.Add(8*time.Second))
	if got := endedEvents(res.Events); len(got) != 1 {
		t.Fatalf("resumed task end dropped: %+v", got)
	}
}
