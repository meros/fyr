package agent

import (
	"sync"
	"testing"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

type taskRecHost struct {
	rlHost
	mu     sync.Mutex
	inputs []core.Input
}

func (h *taskRecHost) Apply(in core.Input) (any, error) {
	h.mu.Lock()
	h.inputs = append(h.inputs, in)
	h.mu.Unlock()
	return nil, nil
}

func (h *taskRecHost) endedLogs(taskID string) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, in := range h.inputs {
		if in.Kind != core.KindTask {
			continue
		}
		a, ok := in.Args.(core.TaskArgs)
		if !ok || a.Task.ID != taskID {
			continue
		}
		for _, ev := range a.Log {
			d, ok := ev.Data.(map[string]any)
			if ev.Type == "task" && ok && d["kind"] == "ended" {
				out = append(out, d)
			}
		}
	}
	return out
}

func (h *taskRecHost) taskStatuses(taskID string) []core.TaskStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []core.TaskStatus
	for _, in := range h.inputs {
		if in.Kind != core.KindTask {
			continue
		}
		a, ok := in.Args.(core.TaskArgs)
		if !ok || a.Task.ID != taskID || a.Task.Status == "" {
			continue
		}
		out = append(out, a.Task.Status)
	}
	return out
}

// V0.task-end-once: Claude CLI emits task_updated (empty summary) immediately
// followed by task_notification (full summary) when a background command or
// agent ends. Fyr must update task state at once and emit only one "ended"
// timeline event carrying the real summary, never a blank duplicate before it.
func TestTaskUpdatedThenNotificationLogsOnce(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		id           string
		taskType     string
		patchStatus  string
		notifyStatus string
		wantStatus   core.TaskStatus
		summary      string
	}{
		{
			name:         "failed background bash",
			id:           "b1",
			taskType:     "local_bash",
			patchStatus:  "failed",
			notifyStatus: "failed",
			wantStatus:   core.TaskFailed,
			summary:      `Background command "make test" failed with exit code 1`,
		},
		{
			name:         "completed background bash",
			id:           "b2",
			taskType:     "local_bash",
			patchStatus:  "completed",
			notifyStatus: "completed",
			wantStatus:   core.TaskCompleted,
			summary:      `Background command "make build" completed`,
		},
		{
			name:         "stopped background agent",
			id:           "a1",
			taskType:     "local_agent",
			patchStatus:  "killed",
			notifyStatus: "stopped",
			wantStatus:   core.TaskStopped,
			summary:      "Audit sources",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := &taskRecHost{}
			m := New(h, Config{Profile: func(string) provider.Profile { return provider.Profile{ID: "claude"} }})
			s := &session{thread: "t1", digest: newDigest()}

			m.handle(s, map[string]any{
				"type": "system", "subtype": "task_started",
				"task_id": tc.id, "description": "Work", "task_type": tc.taskType, "is_backgrounded": true,
			})
			m.handle(s, map[string]any{
				"type": "system", "subtype": "task_updated",
				"task_id": tc.id, "patch": map[string]any{"status": tc.patchStatus},
			})

			// State in Thread.Tasks updates immediately on task_updated, without
			// writing a blank "ended" timeline event before task_notification.
			statuses := h.taskStatuses(tc.id)
			if len(statuses) == 0 || statuses[len(statuses)-1] != tc.wantStatus {
				t.Fatalf("status after task_updated = %v, want %q", statuses, tc.wantStatus)
			}
			if got := h.endedLogs(tc.id); len(got) != 0 {
				t.Fatalf("task_updated emitted premature blank ended log: %+v", got)
			}

			m.handle(s, map[string]any{
				"type": "system", "subtype": "task_notification",
				"task_id": tc.id, "status": tc.notifyStatus, "summary": tc.summary,
			})

			got := h.endedLogs(tc.id)
			if len(got) != 1 {
				t.Fatalf("ended logs = %d, want 1: %+v", len(got), got)
			}
			if got[0]["status"] != tc.wantStatus || got[0]["summary"] != tc.summary {
				t.Fatalf("ended log = %+v, want status=%q summary=%q", got[0], tc.wantStatus, tc.summary)
			}
		})
	}
}
