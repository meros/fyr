package front

import (
	"slices"
	"time"

	"github.com/meros/fyr/internal/core"
)

// The front's side of its notifications: what the host streams say that
// plans a push (called from stream.go with f.mu held), and notifyHosts, what
// the notifier reads of the hosts. The notifier's lock is taken below f.mu.

// noticeLocked plans a push for a change of one thread's attention on l from
// prev to next (notifier.notice). Called with f.mu held.
func (f *Front) noticeLocked(l *link, prev, next map[string]any) {
	f.notes.notice(l.name(), f.idOfLocked(l), prev, next)
}

// quotaResetLocked plans a push when a provider's quota window resets for a
// thread: after NotifyDelay, if the thread still waits
// (not working, settled or archived) and push is allowed, the front notifies
// every device that asked for quota reset pushes (push.Prefs.QuotaReset).
// persisted in KV so a front restart within
// NotifyDelay does not lose the reset after the host recorded quotaResetSent.
// Called with f.mu held.
func (f *Front) quotaResetLocked(l *link, d map[string]any) {
	id, _ := d["threadId"].(string)
	if id == "" {
		return
	}
	window, _ := d["window"].(string)
	f.notes.schedule(pendingPush{
		Kind:   pendingQuota,
		Host:   l.name(),
		Thread: id,
		Window: window,
		Due:    time.Now().Add(f.opt.NotifyDelay),
	})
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
			f.notes.cancel(p.key())
			continue
		}
		if slices.ContainsFunc(was, func(o core.GoalView) bool { return o.ID == g.ID && o.Still == "" }) {
			f.notes.schedule(p)
		}
	}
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
		go f.notes.sendDeploy(l.name(), f.idOfLocked(l), next)
	}
}

// rearmPendingLocked arms or dispatches the pushes loaded from KV for l once
// it has delivered its fresh state. Called with f.mu held.
func (f *Front) rearmPendingLocked(l *link, now time.Time) {
	f.notes.rearm(l.name(), f.idOfLocked(l), now, l.pendingThread)
}

// notifyView is Front as the notifier sees it (notifyHosts).
type notifyView struct{ f *Front }

func (h notifyView) hostCount() int { return len(h.f.all()) }

// named is the first followed host of that name, nil when there is none.
func (h notifyView) named(host string) *link {
	for _, l := range h.f.all() {
		if l.name() == host {
			return l
		}
	}
	return nil
}

func (h notifyView) answersAtHead(host string) bool {
	l := h.named(host)
	if l == nil {
		return false
	}
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	return l.answersAtHead()
}

func (h notifyView) threadNamed(host, id string) (string, map[string]any, bool) {
	l := h.named(host)
	if l == nil {
		return "", nil, false
	}
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	return h.f.idOfLocked(l), l.raw[id].m(), true
}

func (h notifyView) holding(host, thread string, at time.Time) bool {
	l := h.named(host)
	if l == nil {
		return false
	}
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	return l.goalHolding(thread, at) != nil
}

func (h notifyView) stillGoal(host, goal string) (core.GoalView, map[string]any, *time.Time, string, bool) {
	l := h.named(host)
	if l == nil {
		return core.GoalView{}, nil, nil, "", false
	}
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	g := l.stillGoal(goal)
	if g == nil {
		return core.GoalView{}, nil, nil, "", false
	}
	var waits map[string]any
	if g.Still != "" {
		waits = l.raw[g.Still].m()
	}
	quietUntil := l.workspaceQuietUntilLocked(g, time.Now())
	return *g, waits, quietUntil, h.f.idOfLocked(l), true
}

func (h notifyView) pendingNow(p pendingPush) (map[string]any, string) {
	l := h.named(p.Host)
	if l == nil {
		return nil, ""
	}
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	return l.pendingThread(p), h.f.idOfLocked(l)
}
