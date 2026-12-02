package core

import (
	"fmt"
	"strings"
)

// V0.stop-ends-background: the CLI's interrupt (the owner's Stop) kills
// every background task of the session, subagents included, and tells the
// model nothing. A task the Stop ended is named to the agent with the next
// message, so it knows the work is gone and can start it again.

// stopNoticeText is the sentence for one task the owner's Stop ended.
func stopNoticeText(k Task) string {
	return fmt.Sprintf("The owner's Stop also ended your %s %q (task %s) before it finished: its result will not come and SendMessage cannot reach it. Start it again if that work should go on.", taskWhat(k), taskName(k), k.ID)
}

// taskStopNotices: a background task that went from running to stopped in
// this reduce, by the owner's Stop.
func taskStopNotices(r Reduced) []Notice {
	if r.In.Kind != KindTask {
		return nil
	}
	a, err := argsOf[TaskArgs](r.In)
	if err != nil || !a.ByStop {
		return nil
	}
	was := findTask(r.Before, a.Task.ID)
	now := findTask(r.After, a.Task.ID)
	if was == nil || now == nil || was.Status != TaskRunning || now.Status != TaskStopped || !now.Background {
		return nil
	}
	return []Notice{{About: "thread", Key: "task.stopped:" + now.ID, What: stopNoticeText(*now)}}
}

func findTask(t *Thread, id string) *Task {
	if t == nil {
		return nil
	}
	for i := range t.Tasks {
		if t.Tasks[i].ID == id {
			return &t.Tasks[i]
		}
	}
	return nil
}

// V0.lost-process-names-tasks: the agent process died (killed while idle,
// or with a run) and its background tasks ended with it. The next process
// does not report them, so the thread sat on its last promise ("its exit
// will wake this thread"). One wake per loss names them all. A task the
// owner's Stop already ended is stopped before the loss and is not named
// again; a restart (V0.143) names its tasks in its own note. A settled or
// archived thread is not told: nothing waits for its work any more.
func taskLostNotices(r Reduced) []Notice {
	if r.In.Kind != KindProcessLost || r.Before == nil || r.After == nil || r.After.Asleep() {
		return nil
	}
	var names []string
	for _, was := range r.Before.Tasks {
		now := findTask(r.After, was.ID)
		if was.Status != TaskRunning || !was.Background || now == nil || now.Status != TaskStopped {
			continue
		}
		names = append(names, fmt.Sprintf("%s %q (task %s)", taskWhat(was), taskName(was), was.ID))
	}
	if len(names) == 0 {
		return nil
	}
	return []Notice{{About: "thread", Key: "task.lost:" + r.Now.UTC().Format("20060102T150405.000"), What: "Your agent process ended, and your " + strings.Join(names, ", ") +
		" ended with the agent process before finishing: no result or exit will come from it. Start it again if that work should go on, or tell the owner what is left undone."}}
}

func taskWhat(k Task) string {
	switch k.Type {
	case "local_agent":
		return "background agent"
	case "local_bash":
		return "background command"
	}
	return "background task"
}

func taskName(k Task) string {
	if k.Description == "" {
		return k.ID
	}
	return k.Description
}
