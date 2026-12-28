package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

var goalNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// goalThread is a member with its changes and the attention the inbox gives it.
func goalThread(id string, set func(t *Thread)) *GoalThread {
	t := &Thread{ID: id, Title: "Thread " + id, ActivityAt: goalNow, ProjectID: "p_acme"}
	if set != nil {
		set(t)
	}
	return &GoalThread{T: t, Att: ComputeWith(t, &View{SeenAt: goalNow.Add(time.Hour)}, goalNow, nil)}
}

func goalEnv(ths ...*GoalThread) GoalEnv {
	return GoalEnv{Look: func(id string) *GoalThread {
		for _, th := range ths {
			if th.T.ID == id {
				return th
			}
		}
		return nil
	}}
}

func prChange(id string, phase Phase, st PRState) Change {
	return Change{ID: id, Key: id, Kind: KindCode, Title: id, Phase: phase, PhaseBy: ByObserved, CreatedAt: goalNow.Add(-time.Hour),
		PR: &PR{URL: "https://github.com/acme/api/pull/1", Repo: "acme/api", Number: 1, State: st, Draft: true}}
}

// branchChange is a code change on a local branch with no PR.
func branchChange(id string, phase Phase, by string) Change {
	return Change{ID: id, Key: id, Kind: KindCode, Title: id, Branch: "feat/" + id, Phase: phase, PhaseBy: by, CreatedAt: goalNow.Add(-time.Hour)}
}

func question(t *Thread) {
	t.Decisions = append(t.Decisions, Decision{ID: "d1", Kind: DecisionAsk, CreatedAt: goalNow})
}

// SPEC 3.19: a point's state is worked out from its links, never stored.
func TestPointStates(t *testing.T) {
	landed := prChange("c_a", PhaseLanded, PRMerged)
	open := prChange("c_b", PhaseReview, PROpen)
	tick := goalNow.Add(-2 * time.Hour)
	link := func(ids ...string) (out []GoalLink) {
		for _, id := range ids {
			out = append(out, GoalLink{Thread: "t1", Change: id})
		}
		return
	}
	with := func(run bool, cs ...Change) func(*Thread) {
		return func(t *Thread) { t.Running, t.Changes = run, cs }
	}
	for _, c := range []struct {
		name   string
		point  GoalPoint
		thread func(*Thread)
		want   PointState
	}{
		{"no links", GoalPoint{}, nil, PointOpen},
		{"landed change", GoalPoint{Changes: link("c_a")}, with(false, landed), PointDone},
		{"landed, its thread runs on something else", GoalPoint{Changes: link("c_a")}, with(true, landed), PointDone},
		{"landed, the linked thread still works", GoalPoint{Changes: link("c_a"), Threads: []string{"t1"}}, with(true, landed), PointMoving},
		{"one of two landed", GoalPoint{Changes: link("c_a", "c_b")}, with(false, landed, open), PointOpen},
		{"one of two landed, thread runs", GoalPoint{Changes: link("c_a", "c_b")}, with(true, landed, open), PointMoving},
		{"abandoned change does not hold it", GoalPoint{Changes: link("c_a", "c_x")}, with(false, landed, prChange("c_x", PhaseAbandoned, PRClosed)), PointDone},
		{"only an abandoned change", GoalPoint{Changes: link("c_x")}, with(false, prChange("c_x", PhaseAbandoned, PRClosed)), PointOpen},
		{"reverted change", GoalPoint{Changes: link("c_a", "c_x")}, with(false, landed, prChange("c_x", PhaseReverted, PRMerged)), PointOpen},
		{"agent says it landed", GoalPoint{Changes: link("c_x")}, func(t *Thread) {
			t.Changes = []Change{{ID: "c_x", Kind: KindCode, Phase: PhaseLanded, PhaseBy: ByAgent}}
		}, PointOpen},
		{"linked thread brings its PRs", GoalPoint{Threads: []string{"t1"}}, with(false, landed), PointDone},
		{"linked thread without a PR", GoalPoint{Threads: []string{"t1"}}, nil, PointOpen},
		// a branch with no PR comes too, and counts only once git showed it merged.
		{"linked thread brings its branch", GoalPoint{Threads: []string{"t1"}}, with(false, landed, branchChange("c_l", PhaseLanded, ByObserved)), PointDone},
		{"linked thread's branch not merged yet", GoalPoint{Threads: []string{"t1"}}, with(false, landed, branchChange("c_l", PhaseWorking, ByAgent)), PointOpen},
		{"linked thread's branch the agent says landed", GoalPoint{Threads: []string{"t1"}}, with(false, landed, branchChange("c_l", PhaseLanded, ByAgent)), PointOpen},
		{"linked thread's branch only", GoalPoint{Threads: []string{"t1"}}, with(false, branchChange("c_l", PhaseLanded, ByObserved)), PointDone},
		{"linked thread works", GoalPoint{Threads: []string{"t1"}}, with(true), PointMoving},
		{"linked thread asks", GoalPoint{Threads: []string{"t1"}}, question, PointYours},
		{"change in a thread that asks", GoalPoint{Changes: link("c_b")}, func(t *Thread) { t.Changes = []Change{open}; question(t) }, PointYours},
		{"change of a settled thread", GoalPoint{Changes: link("c_b")}, func(t *Thread) { t.Changes = []Change{open}; t.Settle.At = &tick }, PointOpen},
		{"forgotten change the host saw land", GoalPoint{Changes: []GoalLink{{Thread: "t1", Change: "c_old", LandedAt: &tick}}}, nil, PointDone},
		{"a link taken off", GoalPoint{Changes: []GoalLink{{Thread: "t1", Change: "c_b", Off: true}}, Threads: []string{"t1"}}, with(false, landed, open), PointDone},
		{"change of a thread outside the goal", GoalPoint{Changes: []GoalLink{{Thread: "t9", Change: "c_a"}}}, nil, PointOpen},

		{"check, work not done", GoalPoint{Check: true, Changes: link("c_b")}, with(false, open), PointOpen},
		{"check, work done", GoalPoint{Check: true, Changes: link("c_a")}, with(false, landed), PointYours},
		{"check, ticked", GoalPoint{Check: true, TickedAt: &tick}, nil, PointDone},
		{"check, ticked, then new work", GoalPoint{Check: true, TickedAt: &tick, Changes: link("c_b")}, with(true, open), PointMoving},
		{"check without links, nothing else left", GoalPoint{Check: true}, nil, PointYours},
		{"check without links, a thread works", GoalPoint{Check: true}, with(true), PointOpen},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.point.ID = "p1"
			g := &Goal{ID: "goal_1", Lead: "t1", Threads: []string{"t1"}, Points: []GoalPoint{c.point}}
			got, _ := PointStates(g, goalEnv(goalThread("t1", c.thread)))
			if got[0] != c.want {
				t.Fatalf("got %s, want %s", got[0], c.want)
			}
		})
	}
}

