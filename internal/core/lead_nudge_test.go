package core

import (
	"strings"
	"testing"
	"time"
)

func leadOpen(t *testing.T, g *Goal, th *Thread, o ChangeOpen) *Thread {
	t.Helper()
	o.Kind, o.Branch = KindCode, o.Key
	if o.Title == "" {
		o.Title = o.Key
	}
	nt, _, _, err := ReduceIn(Env{Goal: g}, th, nil, Input{Source: FromAgent, Kind: KindChangeOpen, Args: ChangeOpenArgs{Open: o}}, time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return nt
}

// V0.lead-hands-over: a lead that opens a change is told once how to hand it
// over, and never gets the split nudge on top.
func TestLeadNudgeOnce(t *testing.T) {
	t.Parallel()
	g := &Goal{ID: "goal_1", Title: "Faster start", Lead: "t_lead", Threads: []string{"t_lead", "t_a"}}
	th := leadOpen(t, g, &Thread{ID: "t_lead"}, ChangeOpen{Key: "a", Title: "Fix the cache"})
	ns := splitQueued(th)
	if len(ns) != 1 || th.LeadNudged != g.ID {
		t.Fatalf("queue %+v", th.Feed.Queue)
	}
	for _, w := range []string{`"Faster start"`, `"Fix the cache"`, "mcp__fyr__thread_new", "abandoned", "Unless the owner asked you"} {
		if !strings.Contains(ns[0].What, w) {
			t.Errorf("nudge lacks %q: %s", w, ns[0].What)
		}
	}
	th.Feed.Queue = nil
	for _, k := range []string{"b", "c", "d"} {
		th = leadOpen(t, g, th, ChangeOpen{Key: k})
	}
	if len(splitQueued(th)) != 0 {
		t.Fatalf("told again: %+v", th.Feed.Queue)
	}
}

// V0.lead-hands-over: no word to a worker, to a lead alone, in a finished
// workspace, or for a change that goes on with work the lead already had.
func TestLeadNudgeOnlyTheLeadsNewWork(t *testing.T) {
	t.Parallel()
	two := []string{"t_lead", "t_a"}
	done := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		g  *Goal
		id string
	}{
		"worker":       {&Goal{ID: "g", Lead: "t_lead", Threads: two}, "t_a"},
		"owner-led":    {&Goal{ID: "g", Threads: two}, "t_a"},
		"alone":        {&Goal{ID: "g", Lead: "t_lead", Threads: two[:1]}, "t_lead"},
		"finished":     {&Goal{ID: "g", Lead: "t_lead", Threads: two, FinishedAt: &done}, "t_lead"},
		"no workspace": {nil, "t_lead"},
	} {
		if th := leadOpen(t, c.g, &Thread{ID: c.id}, ChangeOpen{Key: "a"}); len(splitQueued(th)) != 0 || th.LeadNudged != "" {
			t.Errorf("%s: told %+v", name, th.Feed.Queue)
		}
	}
	// The lead had a before the workspace; b builds on it.
	g := &Goal{ID: "g", Lead: "t_lead", Threads: two}
	th := leadOpen(t, nil, &Thread{ID: "t_lead"}, ChangeOpen{Key: "a"})
	if th = leadOpen(t, g, th, ChangeOpen{Key: "b", After: []string{"a"}}); len(splitQueued(th)) != 0 {
		t.Fatalf("a follow-up of open work: %+v", th.Feed.Queue)
	}
	if th = leadOpen(t, g, th, ChangeOpen{Key: "c"}); len(splitQueued(th)) != 1 {
		t.Fatalf("new work: %+v", th.Feed.Queue)
	}
}

// V0.lead-hands-over: every way to become the lead gives the same role, a
// worker hears who leads, and the one who was replaced hears that.
func TestLeadRoleText(t *testing.T) {
	t.Parallel()
	for _, w := range []string{"do not do it", "a small fix too", "Do not change code", "open PRs", "explicitly asks you", "already have open", "one piece of work"} {
		if !strings.Contains(leadRole, w) {
			t.Errorf("the role lacks %q", w)
		}
	}
	g := &Goal{ID: "g", Title: "Faster start", Lead: "t1", Threads: []string{"t1", "t2"}}
	if p := GoalPrompt(g, "t1"); !strings.Contains(p, leadRole) {
		t.Errorf("lead: %s", p)
	}
	if p := GoalPrompt(g, "t2"); strings.Contains(p, leadRole) || !strings.Contains(p, "Its lead is thread t1") {
		t.Errorf("worker: %s", p)
	}
	g.Lead = ""
	if p := GoalPrompt(g, "t2"); strings.Contains(p, "lead") {
		t.Errorf("owner-led: %s", p)
	}
	told := func(lead string) map[string]string {
		_, res, err := ReduceGoal(map[string]*Goal{"g": g}, GoalEnv{}, nil, Input{Source: FromOwner, Kind: KindGoalUpdate, Args: Args{"id": "g", "lead": lead}}, goalNow)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, f := range res.Follow {
			out[f.Thread] = f.Args.(GoalToldArgs).What
		}
		return out
	}
	if m := told("t1"); !strings.Contains(m["t1"], leadRole) || strings.Contains(m["t2"], leadRole) {
		t.Errorf("first lead: %v", m)
	}
	g.Lead = "t1"
	if m := told("t2"); !strings.Contains(m["t2"], leadRole) || !strings.Contains(m["t1"], "does its own work again") {
		t.Errorf("replaced lead: %v", m)
	}
}
