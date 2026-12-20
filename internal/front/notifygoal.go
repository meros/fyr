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
// at at, or nil. Called with f.mu held.
func (l *link) goalHolding(thread string, at time.Time) *core.GoalView {
	for i := range l.goals {
		g := &l.goals[i]
		if g.FinishedAt == nil && g.Rules.Hold != nil && !at.Before(*g.Rules.Hold) && slices.Contains(g.Threads, thread) {
			return g
		}
	}
	return nil
}

// holding is goalHolding by the host's name.
func (f *Front) holding(host, thread string, at time.Time) bool {
	for _, l := range f.all() {
		if l.name() == host {
			f.mu.Lock()
			defer f.mu.Unlock()
			return l.goalHolding(thread, at) != nil
		}
	}
	return false
}

// stillGoal is the goal id of l while its rule holds and it stands still.
// Called with f.mu held.
func (l *link) stillGoal(id string) *core.GoalView {
	for i := range l.goals {
		if g := &l.goals[i]; g.ID == id && g.FinishedAt == nil && g.Rules.Hold != nil && g.Still != "" {
			return g
		}
	}
	return nil
}

// goalsLocked plans a push for each goal that came to stand still since was,
// after the same wait as a thread's: a goal that moves again inside it sends
// none. A goal that stood still already when the rule was turned on, or that
// the front never saw, sends none. Called with f.mu held.
func (f *Front) goalsLocked(l *link, was []core.GoalView) {
	if f.opt.Push == nil {
		return
	}
	now := time.Now()
	for i := range l.goals {
		g := &l.goals[i]
		p := pendingPush{Kind: pendingGoal, Host: l.name(), Thread: g.ID, Due: now.Add(f.opt.NotifyDelay)}
		if l.stillGoal(g.ID) == nil {
			f.cancelPendingLocked(p.key(), now)
			continue
		}
		if slices.ContainsFunc(was, func(o core.GoalView) bool { return o.ID == g.ID && o.Still == "" }) {
			f.schedulePendingLocked(p, now)
		}
	}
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

// deployLocked pushes at once when a production deploy of a held thread
// fails, whatever state the thread was in. Called with f.mu held.
func (f *Front) deployLocked(l *link, prev, next map[string]any) {
	id, _ := next["id"].(string)
	if f.opt.Push == nil || prev == nil || l.goalHolding(id, time.Now()) == nil {
		return
	}
	was, err := dtoOf(prev)
	if err != nil {
		return
	}
	d, err := dtoOf(next)
	if err != nil {
		return
	}
	old := productionDown(was)
	if slices.ContainsFunc(productionDown(d), func(c string) bool { return !slices.Contains(old, c) }) {
		go f.sendDeploy(l.name(), f.idOfLocked(l), next)
	}
}

// sendDeploy pushes that a thread's production deploy failed.
func (f *Front) sendDeploy(host, hostID string, m map[string]any) {
	title, _ := m["title"].(string)
	f.sendHeld(host, hostID, m, title, notify.Held{State: notify.HeldDeploy}, string(core.Failed), "The production deploy failed")
}

// sendAfterQuiet sends a goal's or a deploy's push that waited for the quiet
// hours to end, when it is still true.
func (f *Front) sendAfterQuiet(h notify.Held) {
	l, hostID, m := f.threadNamed(h.Host, h.Thread)
	if l == nil {
		return
	}
	if h.State == notify.HeldDeploy {
		if m == nil {
			return
		}
		if d, err := dtoOf(m); err == nil && len(productionDown(d)) > 0 {
			f.sendDeploy(h.Host, hostID, m)
		}
		return
	}
	f.mu.Lock()
	m = nil
	if g := l.stillGoal(h.Goal); g != nil && !h.At.Before(*g.Rules.Hold) {
		m = l.raw[g.Still].m() // what it waits on now, maybe not h.Thread
	}
	f.mu.Unlock()
	if m != nil {
		f.sendGoal(h.Host, hostID, h.Goal, m)
	}
}

// sendGoal pushes that a goal stands still; m is the thread that waits, which
// the tap opens.
func (f *Front) sendGoal(host, hostID, goal string, m map[string]any) {
	title := ""
	for _, l := range f.all() {
		if l.name() == host {
			f.mu.Lock()
			if g := l.stillGoal(goal); g != nil {
				title = g.Title
			}
			f.mu.Unlock()
		}
	}
	if title != "" {
		f.sendHeld(host, hostID, m, title, notify.Held{State: notify.HeldGoal, Goal: goal}, attentionOf(m), "Nothing in this goal moves until you look")
	}
}

// sendHeld sends what a held goal still says; h is the HeldGoal or HeldDeploy
// to keep when it may not go out now. Quiet hours and a thread the owner
// watches hold it as any push; the away batch does not.
func (f *Front) sendHeld(host, hostID string, m map[string]any, title string, h notify.Held, state, detail string) {
	d, err := dtoOf(m)
	if err != nil {
		f.opt.Logf("front: push: %v", err)
		return
	}
	now := time.Now()
	switch notify.RouteFor("", f.presence.Watched(d.ID, now), d.QuietUntil, false, now) {
	case notify.Drop:
		return
	case notify.Hold:
		h.Host, h.Thread, h.Project, h.At, h.Until = host, d.ID, d.ProjectID, now, *d.QuietUntil
		if err := f.held.Hold(h); err != nil {
			f.opt.Logf("front: push: hold: %v", err)
		}
		return
	}
	meta := ""
	if host != "" && len(f.all()) > 1 {
		meta = host // V0.140
	}
	pl := push.PayloadFor(d.ID, title, state, meta, detail)
	pl.Host = hostID
	pl.Origin = &push.Origin{Host: host, ProjectID: d.ProjectID}
	f.opt.Push.Notify(core.Owner, pl)
}