// V0.goal-progress: a point says how much of its work landed, and one that
// nobody works on any more says what keeps it from done.
func TestPointProgress(t *testing.T) {
	landed, open := prChange("c_a", PhaseLanded, PRMerged), prChange("c_b", PhaseReview, PROpen)
	open.Title = "Faster orders"
	claimed := Change{ID: "c_x", Kind: KindCode, Branch: "x", Phase: PhaseLanded, PhaseBy: ByAgent}
	on := []string{"t1"}
	for _, c := range []struct {
		name         string
		point        GoalPoint
		changes      []Change
		run          bool
		landed, work int
		begun        bool
		missing      string
	}{
		{"nothing linked", GoalPoint{}, nil, false, 0, 0, false, ""},
		{"done", GoalPoint{Threads: on}, []Change{landed}, false, 1, 1, true, ""},
		{"one is left", GoalPoint{Threads: on}, []Change{landed, open}, false, 1, 2, true, "Not landed: Faster orders"},
		{"moving says no more", GoalPoint{Threads: on}, []Change{landed, open}, true, 1, 2, true, ""},
		{"by the agent's word", GoalPoint{Threads: on}, []Change{claimed}, false, 0, 1, true, "The agent says it landed, but Fyr has seen no merge"},
		{"a dropped one does not count", GoalPoint{Threads: on}, []Change{landed, prChange("c_d", PhaseAbandoned, PRClosed)}, false, 1, 1, true, ""},
		{"reverted", GoalPoint{Threads: on}, []Change{prChange("c_r", PhaseReverted, PRMerged)}, false, 0, 1, true, "A change behind it was reverted"},
		{"no change at all", GoalPoint{Threads: on}, nil, false, 0, 0, true, "Its work ended, but no merged change is linked to it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.point.ID = "p1"
			g := &Goal{ID: "goal_1", Lead: "t1", Threads: on, Points: []GoalPoint{c.point}}
			env := goalEnv(goalThread("t1", func(t *Thread) { t.Running, t.Changes = c.run, c.changes }))
			p := ViewGoal(g, env).Points[0]
			if p.Landed != c.landed || p.Work != c.work || p.Begun != c.begun || p.Missing != c.missing {
				t.Fatalf("got %d of %d, begun %v, missing %q", p.Landed, p.Work, p.Begun, p.Missing)
			}
		})
	}
}

// V0.goal-progress: the lead hears of a point whose threads are settled
// though nothing Fyr saw landed, not of one a thread may still go on with.
func TestGoalUnprovenPoints(t *testing.T) {
	at := goalNow
	env := func(settled bool) GoalEnv {
		return goalEnv(goalThread("t1", func(t *Thread) { t.SettleAsk = &SettleAsk{Why: "done"} }), goalThread("t2", func(t *Thread) {
			if settled {
				t.Settle.At = &at
			}
		}))
	}
	g := &Goal{ID: "goal_1", Title: "Shop", Lead: "t1", Threads: []string{"t1", "t2"}, Points: []GoalPoint{{ID: "p1", Text: "Orders are fast", Threads: []string{"t2"}}}}
	if got := GoalUnlinked(g, env(false)); got != nil {
		t.Fatalf("told while its thread is open: %v", got)
	}
	if got := GoalUnlinked(g, env(true)); !slices.Equal(got, []string{"p1"}) {
		t.Fatalf("got %v, want [p1]", got)
	}
	res, err := reduceGoalUnlinked(Rec{G: g, GoalEnv: env(true)}, Input{Args: GoalUnlinkedArgs{Goal: g.ID, Points: []string{"p1"}}}, goalNow)
	if err != nil || len(res.Follow) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	if what := res.Follow[0].Args.(GoalToldArgs).What; !strings.Contains(what, "no merged change is linked to it") {
		t.Fatalf("the lead's line: %s", what)
	}
}

// SPEC 3.19: a thread that serves two points brings its PRs to neither, and
// a change linked by name counts only there; a lone check waits for the rest.
func TestPointStatesAcrossPoints(t *testing.T) {
	env := goalEnv(goalThread("t1", func(t *Thread) {
		t.Changes = []Change{prChange("c_a", PhaseLanded, PRMerged), prChange("c_b", PhaseLanded, PRMerged)}
	}))
	g := &Goal{Threads: []string{"t1"}, Points: []GoalPoint{
		{ID: "p1", Threads: []string{"t1"}, Changes: []GoalLink{{Thread: "t1", Change: "c_a"}}},
		{ID: "p2", Threads: []string{"t1"}},
		{ID: "p3", Check: true},
	}}
	got, _ := PointStates(g, env)
	if want := []PointState{PointDone, PointOpen, PointOpen}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	g.Points[1].Threads = nil
	g.Points[1].Changes = []GoalLink{{Thread: "t1", Change: "c_b"}}
	if got, _ = PointStates(g, env); !slices.Equal(got, []PointState{PointDone, PointDone, PointYours}) {
		t.Fatalf("got %v", got)
	}
}

