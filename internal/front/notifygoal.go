package front

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/notify"
	"github.com/meros/fyr/internal/push"
)

// "Hold pushes until I look" (V0.goal-rules, SPEC 3.19): the threads of a
// goal with this rule send no push. Two things still do: the goal itself,
// when it comes to stand still (something in it waits for the owner and
// nothing in it moves), and a production deploy that fails. Only pushes are
// held: the inbox and every count show the threads as always.

// goalsOf reads the goals of a host's state or goals frame.
func goalsOf(v any) []core.GoalView {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var gs []core.GoalView
	if json.Unmarshal(b, &gs) != nil {
		return nil // unread goals hold nothing: pushes go out as without them
	}
	return gs
}

// goalHolding is the goal whose rule holds a push about thread that came up
// at at, or nil. Called with Front.mu held.
func (l *link) goalHolding(thread string, at time.Time) *core.GoalView {
	for i := range l.goals {
		g := &l.goals[i]
		if g.FinishedAt == nil && g.Rules.Hold != nil && !at.Before(*g.Rules.Hold) && slices.Contains(g.Threads, thread) {
			return g
		}
	}
	return nil
}

// stillGoal is the goal id of l while its rule holds and it stands still.
// Called with Front.mu held.
func (l *link) stillGoal(id string) *core.GoalView {
	for i := range l.goals {
		if g := &l.goals[i]; g.ID == id && g.FinishedAt == nil && g.Rules.Hold != nil && g.Still != "" {
			return g
		}
	}
	return nil
}

// productionDown are the ids of a thread's changes whose production deploy
// failed.
func productionDown(d api.Thread) (ids []string) {
	for i := range d.Changes {
		if c := &d.Changes[i]; c.ProductionDown() {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// sendDeploy pushes that a thread's production deploy failed.
func (n *notifier) sendDeploy(host, hostID string, m map[string]any) {
	title, _ := m["title"].(string)
	n.sendHeld(host, hostID, m, title, notify.Held{State: notify.HeldDeploy}, string(core.Failed), "The production deploy failed")
}

// sendAfterQuiet sends a goal's or a deploy's push that waited for the quiet
// hours to end, when it is still true.
func (n *notifier) sendAfterQuiet(h notify.Held) {
	hostID, m, ok := n.hosts.threadNamed(h.Host, h.Thread)
	if !ok {
		return
	}
	if h.State == notify.HeldDeploy {
		if m == nil {
			return
		}
		if d, err := dtoOf(m); err == nil && len(productionDown(d)) > 0 {
			n.sendDeploy(h.Host, hostID, m)
		}
		return
	}
	_, hold, waits, ok := n.hosts.stillGoal(h.Host, h.Goal)
	if ok && waits != nil && !h.At.Before(hold) { // what it waits on now, maybe not h.Thread
		n.sendGoal(h.Host, hostID, h.Goal, waits)
	}
}

// sendGoal pushes that a goal stands still; m is the thread that waits, which
// the tap opens.
func (n *notifier) sendGoal(host, hostID, goal string, m map[string]any) {
	if title, _, _, _ := n.hosts.stillGoal(host, goal); title != "" {
		n.sendHeld(host, hostID, m, title, notify.Held{State: notify.HeldGoal, Goal: goal}, attentionOf(m), "Nothing in this goal moves until you look")
	}
}

// sendHeld sends what a held goal still says; h is the HeldGoal or HeldDeploy
// to keep when it may not go out now. Quiet hours and a thread the owner
// watches hold it as any push; the away batch does not.
func (n *notifier) sendHeld(host, hostID string, m map[string]any, title string, h notify.Held, state, detail string) {
	d, err := dtoOf(m)
	if err != nil {
		n.logf("front: push: %v", err)
		return
	}
	now := time.Now()
	switch notify.RouteFor("", n.presence.Watched(d.ID, now), d.QuietUntil, false, now) {
	case notify.Drop:
		return
	case notify.Hold:
		h.Host, h.Thread, h.Project, h.At, h.Until = host, d.ID, d.ProjectID, now, *d.QuietUntil
		if err := n.held.Hold(h); err != nil {
			n.logf("front: push: hold: %v", err)
		}
		return
	}
	meta := ""
	if host != "" && n.hosts.hostCount() > 1 {
		meta = host // V0.140
	}
	pl := push.PayloadFor(d.ID, title, state, meta, detail)
	pl.Host = hostID
	pl.Origin = &push.Origin{Host: host, ProjectID: d.ProjectID}
	n.push.Notify(core.Owner, pl)
}
