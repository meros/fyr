package core

import (
	"slices"
	"strings"
	"time"
)

// Rules per goal (SPEC 3.19, decision 0050): what Fyr may do
// alone for the threads of one goal. Each is off until the owner turns it
// on, covers only what happens after that, and ends with the goal, with the
// switch, or when a thread leaves. No rule merges, answers, approves, runs a
// command or sends anything under the owner's name. Where Fyr cannot tell, a
// rule does nothing and the owner gets the card as without it.
//
// The rules run inside the thread's reduce, with the goal as it is in the
// same lock (Env.Goal), so a switch turned off holds for the next Input.

// The rules.
const (
	GoalRuleSettle  = "settle"  // settle a thread whose agent said it is done
	GoalRuleRestart = "restart" // restart, once, a thread whose process died
	GoalRuleHold    = "hold"    // send no push; see GoalView.Still
)

// GoalRules are the switches: since when each is on, nil for off.
type GoalRules struct {
	Settle  *time.Time `json:"settle,omitempty"`
	Restart *time.Time `json:"restart,omitempty"`
	Hold    *time.Time `json:"hold,omitempty"`
}

func (r *GoalRules) at(rule string) **time.Time {
	switch rule {
	case GoalRuleSettle:
		return &r.Settle
	case GoalRuleRestart:
		return &r.Restart
	case GoalRuleHold:
		return &r.Hold
	}
	return nil
}

// KindGoalRule turns a rule on or off: {id, rule, on}.
const KindGoalRule = "goal.rule"

func init() {
	RegisterKind(&InputKind{Name: KindGoalRule, On: RecGoal, From: ownerOnly, Reduce: reduceGoalRule})
}

func reduceGoalRule(r Rec, in Input, now time.Time) (Result, error) {
	a, g := mapArgs(in), r.G
	if err := CanWrite(FieldGoalRule, in.Source.Principal(), "", "this goal"); err != nil {
		return Result{}, err
	}
	if g.FinishedAt != nil {
		return Result{}, reject(RejectConflict, "this goal is finished")
	}
	since := g.Rules.at(a.Str("rule"))
	if since == nil {
		return Result{}, reject(RejectBadArgs, "no rule %q: settle, restart or hold", a.Str("rule"))
	}
	on, ok := a["on"].(bool)
	if !ok {
		return Result{}, reject(RejectBadArgs, "on must be true or false")
	}
	switch {
	case !on:
		*since = nil
	case *since == nil:
		*since = &now
	}
	return goalDone(g, in, map[string]any{"rule": a.Str("rule"), "on": on}), nil
}

// rule is since when rule covers thread id, or nil.
func (g *Goal) rule(rule, id string) *time.Time {
	if g == nil || g.FinishedAt != nil || !slices.Contains(g.Threads, id) {
		return nil
	}
	return *g.Rules.at(rule)
}

// GoalAct is one thing Fyr did on a thread under a goal's rule. It is kept
// on the thread, in the transaction of the act; the goal's view collects
// its members' (GoalView.Acts).
type GoalAct struct {
	Goal string    `json:"goal"`
	Rule string    `json:"rule"`
	At   time.Time `json:"at"`
}

// GoalActView is an act as the goal shows it.
type GoalActView struct {
	Thread string    `json:"thread"`
	Rule   string    `json:"rule"`
	At     time.Time `json:"at"`
	// Undo: the thread is still settled by this act, so thread.unsettle
	// takes it back.
	Undo bool `json:"undo,omitempty"`
}

const (
	maxThreadActs = 20
	maxGoalActs   = 50
)

// The events of an act, in the thread: {goal, title, why} and {goal, title,
// message}.
const (
	EventGoalSettled   = "goal.settled"
	EventGoalRestarted = "goal.restarted"
)

func (t *Thread) goalAct(g *Goal, rule string, now time.Time) {
	t.GoalActs = keepLast(append(t.GoalActs, GoalAct{Goal: g.ID, Rule: rule, At: now}), maxThreadActs)
}