// SPEC 3.19: where the goal's one row sits and what it counts.
func TestViewGoal(t *testing.T) {
	works := goalThread("t1", func(t *Thread) { t.Running = true })
	asks := goalThread("t2", question)
	idle := goalThread("t3", func(t *Thread) { t.Changes = []Change{prChange("c_a", PhaseLanded, PRMerged)} })
	offers := goalThread("t4", func(t *Thread) { t.SettleAsk = &SettleAsk{Why: "merged"} })
	waits := goalThread("t6", nil)
	waits.Att = Attention{State: Waiting, Section: WorkingSec}
	if v := ViewGoal(&Goal{ID: "goal_1", Lead: "t1", Threads: []string{"t1", "t6"}}, goalEnv(works, waits)); v.Moving != 2 || v.Waiting != 1 {
		t.Fatalf("moving %d, of them waiting %d; want 2 and 1", v.Moving, v.Waiting)
	}
	draft := goalThread("t5", func(t *Thread) { t.Changes = []Change{prChange("c_b", PhaseReview, PROpen)} })
	env := goalEnv(works, asks, idle, offers, draft)
	done := []GoalPoint{{ID: "p1", Changes: []GoalLink{{Thread: "t3", Change: "c_a"}}}}
	for _, c := range []struct {
		name    string
		threads []string
		points  []GoalPoint
		sec     Section
		needs   GoalNeeds
		moving  int
		offer   bool
	}{
		{"a member asks", []string{"t1", "t2"}, nil, NeedsYou, GoalNeeds{Answer: 1}, 1, false},
		{"a member moves", []string{"t1", "t3"}, done, WorkingSec, GoalNeeds{}, 1, false},
		{"nothing moves, no points", []string{"t3"}, nil, SeenSec, GoalNeeds{}, 0, false},
		{"all done", []string{"t3"}, done, NeedsYou, GoalNeeds{}, 0, true},
		{"a settle offer does not hold the finish", []string{"t3", "t4"}, done, NeedsYou, GoalNeeds{Settle: 1}, 0, true},
		{"an open PR holds the finish", []string{"t3", "t5"}, done, SeenSec, GoalNeeds{}, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := ViewGoal(&Goal{ID: "goal_1", Lead: c.threads[0], Threads: c.threads, Points: c.points}, env)
			if v.Section != c.sec || v.Needs != c.needs || v.Moving != c.moving || v.Offer != c.offer || v.ProjectID != "p_acme" {
				t.Fatalf("got section %s needs %+v moving %d offer %v project %s", v.Section, v.Needs, v.Moving, v.Offer, v.ProjectID)
			}
		})
	}
}

// goalHost applies Inputs to a set of goals as the engine does.
type goalHost struct {
	t   *testing.T
	gs  map[string]*Goal
	env GoalEnv
}

func (h *goalHost) send(src Source, kind string, args any) (Result, error) {
	fresh := &Goal{ID: "goal_" + string(rune('a'+len(h.gs)))}
	wrote, res, err := ReduceGoal(h.gs, h.env, fresh, Input{Source: src, Kind: kind, Args: args}, goalNow)
	if err != nil {
		return res, err
	}
	for id, g := range wrote {
		if g == nil {
			delete(h.gs, id)
		} else {
			h.gs[id] = g
		}
	}
	return res, nil
}

func (h *goalHost) ok(src Source, kind string, args any) Result {
	h.t.Helper()
	res, err := h.send(src, kind, args)
	if err != nil {
		h.t.Fatalf("%s: %v", kind, err)
	}
	return res
}

func (h *goalHost) refused(src Source, kind string, args any, why string) {
	h.t.Helper()
	var r *Rejection
	if _, err := h.send(src, kind, args); !errors.As(err, &r) || !strings.Contains(r.Reason, why) {
		h.t.Fatalf("%s: got %v, want a refusal with %q", kind, err, why)
	}
}

func points(ps ...map[string]any) Args {
	out := []any{}
	for _, p := range ps {
		out = append(out, p)
	}
	return Args{"id": "goal_a", "points": out}
}

func newGoalHost(t *testing.T) *goalHost {
	h := &goalHost{t: t, gs: map[string]*Goal{}, env: goalEnv(goalThread("t1", func(t *Thread) {
		t.Changes = []Change{prChange("c_a", PhaseLanded, PRMerged)}
	}), goalThread("t2", nil), goalThread("t3", nil))}
	h.ok(FromOwner, KindGoalCreate, Args{"title": "Faster start", "lead": "t1", "threads": []any{"t2"}})
	return h
}

