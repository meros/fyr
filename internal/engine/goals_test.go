package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/stream"
)

func goalsOf(h *harness) []core.GoalView { return h.e.Goals() }

// SPEC 3.19: a goal starts its lead with the owner's text, the lead's prompt
// asks for the points, a thread it starts joins, and the goal outlives a
// restart.
func TestGoalFromNewThread(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "Make the app start faster\nIt takes 4 s.", "goal": true})
	if !r.OK {
		t.Fatalf("%+v", r)
	}
	lead := r.ThreadID
	gs := goalsOf(h)
	if len(gs) != 1 || gs[0].Lead != lead || gs[0].Title != "Make the app start faster" {
		t.Fatalf("goals %+v", gs)
	}
	if p := h.e.ProjectPrompt(lead); !strings.Contains(p, "leads the goal") || !strings.Contains(p, "3 to 7 short points") {
		t.Fatalf("lead prompt %q", p)
	}
	h.wait(lead, "done", state(core.Done))
	text, isErr := callAs(t, h.e, lead, "goal", map[string]any{"title": "Fast start", "points": []any{map[string]any{"text": "Starts in 1 s"}, map[string]any{"text": "Feels fast", "check": true}}})
	if isErr || !strings.Contains(text, `goal "Fast start" · 0 of 2 done`) || !strings.Contains(text, "p1 open: Starts in 1 s") {
		t.Fatalf("%v %s", isErr, text)
	}

	if text, isErr = callAs(t, h.e, lead, "thread_new", map[string]any{"cwd": h.dir, "text": "x", "point": "p9"}); !isErr || !strings.Contains(text, `no point "p9"`) {
		t.Fatalf("%v %s", isErr, text)
	}
	if text, isErr = callAs(t, h.e, lead, "thread_new", map[string]any{"cwd": h.dir, "text": "cache the list", "title": "Cache", "point": "p1"}); isErr {
		t.Fatal(text)
	}
	if text, isErr = callAs(t, h.e, lead, "thread_new", map[string]any{"cwd": h.dir, "text": "other", "title": "Other", "separate": true}); isErr {
		t.Fatal(text)
	}
	var cache, other string
	for _, d := range h.e.Snapshot() {
		switch d.Title {
		case "Cache":
			cache = d.ID
		case "Other":
			other = d.ID
		}
	}
	g := goalsOf(h)[0]
	if !slices.Equal(g.Threads, []string{lead, cache}) || !slices.Equal(g.Points[0].Threads, []string{cache}) {
		t.Fatalf("members %v, point %+v", g.Threads, g.Points[0])
	}
	if p := h.e.ProjectPrompt(cache); !strings.Contains(p, `part of the goal "Fast start"`) || !strings.Contains(p, `"Starts in 1 s"`) {
		t.Fatalf("member prompt %q", p)
	}
	if h.e.ProjectPrompt(other) != "" {
		t.Fatal("a separate thread hears of the goal")
	}
	if text, isErr = callAs(t, h.e, other, "goal", nil); !isErr || !strings.Contains(text, "in no goal") {
		t.Fatalf("%v %s", isErr, text)
	}

	h.wait(cache, "done", state(core.Done))
	h.wait(other, "done", state(core.Done))
	h.m.StopAll()
	h.e.st.Close()
	again := startHarness(t, h.dir, h.db, time.Minute)
	if got := goalsOf(again); len(got) != 1 || !slices.Equal(got[0].Threads, g.Threads) || len(got[0].Points) != 2 {
		t.Fatalf("after a restart %+v", got)
	}
}

// A start that fails leaves no goal and no member behind.
func TestGoalOfAFailedStart(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	undo, r := h.e.goalForNew("t_new", core.Args{"text": "x", "goal": true})
	if !r.OK || len(goalsOf(h)) != 1 {
		t.Fatalf("%+v", r)
	}
	if undo(); len(goalsOf(h)) != 0 {
		t.Fatalf("%+v", goalsOf(h))
	}
	lead := h.create("lead")
	id := h.cmd(core.KindGoalCreate, "", core.Args{"lead": lead}).Result.(map[string]any)["id"].(string)
	undo, r = h.e.goalForNew("t_new", core.Args{"goalId": id})
	if !r.OK || len(goalsOf(h)[0].Threads) != 2 {
		t.Fatalf("%+v", r)
	}
	if undo(); len(goalsOf(h)[0].Threads) != 1 {
		t.Fatalf("%+v", goalsOf(h))
	}
	if r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "x", "goalId": "goal_none"}); r.Status != 404 {
		t.Fatalf("%+v", r)
	}
}

// SPEC 3.19: the goal is sent when what it reads moves and not otherwise, a
// merged change makes its point done, and the landing is written down.
func TestGoalFollowsItsThreads(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("lead")
	h.wait(a, "done", state(core.Done))
	r := h.cmd(core.KindGoalCreate, "", core.Args{"lead": a, "title": "Fast start"})
	if !r.OK {
		t.Fatalf("%+v", r)
	}
	id := r.Result.(map[string]any)["id"].(string)
	if r := h.cmd(core.KindGoalPoints, "", core.Args{"id": id, "points": []any{map[string]any{"text": "Starts in 1 s"}}}); !r.OK {
		t.Fatalf("%+v", r)
	}
	const pr = "https://github.com/acme/api/pull/7"
	if text, isErr := callAs(t, h.e, a, "change_open", map[string]any{"title": "Cache", "pr": pr}); isErr {
		t.Fatal(text)
	}
	if text, isErr := callAs(t, h.e, a, "goal", map[string]any{"point": "p1", "change": pr}); isErr {
		t.Fatal(text)
	}
	ch := h.e.Hub.Subscribe()
	defer h.e.Hub.Unsubscribe(ch)
	now := time.Now()
	PRWatch{E: h.e}.Observe(a, core.PR{URL: pr, Repo: "acme/api", Number: 7, State: core.PRMerged, Head: "aaa1111", MergeSHA: "bbb2222", MergedAt: &now})
	eventually(t, "the point is done", func() bool { g := goalsOf(h)[0]; return g.Done == 1 })
	h.e.Tick()
	if l := goalsOf(h)[0].Points[0].Changes; len(l) != 1 || l[0].LandedAt == nil {
		t.Fatalf("landing not kept: %+v", l)
	}
	// The merge wakes the thread's agent, and its run moves the goal again at
	// any moment: so not a count, but no frame that says what the last one did.
	for range 3 {
		h.e.Tick()
	}
	n, last := 0, ""
	for len(ch) > 0 {
		f := <-ch
		if f.Event != stream.FrameGoals {
			continue
		}
		if string(f.Data) == last {
			t.Fatalf("a frame with nothing new: %s", last)
		}
		n, last = n+1, string(f.Data)
	}
	if n == 0 {
		t.Fatal("no goals frame")
	}
	if r := h.cmd(core.KindGoalDelete, "", core.Args{"id": id}); !r.OK || len(goalsOf(h)) != 0 {
		t.Fatalf("%+v", r)
	}
	if _, ok := h.e.Thread(a); !ok {
		t.Fatal("the thread went with the goal")
	}
}
