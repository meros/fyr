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

// SPEC 3.19: a thread is in at most one goal, and deleting one touches no
// thread.
func TestGoalThreads(t *testing.T) {
	h := newGoalHost(t)
	res := h.ok(FromOwner, KindGoalCreate, Args{"title": "Calm inbox", "lead": "t3", "threads": []any{"t1"}})
	if len(res.Follow) != 2 || !res.Follow[0].Args.(GoalToldArgs).Wake || res.Follow[1].Args.(GoalToldArgs).Wake {
		t.Fatalf("follow %+v", res.Follow)
	}
	if a := h.gs["goal_a"]; !slices.Equal(a.Threads, []string{"t2"}) || a.Lead != "t2" {
		t.Fatalf("the goal it left: %+v", a)
	}
	if GoalOf(h.gs, "t1").ID != "goal_b" {
		t.Fatal("t1 is not in the new goal")
	}
	h.refused(FromOwner, KindGoalThreads, Args{"id": "goal_b", "add": []any{"t2"}}, "without a thread")
	h.refused(FromOwner, KindGoalThreads, Args{"id": "goal_b", "remove": []any{"t3"}}, "leads the goal")
	h.ok(FromOwner, KindGoalUpdate, Args{"id": "goal_b", "lead": "t1"})
	h.ok(FromOwner, KindGoalThreads, Args{"id": "goal_b", "remove": []any{"t3"}})
	if GoalOf(h.gs, "t3") != nil {
		t.Fatal("t3 is still in a goal")
	}
	h.ok(FromOwner, KindGoalFinish, Args{"id": "goal_b"})
	if GoalOf(h.gs, "t1") != nil {
		t.Fatal("a finished goal groups nothing")
	}
	h.ok(FromOwner, KindGoalThreads, Args{"id": "goal_a", "add": []any{"t1"}})
	h.refused(FromOwner, KindGoalReopen, Args{"id": "goal_b"}, "in other goals") // its only thread moved on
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
	for _, w := range []string{"p2", "Ongoing fixes land", "goal {point, change}", "check"} {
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