// SPEC 3.19, 5.2: the owner's words win over an agent's, and an agent can
// never tick a point or get past one the owner judges.
func TestGoalRights(t *testing.T) {
	h := newGoalHost(t)
	g := func() *Goal { return h.gs["goal_a"] }
	h.ok(FromAgent, KindGoalPoints, points(map[string]any{"text": "Starts in 1 s"}, map[string]any{"text": "Feels fast", "check": true}))
	h.ok(FromAgent, KindGoalPoints, points(map[string]any{"text": "starts in 1 s"})) // a retry
	if len(g().Points) != 2 || g().Points[0].ID != "p1" || g().Points[1].ID != "p2" {
		t.Fatalf("points %+v", g().Points)
	}
	h.ok(FromAgent, KindGoalPoints, points(map[string]any{"id": "p1", "text": "Starts in 2 s"}))
	h.ok(FromOwner, KindGoalPoints, points(map[string]any{"id": "p1", "text": "Starts in 1 s"}))
	h.refused(FromAgent, KindGoalPoints, points(map[string]any{"id": "p1", "text": "Starts in 3 s"}), "the owner wrote")
	h.refused(FromAgent, KindGoalPoints, points(map[string]any{"id": "p1", "remove": true}), "the owner wrote")
	h.refused(FromAgent, KindGoalPoints, points(map[string]any{"id": "p2", "check": false}), "the owner's to judge")
	h.refused(FromAgent, KindGoalPoints, points(map[string]any{"id": "p2", "remove": true}), "the owner's to judge")
	h.refused(FromAgent, KindGoalTick, Args{"id": "goal_a", "point": "p2", "on": true}, "cannot send")
	h.refused(FromAgent, KindGoalFinish, Args{"id": "goal_a"}, "cannot send")
	h.refused(FromAgent, KindGoalUpdate, Args{"id": "goal_a", "title": "Other"}, "the owner named")
	h.refused(FromOwner, KindGoalTick, Args{"id": "goal_a", "point": "p1", "on": true}, "works this point out")

	// New work on a ticked check opens it again; a removed point keeps its
	// links for the undo and an agent cannot write it again.
	h.ok(FromOwner, KindGoalTick, Args{"id": "goal_a", "point": "p2", "on": true})
	h.refused(FromAgent, KindGoalPoints, points(map[string]any{"id": "p2", "text": "Is fast"}), "the owner's to judge")
	h.ok(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p2", "thread": "t1", "change": "acme/api#1"})
	if p := g().Point("p2"); p.TickedAt != nil || len(p.Changes) != 1 || p.Changes[0].Change != "c_a" {
		t.Fatalf("p2 %+v", p)
	}
	h.ok(FromOwner, KindGoalPoints, points(map[string]any{"id": "p2", "remove": true}))
	h.refused(FromAgent, KindGoalPoints, points(map[string]any{"text": "feels fast"}), "was removed")
	h.ok(FromAgent, KindGoalPoints, points(map[string]any{"text": "Says why it waits"}))
	h.ok(FromOwner, KindGoalPoints, points(map[string]any{"id": "p2", "restore": true}))
	if ids := []string{g().Points[0].ID, g().Points[1].ID, g().Points[2].ID}; !slices.Equal(ids, []string{"p1", "p2", "p3"}) || len(g().Points[1].Changes) != 1 {
		t.Fatalf("points %+v", g().Points)
	}
	// Only the owner takes a link away, and then it stays away.
	h.refused(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p2", "thread": "t1", "change": "c_a", "off": true}, "only the owner")
	h.ok(FromOwner, KindGoalLink, Args{"id": "goal_a", "point": "p2", "thread": "t1", "change": "c_a", "off": true})
	h.refused(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p2", "thread": "t1", "change": "c_a"}, "took this change off")
	h.refused(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p2", "thread": "t3"}, "not in this goal")
}

// SPEC 3.19, V0.workspace-core: a thread is in at most one open workspace,
// moving or removing the Lead clears Lead to "" (never auto-promotes), moving
// the last thread out succeeds cleanly, and deleting a workspace touches no thread.
func TestGoalThreads(t *testing.T) {
	h := newGoalHost(t)
	res := h.ok(FromOwner, KindGoalCreate, Args{"title": "Calm inbox", "lead": "t3", "threads": []any{"t1"}})
	if len(res.Follow) != 2 || !res.Follow[0].Args.(GoalToldArgs).Wake || res.Follow[1].Args.(GoalToldArgs).Wake {
		t.Fatalf("follow %+v", res.Follow)
	}
	// t1 was lead of goal_a; leaving goal_a clears Lead to "" without promoting t2.
	if a := h.gs["goal_a"]; !slices.Equal(a.Threads, []string{"t2"}) || a.Lead != "" {
		t.Fatalf("the goal it left: %+v", a)
	}
	if GoalOf(h.gs, "t1").ID != "goal_b" {
		t.Fatal("t1 is not in the new goal")
	}
	// Moving the last thread (t2) out of goal_a succeeds cleanly, leaving goal_a open with 0 threads.
	h.ok(FromOwner, KindGoalThreads, Args{"id": "goal_b", "add": []any{"t2"}})
	if a := h.gs["goal_a"]; len(a.Threads) != 0 || a.Lead != "" {
		t.Fatalf("goal_a after last thread left: %+v", a)
	}
	// Removing Lead (t3) from goal_b succeeds and clears Lead to "" (never auto-promotes).
	h.ok(FromOwner, KindGoalThreads, Args{"id": "goal_b", "remove": []any{"t3"}})
	if b := h.gs["goal_b"]; b.Lead != "" || GoalOf(h.gs, "t3") != nil {
		t.Fatalf("goal_b after removing lead: %+v", b)
	}
	h.ok(FromOwner, KindGoalUpdate, Args{"id": "goal_b", "lead": "t1"})
	if h.gs["goal_b"].Lead != "t1" {
		t.Fatalf("expected t1 lead: %+v", h.gs["goal_b"])
	}
	h.ok(FromOwner, KindGoalFinish, Args{"id": "goal_b"})
	if GoalOf(h.gs, "t1") != nil {
		t.Fatal("a finished goal groups nothing")
	}
	h.ok(FromOwner, KindGoalThreads, Args{"id": "goal_a", "add": []any{"t1", "t2"}})
	// Reopening goal_b when all its threads moved elsewhere succeeds with 0 threads and Lead == "".
	h.ok(FromOwner, KindGoalReopen, Args{"id": "goal_b"})
	if b := h.gs["goal_b"]; b.FinishedAt != nil || len(b.Threads) != 0 || b.Lead != "" {
		t.Fatalf("reopened goal_b: %+v", b)
	}
	if res := h.ok(FromOwner, KindGoalDelete, Args{"id": "goal_a"}); h.gs["goal_a"] != nil || len(res.Follow) != 0 {
		t.Fatal("delete")
	}
}

// SPEC 3.19: Not yet holds until something changed, and the host keeps a
// landing the thread will forget.
func TestGoalNotYetAndLandings(t *testing.T) {
	h := newGoalHost(t)
	h.ok(FromOwner, KindGoalPoints, points(map[string]any{"text": "Starts in 1 s"}))
	h.ok(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1"})
	offer := func() bool { return ViewGoal(h.gs["goal_a"], h.env).Offer }
	if !offer() {
		t.Fatal("not offered")
	}
	h.ok(FromOwner, KindGoalNotYet, Args{"id": "goal_a"})
	if offer() {
		t.Fatal("offered again with nothing changed")
	}
	land := GoalLandings(h.gs["goal_a"], h.env, goalNow)
	if len(land["p1"]) != 1 {
		t.Fatalf("landings %+v", land)
	}
	h.ok(Observer(ObsHost), KindGoalLanded, GoalLandedArgs{Goal: "goal_a", Landed: land})
	if offer() || GoalLandings(h.gs["goal_a"], h.env, goalNow) != nil {
		t.Fatal("writing the landing down counted as a change")
	}
	t1 := h.env.Look("t1")
	t1.T.Changes = nil
	if v := ViewGoal(h.gs["goal_a"], h.env); v.Done != 1 {
		t.Fatal("the point lost its landing")
	}
	t1.T.ActivityAt = goalNow.Add(time.Minute)
	if !offer() {
		t.Fatal("not offered again after something changed")
	}
}

// SPEC 3.19, when the goal's work looks finished,
// the lead is told once which points no fact can close.
func TestGoalUnlinkedPoints(t *testing.T) {
	h := newGoalHost(t)
	g := func() *Goal { return h.gs["goal_a"] }
	if !strings.Contains(leadText, "merge") || !strings.Contains(leadText, "check") {
		t.Fatalf("leadText does not say how a point closes: %s", leadText)
	}
	h.ok(FromAgent, KindGoalPoints, points(
		map[string]any{"text": "Starts in 1 s"},
		map[string]any{"text": "Ongoing fixes land"},
		map[string]any{"text": "Feels fast", "check": true}))
	if got := GoalUnlinked(g(), h.env); got != nil {
		t.Fatalf("told before any work is done: %v", got)
	}
	h.ok(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1"})
	got := GoalUnlinked(g(), h.env)
	if !slices.Equal(got, []string{"p2"}) {
		t.Fatalf("unlinked %v, want [p2]: p1 is done, p3 is a check", got)
	}
	res := h.ok(Observer(ObsHost), KindGoalUnlinked, GoalUnlinkedArgs{Goal: "goal_a", Points: got})
	if len(res.Follow) != 1 || res.Follow[0].Thread != "t1" {
		t.Fatalf("follow %+v", res.Follow)
	}
	what := res.Follow[0].Args.(GoalToldArgs).What
	for _, w := range []string{"p2", "Ongoing fixes land", "workspace {point, change}", "workspace {point, run}", "check"} {
		if !strings.Contains(what, w) {
			t.Fatalf("the lead's line lacks %q: %s", w, what)
		}
	}
	if GoalUnlinked(g(), h.env) != nil {
		t.Fatal("told twice")
	}
	if res := h.ok(Observer(ObsHost), KindGoalUnlinked, GoalUnlinkedArgs{Goal: "goal_a", Points: got}); len(res.Follow) != 0 {
		t.Fatal("a second goal.unlinked told again")
	}
}

// the lead asking to settle is the end of the work
// even while another point still waits.
func TestGoalUnlinkedOnTheLeadsSettle(t *testing.T) {
	h := newGoalHost(t)
	h.ok(FromAgent, KindGoalPoints, points(map[string]any{"text": "Audited"}, map[string]any{"text": "Starts in 1 s"}))
	h.ok(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p2", "thread": "t2"})
	if got := GoalUnlinked(h.gs["goal_a"], h.env); got != nil {
		t.Fatalf("told while p2 is open: %v", got)
	}
	h.env.Look("t1").T.SettleAsk = &SettleAsk{At: goalNow, Why: "done"}
	if got := GoalUnlinked(h.gs["goal_a"], h.env); !slices.Equal(got, []string{"p1"}) {
		t.Fatalf("unlinked %v, want [p1]", got)
	}
}

// V0.workspace-core: owner-led & empty-thread workspaces, optional Lead
// promotion/demotion, project list updates, project.delete pruning, and
// 0-point/0-thread ViewGoal invariants.
func TestWorkspaceCoreInvariants(t *testing.T) {
	projects := map[string]*Project{
		"p_wm":  {ID: "p_wm", Name: "acme-wm", Folder: "/srv/acme/acme-wm"},
		"p_bar": {ID: "p_bar", Name: "acme-bar", Folder: "/srv/acme/acme-bar"},
	}
	env := goalEnv(goalThread("t1", func(t *Thread) { t.ProjectID = "p_wm" }), goalThread("t2", func(t *Thread) { t.ProjectID = "p_bar" }))
	env.Projects = projects
	h := &goalHost{t: t, gs: map[string]*Goal{}, env: env}

	// Owner-led, 0-thread, multi-project workspace.
	h.ok(FromOwner, KindGoalCreate, Args{"title": "Protocol v1", "projects": []any{"p_wm", "p_bar"}, "stackId": "stk_1"})
	g := h.gs["goal_a"]
	if g.Lead != "" || len(g.Threads) != 0 || !slices.Equal(g.Projects, []string{"p_wm", "p_bar"}) || g.StackID != "stk_1" {
		t.Fatalf("created workspace: %+v", g)
	}
	// Empty open workspace sits in WorkingSec (never SeenSec/Finished) and never offers Finish.
	v := ViewGoal(g, env)
	if v.Section != WorkingSec || v.Ready || v.Offer || v.ProjectID != "p_wm" {
		t.Fatalf("empty open workspace view: section=%s ready=%v offer=%v project=%s", v.Section, v.Ready, v.Offer, v.ProjectID)
	}
	if GoalUnlinked(g, env) != nil {
		t.Fatal("0-point workspace must skip GoalUnlinked")
	}
	// Unknown project rejected.
	h.refused(FromOwner, KindGoalUpdate, Args{"id": "goal_a", "projects": []any{"p_missing"}}, "no project")
	h.refused(FromAgent, KindGoalUpdate, Args{"id": "goal_a", "projects": []any{"p_bar"}}, "only the owner")
	h.ok(FromOwner, KindGoalUpdate, Args{"id": "goal_a", "projects": []any{"p_bar", "p_wm"}})
	if !slices.Equal(h.gs["goal_a"].Projects, []string{"p_bar", "p_wm"}) {
		t.Fatalf("projects order: %v", h.gs["goal_a"].Projects)
	}

	// Add two threads, then explicitly promote t1 from owner-led: seeds t1 with manifest and notifies t2.
	h.ok(FromOwner, KindGoalThreads, Args{"id": "goal_a", "add": []any{"t1", "t2"}})
	if h.gs["goal_a"].Lead != "" {
		t.Fatal("adding threads must never auto-promote Lead")
	}
	res := h.ok(FromOwner, KindGoalUpdate, Args{"id": "goal_a", "lead": "t1"})
	if h.gs["goal_a"].Lead != "t1" {
		t.Fatalf("expected t1 lead: %+v", h.gs["goal_a"])
	}
	if len(res.Follow) != 2 {
		t.Fatalf("expected lead manifest + member notice, got %+v", res.Follow)
	}
	leadMsg := res.Follow[0].Args.(GoalToldArgs)
	if res.Follow[0].Thread != "t1" || leadMsg.Wake || leadMsg.Key != "workspace:members" || !strings.Contains(leadMsg.What, "acme-wm") {
		t.Fatalf("lead promote notice: %+v", res.Follow[0])
	}
	memMsg := res.Follow[1].Args.(GoalToldArgs)
	if res.Follow[1].Thread != "t2" || memMsg.Wake || memMsg.Key != "workspace:members" {
		t.Fatalf("member notice: %+v", res.Follow[1])
	}

	// Explicit demotion via lead: "" and clearLead: true.
	h.ok(FromOwner, KindGoalUpdate, Args{"id": "goal_a", "lead": ""})
	if h.gs["goal_a"].Lead != "" {
		t.Fatalf("expected lead cleared: %+v", h.gs["goal_a"])
	}
	h.ok(FromOwner, KindGoalUpdate, Args{"id": "goal_a", "lead": "t2"})
	h.ok(FromOwner, KindGoalUpdate, Args{"id": "goal_a", "clearLead": true})
	if h.gs["goal_a"].Lead != "" {
		t.Fatalf("expected clearLead to demote: %+v", h.gs["goal_a"])
	}

	// Reopen never auto-promotes Threads[0] when Lead is missing.
	h.ok(FromOwner, KindGoalUpdate, Args{"id": "goal_a", "lead": "t1"})
	h.ok(FromOwner, KindGoalFinish, Args{"id": "goal_a"})
	h.ok(FromOwner, KindGoalCreate, Args{"title": "Other", "lead": "t1"})
	h.ok(FromOwner, KindGoalReopen, Args{"id": "goal_a"})
	if g := h.gs["goal_a"]; !slices.Equal(g.Threads, []string{"t2"}) || g.Lead != "" {
		t.Fatalf("reopen must not promote t2: %+v", g)
	}

	// PruneGoalProject removes deleted project ID cleanly.
	pruned := PruneGoalProject(h.gs, "p_bar", goalNow.Add(time.Minute))
	if got := pruned["goal_a"]; got == nil || !slices.Equal(got.Projects, []string{"p_wm"}) {
		t.Fatalf("pruned: %+v", pruned)
	}
}

// V0.workspace-core: observed non-PR point proofs via owner-approved Run cards
// (GoalRunLink): awaiting -> PointYours, running -> PointMoving, pass -> PointDone,
// re-run fail clears OkAt and re-opens, replacement supersedes failed, non-Request rejected.
func TestGoalRunLinkProofs(t *testing.T) {
	run1Spec := ActionSpec{ID: "run-1", On: OnThread, Label: "Run", Run: RunScript, Request: true, Command: "make deploy", Why: "Deploy to host-a"}
	run2Spec := ActionSpec{ID: "run-2", On: OnThread, Label: "Run", Run: RunScript, Request: true, Command: "make deploy-v2", Why: "Deploy fixed build"}
	chipSpec := ActionSpec{ID: "chip-1", On: OnThread, Label: "Next", Run: RunAgent, Request: false, Prompt: "continue"}
	t1 := goalThread("t1", func(th *Thread) {
		th.Offers = []ActionSpec{run1Spec, chipSpec}
	})
	recompute := func() {
		t1.Att = ComputeWith(t1.T, &View{SeenAt: goalNow.Add(time.Hour)}, goalNow, nil)
	}
	env := goalEnv(t1)
	h := &goalHost{t: t, gs: map[string]*Goal{}, env: env}
	h.ok(FromOwner, KindGoalCreate, Args{"title": "Local deploy", "lead": "t1"})
	h.ok(FromAgent, KindGoalPoints, points(map[string]any{"text": "Deployed on host-a"}))

	// Anti-gaming: non-Request offer and nonexistent action are refused; both change and run refused.
	h.refused(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1", "run": "chip-1"}, "not an owner-approved Run card")
	h.refused(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1", "run": "run-99"}, "no Run card")
	h.refused(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1", "change": "c1", "run": "run-1"}, "not both")

	// Link run-1 while awaiting owner approval -> PointYours.
	h.ok(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1", "run": "run-1"})
	if st, _ := PointStates(h.gs["goal_a"], env); st[0] != PointYours {
		t.Fatalf("awaiting approval: got %s, want yours", st[0])
	}

	// Owner presses Run (running) -> PointMoving.
	t1.T.Runs = []ActionRun{{On: OnThread, Action: "run-1", Request: true, Running: true, At: goalNow}}
	recompute()
	if st, _ := PointStates(h.gs["goal_a"], env); st[0] != PointMoving {
		t.Fatalf("running: got %s, want moving", st[0])
	}

	// Run succeeds -> PointDone; GoalRunUpdates persists OkAt.
	endOK := goalNow.Add(time.Minute)
	t1.T.Runs[0].Running, t1.T.Runs[0].OK, t1.T.Runs[0].EndedAt = false, true, &endOK
	recompute()
	if st, _ := PointStates(h.gs["goal_a"], env); st[0] != PointDone {
		t.Fatalf("passed: got %s, want done", st[0])
	}
	ups := GoalRunUpdates(h.gs["goal_a"], env, endOK)
	if len(ups["p1"]) != 1 || ups["p1"][0].OkAt == nil {
		t.Fatalf("GoalRunUpdates pass: %+v", ups)
	}
	h.ok(Observer(ObsHost), KindGoalLanded, GoalLandedArgs{Goal: "goal_a", Runs: ups})

	// Cold/trimmed fallback (Runs trimmed, Offers gone): stays PointDone via OkAt.
	savedRuns, savedOffers := t1.T.Runs, t1.T.Offers
	t1.T.Runs, t1.T.Offers = nil, nil
	recompute()
	if st, _ := PointStates(h.gs["goal_a"], env); st[0] != PointDone {
		t.Fatalf("cold fallback: got %s, want done", st[0])
	}
	t1.T.Runs, t1.T.Offers = savedRuns, savedOffers

	// Re-run fails: live check beats OkAt, point re-opens, and GoalRunUpdates clears OkAt.
	endFail := goalNow.Add(2 * time.Minute)
	t1.T.Runs = append(t1.T.Runs, ActionRun{On: OnThread, Action: "run-1", Request: true, Running: false, OK: false, Exit: 1, At: endFail, EndedAt: &endFail})
	recompute()
	v := ViewGoal(h.gs["goal_a"], env)
	if v.Points[0].State != PointOpen || !strings.Contains(v.Points[0].Missing, "Deploy to host-a") {
		t.Fatalf("re-run fail: state=%s missing=%q", v.Points[0].State, v.Points[0].Missing)
	}
	ups = GoalRunUpdates(h.gs["goal_a"], env, endFail)
	if len(ups["p1"]) != 1 || ups["p1"][0].OkAt != nil {
		t.Fatalf("GoalRunUpdates fail clear: %+v", ups)
	}
	h.ok(Observer(ObsHost), KindGoalLanded, GoalLandedArgs{Goal: "goal_a", Runs: ups})
	if h.gs["goal_a"].Points[0].Runs[0].OkAt != nil {
		t.Fatal("OkAt was not cleared")
	}

	// Replacement Run card (run-2) linked by same thread on same point supersedes failed run-1 cleanly.
	t1.T.Offers = append(t1.T.Offers, run2Spec)
	recompute()
	h.ok(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1", "run": "run-2"})
	if rs := h.gs["goal_a"].Points[0].Runs; len(rs) != 1 || rs[0].Action != "run-2" {
		t.Fatalf("expected failed run-1 superseded by run-2, got %+v", rs)
	}
	if st, _ := PointStates(h.gs["goal_a"], env); st[0] != PointYours {
		t.Fatalf("run-2 awaiting approval: got %s, want yours", st[0])
	}
	endOK2 := goalNow.Add(3 * time.Minute)
	t1.T.Runs = append(t1.T.Runs, ActionRun{On: OnThread, Action: "run-2", Request: true, OK: true, At: endOK2, EndedAt: &endOK2})
	recompute()
	if st, _ := PointStates(h.gs["goal_a"], env); st[0] != PointDone {
		t.Fatalf("run-2 passed: got %s, want done", st[0])
	}

	// Owner-only off and agent cannot re-link an owner-removed run.
	h.refused(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1", "run": "run-2", "off": true}, "only the owner")
	h.ok(FromOwner, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1", "run": "run-2", "off": true})
	h.refused(FromAgent, KindGoalLink, Args{"id": "goal_a", "point": "p1", "thread": "t1", "run": "run-2"}, "took this run off")
}

// V0.workspace-core: multi-project quiet hours (all projects + open members must
// be quiet) and priority (max across Projects).
func TestGoalQuietAndPriority(t *testing.T) {
	u1 := goalNow.Add(2 * time.Hour)
	u2 := goalNow.Add(1 * time.Hour)
	quietMap := map[string]time.Time{"p_wm": u1, "p_bar": u2}
	projectQuiet := func(pid string) (time.Time, bool) {
		u, ok := quietMap[pid]
		return u, ok
	}
	g := &Goal{Projects: []string{"p_wm", "p_bar"}, Threads: []string{"t1", "t2"}}
	settledAt := goalNow
	env := goalEnv(
		goalThread("t1", func(th *Thread) { th.ProjectID = "p_wm" }),
		goalThread("t2", func(th *Thread) { th.ProjectID = "p_active"; th.Settle.At = &settledAt }),
	)
	// Both projects quiet, open thread t1 in p_wm, settled thread t2 ignored -> quiet until earliest (u2).
	if until, ok := GoalQuietUntil(g, env, projectQuiet); !ok || !until.Equal(u2) {
		t.Fatalf("both quiet: got (%v, %v), want (%v, true)", until, ok, u2)
	}
	// If open thread is in an active project -> not quiet.
	env.Look("t2").T.Settle.At = nil
	if _, ok := GoalQuietUntil(g, env, projectQuiet); ok {
		t.Fatal("open member in non-quiet project must make workspace non-quiet")
	}
	// If one workspace project is not quiet -> not quiet.
	delete(quietMap, "p_bar")
	env.Look("t2").T.Settle.At = &settledAt
	if _, ok := GoalQuietUntil(g, env, projectQuiet); ok {
		t.Fatal("one non-quiet workspace project must make workspace non-quiet")
	}
	// Empty projects + no open threads -> not quiet.
	if _, ok := GoalQuietUntil(&Goal{}, env, projectQuiet); ok {
		t.Fatal("empty workspace must not be quiet")
	}

	// Priority: max across g.Projects (high > normal > low).
	prio := map[string]ResolvedProject{
		"p_low":    {Priority: PriorityLow},
		"p_normal": {Priority: ""},
		"p_high":   {Priority: PriorityHigh},
	}
	res := func(pid string) ResolvedProject { return prio[pid] }
	if got := GoalPriority(&Goal{Projects: []string{"p_low"}}, res); got != PriorityLow {
		t.Fatalf("low: %q", got)
	}
	if got := GoalPriority(&Goal{Projects: []string{"p_low", "p_normal"}}, res); got != "" {
		t.Fatalf("low+normal: %q", got)
	}
	if got := GoalPriority(&Goal{Projects: []string{"p_low", "p_high", "p_normal"}}, res); got != PriorityHigh {
		t.Fatalf("low+high+normal: %q", got)
	}
	if got := GoalPriority(&Goal{}, res); got != "" {
		t.Fatalf("empty: %q", got)
	}
}

// V0.workspace-core: static Project Directory prompt and live WorkspaceText manifest.
func TestWorkspaceDirectoryAndManifest(t *testing.T) {
	projects := map[string]*Project{
		"p_wm":  {ID: "p_wm", Name: "acme-wm", Folder: "/srv/acme/acme-wm"},
		"p_bar": {ID: "p_bar", Name: "acme-bar", Folder: "/srv/acme/acme-bar"},
	}
	ch := prChange("c_1", PhaseReview, PROpen)
	ch.Branch = "feat/proto"
	ch.Workspace = &Workspace{Repo: "github.com/acme/acme-wm", Path: "/srv/acme/acme-wm/.claude/worktrees/proto", Branch: "feat/proto", Head: "abcdef1234567890"}
	ch.Revisions = []Revision{{ID: "abcdef1234567890", Summary: "2 commits ahead of main"}}
	ch.Conditions = []Condition{
		{Type: CondClean, Status: CondPending, Reason: "1 file changed, not committed"},
		{Type: CondChecks, Status: CondOK},
	}
	t1 := goalThread("t1", func(th *Thread) {
		th.ProjectID = "p_wm"
		th.Title = "WM frame parser"
		th.Changes = []Change{ch}
		th.Offers = []ActionSpec{{ID: "run-1", On: OnThread, Request: true, Command: "make test-local", Why: "Run local smoke test"}}
	})
	g := &Goal{
		ID:       "goal_ws1",
		Title:    "Protocol v1",
		Projects: []string{"p_wm", "p_bar"},
		Threads:  []string{"t1"},
		Points:   []GoalPoint{{ID: "p1", Text: "Smoke test green", Runs: []GoalRunLink{{Thread: "t1", Action: "run-1", LinkedAt: goalNow}}}},
	}
	dir := WorkspaceDirectoryPrompt(g, "p_wm", projects)
	for _, want := range []string{`Workspace "Protocol v1" spans:`, "acme-wm (p_wm): /srv/acme/acme-wm (this thread's folder)", "acme-bar (p_bar): /srv/acme/acme-bar", "workspace {}", "project_learn", "thread_new"} {
		if !strings.Contains(dir, want) {
			t.Fatalf("directory prompt missing %q:\n%s", want, dir)
		}
	}
	env := goalEnv(t1)
	env.Projects = projects
	manifest := WorkspaceText(g, "t1", env)
	for _, want := range []string{
		`workspace "Protocol v1"`, "owner-led",
		"acme-wm (p_wm): /srv/acme/acme-wm", "acme-bar (p_bar): /srv/acme/acme-bar",
		"t1", "WM frame parser", "[project acme-wm]",
		"t1/c_1", "project=acme-wm", "repo=github.com/acme/acme-wm", "branch=feat/proto",
		"worktree=/srv/acme/acme-wm/.claude/worktrees/proto", "head=abcdef123456",
		"ahead=2 commits ahead of main", "dirty=1 file changed, not committed",
		"phase=review", "pr=https://github.com/acme/api/pull/1", "checks=ok",
		`why="Run local smoke test"`, `cmd="make test-local"`,
	} {
		if !strings.Contains(manifest, want) {
			t.Fatalf("manifest missing %q:\n%s", want, manifest)
		}
	}
}
