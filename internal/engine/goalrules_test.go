package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

// V0.goal-rules through the engine: the rule settles a member on its agent's
// word and not the lead; the act is on the goal and can be undone; no tool
// and no agent input turns a rule on.
func TestGoalRulesThroughTheEngine(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	lead := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "lead", "goal": true}).ThreadID
	h.wait(lead, "done", state(core.Done))
	g := goalsOf(h)[0]
	member := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "member", "goalId": g.ID}).ThreadID
	h.wait(member, "done", state(core.Done))

	rule := core.Args{"id": g.ID, "rule": "settle", "on": true}
	if r := h.e.submit(core.Input{Source: core.FromAgent, From: lead, Kind: core.KindGoalRule, Args: rule}); r.OK {
		t.Fatal("an agent turned a rule on")
	}
	if r := h.e.applyGoal(core.Input{Source: core.FromAgent, From: lead, Kind: core.KindGoalRule, Args: rule}); r.OK || r.Status != 403 {
		t.Fatalf("%+v", r)
	}
	callAs(t, h.e, lead, "goal", map[string]any{"rule": "settle", "on": true, "rules": map[string]any{"settle": "2026-01-01T00:00:00Z"}, "title": "Mine"})
	if got := goalsOf(h)[0].Rules; got != (core.GoalRules{}) {
		t.Fatalf("the goal tool set a rule: %+v", got)
	}

	if r := h.e.Command(api.Cmd{CommandID: "r1", Action: core.KindGoalRule, Args: rule}); !r.OK {
		t.Fatalf("%+v", r)
	}
	for _, id := range []string{lead, member} {
		if out, isErr := callAs(t, h.e, id, "settle_request", map[string]any{"why": "answered"}); isErr || (id == member) != strings.Contains(out, "settles once") {
			t.Fatalf("%v %s", isErr, out)
		}
	}
	h.wait(member, "settled", func(th core.Thread, _ core.Attention) bool { return th.Settle.At != nil })
	if th, _ := h.e.Thread(lead); th.Settle.At != nil || th.SettleAsk == nil {
		t.Fatal("the rule settled the lead")
	}
	acts := goalsOf(h)[0].Acts
	if len(acts) != 1 || acts[0].Thread != member || acts[0].Rule != core.GoalRuleSettle || !acts[0].Undo {
		t.Fatalf("%+v", acts)
	}
	if r := h.cmd("thread.unsettle", member, nil); !r.OK {
		t.Fatalf("%+v", r)
	}
	if acts = goalsOf(h)[0].Acts; len(acts) != 1 || acts[0].Undo {
		t.Fatalf("after the undo: %+v", acts)
	}
	if th, _ := h.e.Thread(member); th.Settle.At != nil {
		t.Fatal("settled again by itself")
	}
}

// V0.goal-rules: a restart of the host that killed a member's run starts the
// agent again by the rule; a thread outside the goal stays failed.
func TestGoalRuleRestartsAfterAHostRestart(t *testing.T) {
	t.Parallel()
	t.Run("crash", func(t *testing.T) { t.Parallel(); goalRestartOverBoot(t, false) })
	t.Run("stop", func(t *testing.T) { t.Parallel(); goalRestartOverBoot(t, true) })
}

func goalRestartOverBoot(t *testing.T, graceful bool) {
	h := newHarness(t, time.Minute)
	in := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "hang", "goal": true}).ThreadID
	out := h.create("hang")
	h.wait(in, "read its message", func(th core.Thread, _ core.Attention) bool {
		return th.Running && th.SessionID != "" && len(th.Outbox) == 0
	})
	h.wait(out, "running", runLive)
	if r := h.cmd(core.KindGoalRule, "", core.Args{"id": goalsOf(h)[0].ID, "rule": "restart", "on": true}); !r.OK {
		t.Fatalf("%+v", r)
	}
	if graceful { // the host sees its processes end as it stops
		h.m.StopAll()
		h.e.st.Close()
	} else {
		h.e.st.Close()
		h.m.StopAll()
	}
	h2 := startHarness(t, h.dir, h.db, time.Minute)
	if cs := invCards(h2.e, InvThreadRestartLiveWork); len(cs) != 0 {
		t.Fatalf("the rule's own start raised a card: %+v", cs)
	}
	if err := h2.e.ResumeEffects(); err != nil {
		t.Fatal(err)
	}
	h2.wait(in, "ran again", func(th core.Thread, _ core.Attention) bool {
		return th.Failure == nil && !th.Running && th.Starting == nil && strings.Contains(th.Summary, "Fyr started it again")
	})
	if th, _ := h2.e.Thread(out); th.Failure == nil {
		t.Fatalf("outside the goal: %+v", th.Failure)
	}
	if acts := goalsOf(h2)[0].Acts; len(acts) != 1 || acts[0].Rule != core.GoalRuleRestart {
		t.Fatalf("%+v", acts)
	}
}
