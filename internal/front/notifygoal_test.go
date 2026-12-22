package front

import (
	"slices"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

func holdGoal(f *Front, still string, hold bool) {
	g := core.GoalView{Goal: core.Goal{ID: "goal_1", Title: "Fast start", Lead: "t1", Threads: []string{"t1", "t2"}}, Still: still}
	if hold {
		at := time.Now().Add(-time.Minute)
		g.Rules.Hold = &at
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	l := f.all()[0]
	was := l.goals
	l.goals = goalsOf([]core.GoalView{g})
	f.goalsLocked(l, was)
}

func (f *Front) testThread(id string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.all()[0].raw[id].m()
}

// V0.goal-rules: a held goal's threads send no push; other threads do, and
// the goal's own push goes once, when it comes to stand still.
func TestHeldGoalPushesOnlyWhenItStandsStill(t *testing.T) {
	t.Parallel()
	p := &fakePush{}
	f := heldFront(t, heldKV{}, p)
	f.opt.NotifyDelay = 10 * time.Millisecond
	for _, id := range []string{"t1", "t2", "t3"} {
		setThread(f, id, "asking", time.Time{})
	}
	holdGoal(f, "", true)
	f.notes.send("a", "", f.testThread("t1"))
	f.notes.send("a", "", f.testThread("t3"))
	if got := p.take(); len(got) != 1 || got[0].ThreadID != "t3" {
		t.Fatalf("held: %+v", got)
	}
	holdGoal(f, "t2", true)
	eventually(t, "the goal's push", func() bool { return len(p.payloads()) > 0 })
	if got := p.take(); len(got) != 1 || got[0].ThreadID != "t2" || got[0].Title != "Fast start" {
		t.Fatalf("still: %+v", got)
	}
	holdGoal(f, "t2", true) // still still: said once
	holdGoal(f, "t2", false)
	holdGoal(f, "t2", true) // turned on while it stood still: it already waited
	time.Sleep(50 * time.Millisecond)
	if got := p.take(); len(got) != 0 {
		t.Fatalf("said again: %+v", got)
	}
	// Off: threads push as always.
	holdGoal(f, "", false)
	f.notes.send("a", "", f.testThread("t1"))
	if got := p.take(); len(got) != 1 {
		t.Fatalf("off: %+v", got)
	}
}

// V0.goal-rules: a failed production deploy always pushes, once, also when
// the thread's state does not move; a failed deploy elsewhere does not.
func TestHeldGoalPushesAFailedProductionDeploy(t *testing.T) {
	t.Parallel()
	p := &fakePush{}
	f := heldFront(t, heldKV{}, p)
	holdGoal(f, "", true)
	two := func(a, b string) map[string]any {
		var cs []any
		for id, st := range map[string]string{"c": a, "d": b} {
			cs = append(cs, map[string]any{"id": id, "kind": "code", "phase": "landed", "done": map[string]any{"at": time.Now(), "reason": "merged"},
				"conditions": []any{map[string]any{"type": "deploy", "status": st, "source": "observed"}}})
		}
		return map[string]any{"id": "t1", "title": "Ship", "attention": map[string]any{"state": "seen"}, "changes": cs}
	}
	dto := func(typ string, status string) map[string]any {
		m := map[string]any{"id": "t1", "title": "Ship", "attention": map[string]any{"state": "asking"}}
		if typ != "" {
			m["changes"] = []any{map[string]any{"id": "c", "kind": "code", "phase": "landed",
				"conditions": []any{map[string]any{"type": typ, "status": status, "source": "observed"}}}}
		}
		return m
	}
	move := func(prev, next map[string]any) {
		f.mu.Lock()
		f.deployLocked(f.all()[0], prev, next)
		f.mu.Unlock()
		time.Sleep(30 * time.Millisecond)
	}
	move(dto("deploy", "pending"), dto("deploy", "fail"))
	eventually(t, "the deploy push", func() bool { return len(p.payloads()) == 1 })
	if got := p.take(); got[0].ThreadID != "t1" || got[0].Body != "The production deploy failed" {
		t.Fatalf("%+v", got)
	}
	move(dto("deploy", "fail"), dto("deploy", "fail"))
	move(dto("", ""), dto("deploy:dev", "fail"))
	if got := p.take(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	move(two("fail", "pending"), two("fail", "fail")) // a second one beside the first
	eventually(t, "the second deploy push", func() bool { return len(p.take()) == 1 })

	// In quiet hours it waits for their end, whatever the thread does then.
	end := time.Now().Add(time.Hour)
	quiet := two("fail", "ok")
	quiet["quietUntil"] = end.UTC().Format(time.RFC3339Nano)
	f.notes.sendDeploy("a", "", quiet)
	if got := p.take(); len(got) != 0 {
		t.Fatalf("pushed in quiet hours: %+v", got)
	}
	f.mu.Lock()
	_, f.all()[0].raw["t1"] = threadDocOf(two("fail", "ok"))
	f.mu.Unlock()
	f.notes.flushHeld(end)
	if got := p.take(); len(got) != 1 || got[0].Body != "The production deploy failed" {
		t.Fatalf("after quiet hours: %+v", got)
	}
}

// V0.goal-rules: after quiet hours a held goal says only that it stands
// still, and only while it does; what was held before the rule still goes.
func TestHeldGoalAfterQuietHours(t *testing.T) {
	t.Parallel()
	for _, still := range []string{"", "t1"} {
		p := &fakePush{}
		f := heldFront(t, heldKV{}, p)
		end := time.Now().Add(time.Hour)
		setThread(f, "t1", "asking", end)
		setThread(f, "t2", "asking", end)
		came := time.Now()
		at := came.Add(time.Nanosecond)
		f.notes.sendSince("a", "", f.testThread("t2"), came) // came up before the rule, held after it
		f.mu.Lock()
		l := f.all()[0]
		l.goals = []core.GoalView{{Goal: core.Goal{ID: "goal_1", Title: "Fast start", Threads: []string{"t1", "t2"}, Rules: core.GoalRules{Hold: &at}}, Still: "t1"}}
		f.mu.Unlock()
		f.notes.send("a", "", f.testThread("t1"))
		f.notes.sendGoal("a", "", "goal_1", f.testThread("t2")) // it stood still on t2 first
		f.notes.sendGoal("a", "", "goal_1", f.testThread("t1"))
		if got := p.take(); len(got) != 0 {
			t.Fatalf("pushed in quiet hours: %+v", got)
		}
		f.mu.Lock()
		l.goals[0].Still = still
		f.mu.Unlock()
		setThread(f, "t1", "asking", time.Time{})
		setThread(f, "t2", "asking", time.Time{})
		f.notes.flushHeld(end)
		var titles []string
		for _, pl := range p.take() {
			titles = append(titles, pl.Title)
		}
		want := []string{"Thread t2"}
		if still != "" {
			want = []string{"Fast start", "Thread t2"}
		}
		slices.Sort(titles)
		if !slices.Equal(titles, want) {
			t.Fatalf("still %q: %v", still, titles)
		}
	}
}
