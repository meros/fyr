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

// "Hold pushes until I look" (SPEC 3.19): the threads of a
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

// workspaceQuietUntilLocked returns the earliest quiet-hours end across all
// projects in g.Projects and all open member threads on l, or nil if any
// project or open member thread is not currently quiet (decision 0054).
// Called with Front.mu held.
func (l *link) workspaceQuietUntilLocked(g *core.GoalView, now time.Time) *time.Time {
	if g == nil {
		return nil
	}
	projQuiet := make(map[string]time.Time, len(l.projects))
	for _, p := range l.projects {
		pid, _ := p["id"].(string)
		qs, _ := p["quietUntil"].(string)
		if pid == "" || qs == "" {
			continue
		}
		if until, err := time.Parse(time.RFC3339Nano, qs); err == nil && until.After(now) {
			projQuiet[pid] = until
		}
	}
	var earliest time.Time
	checked := false
	take := func(until time.Time, ok bool) bool {
		if !ok {
			return false
		}
		if !checked || until.Before(earliest) {
			earliest = until
		}
		checked = true
		return true
	}
	for _, pid := range g.Projects {
		u, ok := projQuiet[pid]
		if !take(u, ok) {
			return nil
		}
	}
	for _, tid := range g.Threads {
		m := l.raw[tid].m()
		if m == nil {
			continue
		}
		if m["settledAt"] != nil || m["archivedAt"] != nil {
			continue
		}
		qs, _ := m["quietUntil"].(string)
		if qs == "" {
			return nil
		}
		until, err := time.Parse(time.RFC3339Nano, qs)
		if err != nil || !until.After(now) {
			return nil
		}
		if !take(until, true) {
			return nil
		}
	}
	if !checked {
		return nil
	}
	return &earliest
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
	if h.State == notify.HeldDeploy {
		hostID, m, ok := n.hosts.threadNamed(h.Host, h.Thread)
		if !ok || m == nil {
			return
		}
		if d, err := dtoOf(m); err == nil && len(productionDown(d)) > 0 {
			n.sendDeploy(h.Host, hostID, m)
		}
		return
	}
	g, waits, quietUntil, hostID, ok := n.hosts.stillGoal(h.Host, h.Goal)
	if !ok || g.Rules.Hold == nil || h.At.Before(*g.Rules.Hold) {
		return
	}
	if waits != nil { // what it waits on now, maybe not h.Thread
		n.sendGoal(h.Host, hostID, h.Goal, waits)
		return
	}
	n.sendWorkspaceStill(h.Host, hostID, g, quietUntil)
}

// dispatchGoalStill routes a pending workspace standstill push to either the
// waiting thread (sendGoal) or the dedicated workspace standstill path
// (sendWorkspaceStill) when g.Still is empty or not a thread in l.raw.
func (n *notifier) dispatchGoalStill(host, hostID, goal string, cur map[string]any) {
	g, waits, quietUntil, hid, ok := n.hosts.stillGoal(host, goal)
	if !ok {
		return
	}
	if hostID == "" {
		hostID = hid
	}
	if waits != nil {
		n.sendGoal(host, hostID, goal, waits)
		return
	}
	if cur != nil && cur["_workspaceStill"] == nil {
		n.sendGoal(host, hostID, goal, cur)
		return
	}
	n.sendWorkspaceStill(host, hostID, g, quietUntil)
}

// sendGoal pushes that a goal stands still; m is the thread that waits, which
// the tap opens. When m is nil (owner-led workspace with no waiting thread in
// l.raw), delegates to sendWorkspaceStill.
func (n *notifier) sendGoal(host, hostID, goal string, m map[string]any) {
	g, waits, quietUntil, hid, ok := n.hosts.stillGoal(host, goal)
	if !ok || g.Title == "" {
		return
	}
	if hostID == "" {
		hostID = hid
	}
	if m == nil {
		if waits != nil {
			m = waits
		} else {
			n.sendWorkspaceStill(host, hostID, g, quietUntil)
			return
		}
	}
	n.sendHeld(host, hostID, m, g.Title, notify.Held{State: notify.HeldGoal, Goal: goal}, attentionOf(m), "Nothing in this goal moves until you look")
}

// sendWorkspaceStill pushes that an owner-led workspace stands still when
// g.Still is empty or not a thread ID in l.raw: evaluates workspace-wide quiet
// hours across g.Projects and deep-links straight to /?ws=<hostId>/<wsId>
// (decision 0054).
func (n *notifier) sendWorkspaceStill(host, hostID string, g core.GoalView, quietUntil *time.Time) {
	now := time.Now()
	firstProj := g.ProjectID
	if firstProj == "" && len(g.Projects) > 0 {
		firstProj = g.Projects[0]
	}
	switch notify.RouteFor("", n.presence.Watched(g.ID, now), quietUntil, false, now) {
	case notify.Drop:
		return
	case notify.Hold:
		h := notify.Held{
			State:   notify.HeldGoal,
			Goal:    g.ID,
			Host:    host,
			Thread:  g.ID,
			Project: firstProj,
			At:      now,
			Until:   *quietUntil,
		}
		if err := n.held.Hold(h); err != nil {
			n.logf("front: push: hold: %v", err)
		}
		return
	}
	meta := ""
	if host != "" && n.hosts.hostCount() > 1 {
		meta = host
	}
	wsURL := "/?ws=" + g.ID
	if hostID != "" {
		wsURL = "/?ws=" + hostID + "/" + g.ID
	}
	pl := push.PayloadFor("", g.Title, string(core.Blocked), meta, "Nothing in this workspace moves until you look")
	pl.Host = hostID
	pl.URL = wsURL
	if len(g.Projects) > 1 {
		projs := slices.Clone(g.Projects)
		base := pl
		pl.For = func(s push.Subscription) (push.Payload, bool) {
			if s.Hidden != nil {
				if slices.Contains(s.Hidden.Hosts, host) {
					return push.Payload{}, false
				}
				allHidden := true
				for _, pid := range projs {
					if !s.Hidden.Hides(push.Origin{Host: host, ProjectID: pid}) {
						allHidden = false
						break
					}
				}
				if allHidden {
					return push.Payload{}, false
				}
			}
			return base, true
		}
	} else {
		pl.Origin = &push.Origin{Host: host, ProjectID: firstProj}
	}
	n.push.Notify(core.Owner, pl)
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
		meta = host
	}
	pl := push.PayloadFor(d.ID, title, state, meta, detail)
	pl.Host = hostID
	pl.Origin = &push.Origin{Host: host, ProjectID: d.ProjectID}
	if h.State == notify.HeldGoal { // a failed deploy is not over when the thread's state changes
		pl.Offer = n.offer(host, hostID, d, openOnly)
	}
	n.push.Notify(core.Owner, pl)
}