// goalActs are what was done under g's rules, newest first.
func goalActs(g *Goal, env GoalEnv) []GoalActView {
	var out []GoalActView
	for _, id := range g.Threads {
		th := env.look(id)
		if th == nil {
			continue
		}
		for _, a := range th.T.GoalActs {
			if a.Goal == g.ID {
				s := th.T.Settle.At
				out = append(out, GoalActView{Thread: id, Rule: a.Rule, At: a.At, Undo: a.Rule == GoalRuleSettle && s != nil && s.Equal(a.At)})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b GoalActView) int { return b.At.Compare(a.At) })
	return out[:min(len(out), maxGoalActs)]
}

// settlesByGoal reports that the settle rule covers t: an ask its agent
// makes now is the rule's. The lead stays while the goal is open.
func settlesByGoal(g *Goal, t *Thread) bool {
	return g.rule(GoalRuleSettle, t.ID) != nil && t.ID != g.Lead
}

// goalSettle settles a thread whose agent said it is done, once nothing of
// it waits for the owner, nothing is open (NothingOpen) and nothing runs. It reads only an
// ask made while the rule covered the thread (SettleAsk.Goal); an ask that
// lost its rule is the owner's from then on, also when the rule comes back.
func goalSettle(g *Goal, r Rec, in Input, now time.Time) []Event {
	t := r.T
	ask := t.SettleAsk
	if ask == nil || ask.Goal == "" {
		return nil
	}
	if !settlesByGoal(g, t) || g.ID != ask.Goal || ask.At.Before(*g.Rules.Settle) {
		c := *ask
		c.Goal = ""
		t.SettleAsk = &c
		return nil
	}
	// A feed.take took a notice whose turn has not begun (settleWhenWorkDone).
	if in.Kind == KindFeedTake || t.PinnedAt != nil || t.Asleep() || NeedsOwnerAt(t, now) || !WorkDoneAt(t, now) {
		return nil
	}
	settleNow(t, now)
	Unsnooze(r.V)
	t.goalAct(g, GoalRuleSettle, now)
	return []Event{{EventGoalSettled, map[string]any{"goal": g.ID, "title": g.Title, "why": ask.Why}}}
}

// goalRestart starts a thread again in the reduce that saw its process die
// during a run, or Fyr's own restart end the run. Once: a second stop before
// the owner moved the thread is the owner's, and another agent's message or
// a fact does not count as the owner. Fyr already goes on by itself after a
// quota stop, a passing provider error and an agent that does not respond;
// this adds only the two it left to Retry.
func goalRestart(g *Goal, before, t *Thread, in Input, now time.Time) []Event {
	if in.Source.Principal() != ByOwner {
		t.GoalRestarted = t.GoalRestarted || before.GoalRestarted
	}
	since := g.rule(GoalRuleRestart, t.ID)
	if in.Kind != KindProcessLost && in.Kind != KindHostRestarted || since == nil {
		return nil
	}
	f := t.Failure
	if f == nil || t.GoalRestarted || t.SessionID == "" || ownerMustFix(f.Message) {
		return nil
	}
	a, _ := in.Args.(ProcessLostArgs)
	if was := before.Failure; in.Kind == KindHostRestarted && was != nil && was.HostStop {
		// The last host ended the run on its way down and left the restart
		// to this one.
		if f.At.Before(*since) {
			return nil
		}
	} else {
		// A message the dead process never read is lost: the agent would go
		// on without it. A question or an approval the owner had open, also
		// one that died with the process, is theirs to see gone.
		lost := t.MessageLostAt
		if !f.At.Equal(now) || !before.Running || a.ByOwner || len(before.Decisions) > 0 ||
			lost != nil && before.RunStartedAt != nil && !lost.Before(*before.RunStartedAt) ||
			slices.ContainsFunc(before.Outbox, func(m OutMsg) bool { return !m.Pending }) {
			return nil
		}
	}
	if a.HostStopping {
		f.HostStop = true
		return nil
	}
	if t.Running || t.Starting != nil || len(t.Decisions) > 0 || PendingRequest(t) != nil {
		return nil
	}
	t.Failure = nil
	if !t.wakeableAt(now) { // asleep, moving, or its account is out of quota
		t.Failure = f
		return nil
	}
	t.Stopped = false
	t.Starting = &now
	t.GoalRestarted = true
	t.goalAct(g, GoalRuleRestart, now)
	return []Event{{EventGoalRestarted, map[string]any{"goal": g.ID, "title": g.Title, "message": f.Message}}}
}

// StartedByGoal reports that the start in progress is the one the restart rule
// asked for: the act and the start carry the time of one reduce.
func (t *Thread) StartedByGoal() bool {
	return t.Starting != nil && slices.ContainsFunc(t.GoalActs, func(a GoalAct) bool {
		return a.Rule == GoalRuleRestart && a.At.Equal(*t.Starting)
	})
}

// ownerMustFix reports that a dead process's last words may name a cause a
// restart does not fix: a sign-in, the quota, the provider. A word too many
// costs only a card.
func ownerMustFix(msg string) bool {
	l := strings.ToLower(msg)
	return slices.ContainsFunc([]string{"auth", "401", "403", "login", "log in", "sign in", "signed in", "credential", "token",
		"api key", "quota", "limit", "credit", "billing", "api error", "overloaded", "not found", "no such file", "permission"},
		func(w string) bool { return strings.Contains(l, w) })
}

func goalRestartNotices(r Reduced) []Notice {
	var out []Notice
	for _, ev := range r.Events {
		if ev.Type == EventGoalRestarted {
			d, _ := ev.Data.(map[string]any)
			out = append(out, Notice{About: "thread", Key: "goal.restart", What: "The last run stopped (" + strings.TrimSpace(str(d["message"])) +
				") and Fyr started it again, once. Check what it left half done, then continue from where you stopped."})
		}
	}
	return out
}

// goalStill is the thread to open when the workspace stands still: something in
// it waits for the owner and no thread of it moves. For an owner-led workspace
// with no waiting thread (e.g. a manual check or Finish offer), returns g.ID so
// Front sends a workspace standstill push. "" when it does not stand still.
func goalStill(g *Goal, v *GoalView, env GoalEnv) string {
	if g.FinishedAt != nil || v.Section != NeedsYou {
		return ""
	}
	open := ""
	for _, id := range g.Threads {
		th := env.look(id)
		if th.moving() {
			return ""
		}
		if open == "" && th.yours() {
			open = id
		}
	}
	return firstOf(open, g.Lead, g.ID)
}

// ProductionDown reports a change whose production deployment failed. A
// landed change is done by itself before its deploy ends; only the owner's
// own Done silences it.
func (c *Change) ProductionDown() bool {
	k := condition(c, CondDeploy)
	return k != nil && k.Status == CondFail && !c.MarkedDone() && !c.Phase.Ended()
}
