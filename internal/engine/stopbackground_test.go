package engine

import (
	"strings"
	"testing"

	"github.com/meros/fyr/internal/core"
)

// V0.stop-ends-background, reproduced from thread t_409a8a489de9014b: a
// background subagent kept writing after the main turn ended; Fyr read its
// messages as a turn of the agent, so the thread showed Running and offered
// Stop. The owner's Stop then made the CLI kill every background agent, the
// agent was not told, and the strip read "finished".
func TestSubagentOutputIsNotARun(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 0)
	id := h.create("agentwork")
	h.wait(id, "the turn that launched the agent ended", func(t core.Thread, _ core.Attention) bool {
		return !t.Running && t.Summary == "agent launched"
	})
	// The process handles the stream in order: once two of the subagent's
	// messages are in the log, the run they would have started is too.
	h.wait(id, "the subagent wrote twice", func(core.Thread, core.Attention) bool {
		return strings.Count(eventsText(h, id, "msg"), `"parent_tool_use_id":"tu_ag2"`) >= 2
	})
	th, _ := h.e.Thread(id)
	if th.Running {
		t.Fatal("a background subagent's message started a run of the thread")
	}
	if r := h.cmd("thread.interrupt", id, nil); r.OK {
		t.Fatalf("Stop is offered while only a background agent works: %+v", r)
	}
}

// V0.stop-ends-background: the owner's Stop during a run also ends the
// background agents (the CLI's interrupt kills them). The task reads as
// stopped, never finished, and the agent is told with its next message
// which one ended, so it can start it again.
func TestStopNamesTheBackgroundAgentsItEnded(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 0)
	id := h.create("agentwork")
	h.wait(id, "the turn that launched the agent ended", func(t core.Thread, _ core.Attention) bool {
		return !t.Running && t.Summary == "agent launched"
	})
	if r := h.cmd("thread.send", id, core.Args{"text": "hang"}); !r.OK {
		t.Fatalf("send: %+v", r)
	}
	h.wait(id, "the hanging turn runs", runLive)
	if r := h.cmd("thread.interrupt", id, nil); !r.OK {
		t.Fatalf("interrupt: %+v", r)
	}
	// V0.stop-background-test-flake: V0.task-end-once updates Thread.Tasks on
	// task_updated but defers the timeline's ended line until task_notification
	// arrives with the summary (or TaskEndGrace), so wait for both the terminal
	// status and the notification's summary.
	th := h.wait(id, "the background agent ended with its notification", func(t core.Thread, _ core.Attention) bool {
		for _, k := range t.Tasks {
			if k.ID == "ag2" {
				return k.Status != core.TaskRunning && k.Summary != ""
			}
		}
		return false
	})
	for _, k := range th.Tasks {
		if k.ID == "ag2" && k.Status != core.TaskStopped {
			t.Fatalf("the killed agent reads %q, not stopped", k.Status)
		}
	}
	taskEvents := eventsText(h, id, "task")
	if strings.Contains(taskEvents, `"status":"killed"`) {
		t.Fatal("the timeline carries the CLI's killed, which the strip reads as finished")
	}
	// V0.task-end-once: task_updated followed by task_notification emits one
	// ended timeline line with the summary, never a blank duplicate before it.
	if n := strings.Count(taskEvents, `"kind":"ended"`); n != 1 || !strings.Contains(taskEvents, `"summary":"Audit sources"`) {
		t.Fatalf("ended task events = %d, want 1 with summary:\n%s", n, taskEvents)
	}
	var told string
	for _, n := range th.Feed.Queue {
		if n.Key == "task.stopped:ag2" {
			told = n.What
		}
	}
	if !strings.Contains(told, `background agent "Audit sources"`) {
		t.Fatalf("the agent is not told which task the Stop ended: %+v", th.Feed.Queue)
	}
}

// eventsText joins the data of a thread's events of one type.
func eventsText(h *harness, id, typ string) string {
	var b strings.Builder
	for _, e := range h.events(id) {
		if e.Type == typ {
			b.Write(e.Data)
			b.WriteByte('\n')
		}
	}
	return b.String()
}
