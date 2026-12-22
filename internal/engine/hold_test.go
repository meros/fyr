package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// V0.hold-and-stopped: the lead holds its goal in one call: idle threads get
// no turn, a settled one is left alone, a thread outside is refused, and a
// resume wakes the one it names.
func TestThreadHoldTool(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "lead it", "goal": true})
	lead := r.ThreadID
	h.wait(lead, "done", state(core.Done))
	mk := func(title string) string {
		t.Helper()
		if text, isErr := callAs(t, h.e, lead, "thread_new", map[string]any{"cwd": h.dir, "text": "work on " + title, "title": title}); isErr {
			t.Fatal(text)
		}
		for _, d := range h.e.Snapshot() {
			if d.Title == title {
				// The run, then the one question of what it waits for.
				h.wait(d.ID, "stopped", func(th core.Thread, _ core.Attention) bool {
					return th.RunEnds >= 2 && !th.Running && th.Starting == nil
				})
				return d.ID
			}
		}
		t.Fatal("no thread " + title)
		return ""
	}
	one, two, gone := mk("One"), mk("Two"), mk("Gone")
	outside := h.create("someone else's work")
	h.wait(outside, "done", state(core.Done))
	h.cmd("thread.settle", gone, nil)

	if text, isErr := callAs(t, h.e, lead, "thread_hold", map[string]any{"goal": true}); !isErr || !strings.Contains(text, "why is required") {
		t.Fatalf("%v %s", isErr, text)
	}
	ends := func(id string) int { th, _ := h.e.Thread(id); return th.RunEnds }
	before := ends(one)
	text, isErr := callAs(t, h.e, lead, "thread_hold", map[string]any{"goal": true, "why": "one at a time"})
	if isErr || !strings.Contains(text, one) || !strings.Contains(text, two) || strings.Contains(text, gone) || strings.Contains(text, lead) {
		t.Fatalf("%v %s", isErr, text)
	}
	th, _ := h.e.Thread(one)
	if th.Hold == nil || th.Running || th.Starting != nil || ends(one) != before {
		t.Fatalf("hold=%+v running=%v ends %d → %d", th.Hold, th.Running, before, ends(one))
	}
	if text, isErr = callAs(t, h.e, lead, "thread_hold", map[string]any{"threads": []any{outside}, "why": "x"}); !isErr || !strings.Contains(text, "Left alone") {
		t.Fatalf("%v %s", isErr, text)
	}
	if text, isErr = callAs(t, h.e, one, "thread_hold", map[string]any{"resume": true}); !isErr {
		t.Fatalf("a thread ended its lead's hold: %s", text)
	}
	if text, isErr = callAs(t, h.e, lead, "thread_hold", map[string]any{"threads": []any{one}, "resume": true}); isErr {
		t.Fatal(text)
	}
	h.wait(one, "woken by the resume", func(th core.Thread, _ core.Attention) bool { return th.RunEnds > before && !th.Running })
	if !hasEvent(h.events(one), "user", "The hold on this thread is over") {
		t.Fatal("the agent was not told")
	}
	if th, _ := h.e.Thread(two); th.Hold == nil {
		t.Fatal("the other thread was resumed too")
	}
}
