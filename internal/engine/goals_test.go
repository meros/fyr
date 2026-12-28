package engine

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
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
	if p := h.e.ProjectPrompt(lead); !strings.Contains(p, "leads the workspace") || !strings.Contains(p, "Points are optional") {
		t.Fatalf("lead prompt %q", p)
	}
	h.wait(lead, "done", state(core.Done))
	// Both workspace (primary) and goal (silent alias) work identically.
	text, isErr := callAs(t, h.e, lead, "goal", map[string]any{"title": "Fast start", "points": []any{map[string]any{"text": "Starts in 1 s"}, map[string]any{"text": "Feels fast", "check": true}}})
	if isErr || !strings.Contains(text, `workspace "Fast start" · 0 of 2 done`) || !strings.Contains(text, "p1 open: Starts in 1 s") {
		t.Fatalf("%v %s", isErr, text)
	}
	if wsText, wsErr := callAs(t, h.e, lead, "workspace", nil); wsErr || !strings.Contains(wsText, `workspace "Fast start" · 0 of 2 done`) {
		t.Fatalf("workspace tool: %v %s", wsErr, wsText)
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
	if p := h.e.ProjectPrompt(cache); !strings.Contains(p, `part of the workspace "Fast start"`) || !strings.Contains(p, `"Starts in 1 s"`) {
		t.Fatalf("member prompt %q", p)
	}
	if h.e.ProjectPrompt(other) != "" {
		t.Fatal("a separate thread hears of the goal")
	}
	if text, isErr = callAs(t, h.e, other, "workspace", nil); !isErr || !strings.Contains(text, "in no workspace") {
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

// V0.workspace-core: multi-project owner-led workspaces, 0-thread persistence,
// project.delete atomic pruning, static Project Directory, workspace tool +
// goal silent alias, post-commit workspace.told without self-spam, mid-flight
// Lead manifest seeding, Run card OkAt sync, and Lead surviving thread.settle.
func TestWorkspaceLifecycleAndNotices(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)

	dirWM := filepath.Join(h.dir, "acme-wm")
	dirBar := filepath.Join(h.dir, "acme-bar")
	if err := os.MkdirAll(dirWM, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirBar, 0o755); err != nil {
		t.Fatal(err)
	}
	rWM := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-wm", "folder": dirWM})
	rBar := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-bar", "folder": dirBar})
	if !rWM.OK || !rBar.OK {
		t.Fatalf("projects: %+v %+v", rWM, rBar)
	}
	pWM := rWM.Result.(map[string]any)["id"].(string)
	pBar := rBar.Result.(map[string]any)["id"].(string)

	// 1. Verify workspace is listed in tools/list and goal is a hidden silent alias.
	srv := mcp.New(func(string) (string, bool) { return "t", true })
	h.e.Tools(srv)
	req := httptest.NewRequest("POST", "/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	req.Header.Set("Authorization", "Bearer x")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	hasWS, hasGoal := false, false
	for _, tl := range listResp.Result.Tools {
		if tl.Name == "workspace" {
			hasWS = true
		}
		if tl.Name == "goal" {
			hasGoal = true
		}
	}
	if !hasWS || hasGoal {
		t.Fatalf("tools/list: workspace=%v goal=%v (want true, false)", hasWS, hasGoal)
	}

	// 2. Create owner-led, 0-thread multi-project workspace via workspace.create alias.
	rc := h.cmd("workspace.create", "", core.Args{"title": "Protocol v1", "projects": []any{pWM, pBar}})
	if !rc.OK {
		t.Fatalf("workspace.create: %+v", rc)
	}
	wsID := rc.Result.(map[string]any)["id"].(string)
	gs := goalsOf(h)
	if len(gs) != 1 || gs[0].Lead != "" || len(gs[0].Threads) != 0 || gs[0].Section != core.WorkingSec || !slices.Equal(gs[0].Projects, []string{pWM, pBar}) {
		t.Fatalf("empty owner-led workspace: %+v", gs)
	}

	// 3. Restart keeps 0-thread open workspace and never auto-promotes Lead.
	h.m.StopAll()
	h.e.st.Close()
	h = startHarness(t, h.dir, h.db, time.Minute)
	if got := goalsOf(h); len(got) != 1 || got[0].ID != wsID || got[0].Lead != "" || len(got[0].Threads) != 0 {
		t.Fatalf("after restart (0 threads): %+v", got)
	}

	// 4. Add a member thread on acme-wm; verify static Project Directory in ProjectPrompt.
	rMem := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "projectId": pWM, "text": "implement parser", "title": "WM parser", "goalId": wsID})
	if !rMem.OK {
		t.Fatalf("create member: %+v", rMem)
	}
	mem := rMem.ThreadID
	h.wait(mem, "done", state(core.Done))
	prompt := h.e.ProjectPrompt(mem)
	for _, want := range []string{`Workspace "Protocol v1" spans:`, "acme-wm (" + pWM + "): " + dirWM + " (this thread's folder)", "acme-bar (" + pBar + "): " + dirBar, "workspace {}"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("ProjectPrompt missing %q:\n%s", want, prompt)
		}
	}

	// 5. Start a Lead mid-flight (goalId + asLead: true): seeds first message with live manifest & sends non-waking notice to mem.
	rLead := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "projectId": pWM, "text": "Coordinate protocol v1", "goalId": wsID, "asLead": true})
	if !rLead.OK {
		t.Fatalf("create mid-flight lead: %+v", rLead)
	}
	lead := rLead.ThreadID
	h.wait(lead, "done", state(core.Done))
	if g := goalsOf(h)[0]; g.Lead != lead {
		t.Fatalf("expected lead %s, got %+v", lead, g)
	}
	// Check seeded manifest in lead's first user event.
	evs, err := h.e.Events(lead, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	seeded := false
	for _, ev := range evs {
		if ev.Type == "user" && strings.Contains(string(ev.Data), "WM parser") && strings.Contains(string(ev.Data), "acme-bar") {
			seeded = true
			break
		}
	}
	if !seeded {
		t.Fatalf("mid-flight lead first message not seeded with manifest: %+v", evs)
	}
	// Check mem received non-waking workspace:members notice (still idle, queued in Feed).
	memT, _ := h.e.Thread(mem)
	if !slices.ContainsFunc(memT.Feed.Queue, func(n core.Notice) bool {
		return n.Key == "workspace:members" && n.Urgency == core.Next && strings.Contains(n.What, lead)
	}) {
		t.Fatalf("existing member did not get non-waking lead notice: %+v", memT.Feed.Queue)
	}

	// 6. Post-commit workspace.told: Lead's own thread_new must NOT self-spam Lead.
	leadBefore, _ := h.e.Thread(lead)
	beforeQueue := len(leadBefore.Feed.Queue)
	if txt, isErr := callAs(t, h.e, lead, "thread_new", map[string]any{"cwd": dirBar, "text": "bar consumer", "title": "Bar consumer"}); isErr {
		t.Fatal(txt)
	}
	leadAfter, _ := h.e.Thread(lead)
	if len(leadAfter.Feed.Queue) != beforeQueue {
		t.Fatalf("Lead self-spammed on own thread_new: %+v", leadAfter.Feed.Queue)
	}

	// Owner adding a thread notifies Lead under key "workspace:members" (and failed thread.create emits none).
	rFail := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "text": "x", "goalId": wsID, "projectId": "p_nonexistent"})
	if rFail.OK {
		t.Fatal("expected failed thread.create")
	}
	leadAfterFail, _ := h.e.Thread(lead)
	if len(leadAfterFail.Feed.Queue) != beforeQueue {
		t.Fatalf("failed thread.create emitted premature notice: %+v", leadAfterFail.Feed.Queue)
	}
	rOwnerAdd := h.cmd("thread.create", "", core.Args{"cwd": dirBar, "projectId": pBar, "text": "manual check", "title": "Manual check", "goalId": wsID})
	if !rOwnerAdd.OK {
		t.Fatalf("owner add: %+v", rOwnerAdd)
	}
	// Wait until lead gets the post-commit notice (or processes it).
	eventually(t, "lead notified of owner-added thread", func() bool {
		th, _ := h.e.Thread(lead)
		if slices.ContainsFunc(th.Feed.Queue, func(n core.Notice) bool {
			return n.Key == "workspace:members" && strings.Contains(n.What, "Manual check")
		}) {
			return true
		}
		evs, _ := h.e.Events(lead, 0, 100)
		for _, ev := range evs {
			if strings.Contains(string(ev.Data), "Manual check") {
				return true
			}
		}
		return false
	})
	h.wait(rOwnerAdd.ThreadID, "done", state(core.Done))
	h.wait(lead, "done", state(core.Done))

	// 7. Run card proof linked via workspace tool and synced in goalsMoved.
	if txt, isErr := callAs(t, h.e, lead, "workspace", map[string]any{"points": []any{map[string]any{"text": "Local check passes"}}}); isErr {
		t.Fatal(txt)
	}
	if txt, isErr := callAs(t, h.e, mem, "run_request", map[string]any{"command": "echo ok", "why": "Verify local protocol"}); isErr {
		t.Fatal(txt)
	}
	memT, _ = h.e.Thread(mem)
	runID := memT.Offers[0].ID
	if txt, isErr := callAs(t, h.e, mem, "workspace", map[string]any{"point": "p1", "run": runID}); isErr || !strings.Contains(txt, "Verify local protocol") {
		t.Fatalf("link run: %v %s", isErr, txt)
	}
	if g := goalsOf(h)[0]; g.Points[0].State != core.PointYours {
		t.Fatalf("expected PointYours while awaiting approval, got %s", g.Points[0].State)
	}
	// Simulate passed run and verify goalsMoved persists OkAt.
	now := time.Now()
	h.e.mu.Lock()
	h.e.threads[mem].Runs = append(h.e.threads[mem].Runs, core.ActionRun{On: core.OnThread, Action: runID, Request: true, OK: true, At: now, EndedAt: &now})
	h.e.mu.Unlock()
	h.e.goalsMoved(mem)
	if g := goalsOf(h)[0]; g.Points[0].State != core.PointDone || len(g.Points[0].Runs) != 1 || g.Points[0].Runs[0].OkAt == nil {
		t.Fatalf("expected PointDone with persisted OkAt: %+v", g.Points[0])
	}
	// Simulate failed re-run and verify goalsMoved clears OkAt and re-opens point.
	failAt := now.Add(time.Second)
	h.e.mu.Lock()
	h.e.threads[mem].Runs = append(h.e.threads[mem].Runs, core.ActionRun{On: core.OnThread, Action: runID, Request: true, OK: false, Exit: 1, At: failAt, EndedAt: &failAt})
	h.e.mu.Unlock()
	h.e.goalsMoved(mem)
	if g := goalsOf(h)[0]; g.Points[0].State != core.PointOpen || g.Points[0].Runs[0].OkAt != nil {
		t.Fatalf("expected PointOpen with cleared OkAt after re-run fail: %+v", g.Points[0])
	}

	// 8. thread.settle on Lead NEVER auto-clears Lead.
	if r := h.cmd("thread.settle", lead, nil); !r.OK {
		t.Fatalf("settle lead: %+v", r)
	}
	if g := goalsOf(h)[0]; g.Lead != lead {
		t.Fatalf("thread.settle cleared Lead: %+v", g)
	}

	// 9. project.delete atomically prunes deleted project ID from workspace Projects[] (and persists across restart).
	if r := h.cmd(core.KindProjectDelete, "", core.Args{"id": pBar}); !r.OK {
		t.Fatalf("project.delete: %+v", r)
	}
	if g := goalsOf(h)[0]; !slices.Equal(g.Projects, []string{pWM}) {
		t.Fatalf("projects after delete: %v", g.Projects)
	}
	h.m.StopAll()
	h.e.st.Close()
	again := startHarness(t, h.dir, h.db, time.Minute)
	if g := goalsOf(again)[0]; !slices.Equal(g.Projects, []string{pWM}) || g.Lead != lead {
		t.Fatalf("after restart post-delete: %+v", g)
	}
}
