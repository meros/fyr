package front

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/notify"
	"github.com/meros/fyr/internal/push"
)

// Notifications (SPEC 0.5 V0.54, decision 0016): the front holds the device
// data (push subscriptions, presence) and sends the push for a thread on any
// of its hosts. It sees each host's threads on the host's stream and applies
// the same plan a host used to (V0.20): asking and failed push at once, done
// and blocked after notify.Delay if still true; never for a thread a device
// of this front is watching. A push in its project's quiet hours (V0.46) is
// held for one summary when they end, and done and blocked while the owner
// is away are batched (V0.push-summary-batch). Hosts send no push.

// attentionOf is a thread DTO's attention state, "" when it has none.
func attentionOf(m map[string]any) string {
	if m == nil {
		return ""
	}
	a, _ := m["attention"].(map[string]any)
	s, _ := a["state"].(string)
	return s
}

const (
	// pendingPushesKey is the KV key of delayed done/blocked and quota-reset
	// pushes waiting for NotifyDelay (V0.persist-delayed-pushes,
	// V0.persist-runtime-state).
	pendingPushesKey = "front.pendingPushes"
	// pendingPushKeep drops a delayed push that is still waiting this long
	// past its deadline.
	pendingPushKeep = time.Hour

	pendingAttention = "attention"
	pendingQuota     = "quota"
	pendingGoal      = "goal" // V0.goal-rules: Thread is the goal's id
)

type pendingPush struct {
	Kind   string    `json:"kind"`
	Host   string    `json:"host"`
	Thread string    `json:"thread"`
	State  string    `json:"state,omitempty"`
	Window string    `json:"window,omitempty"`
	Due    time.Time `json:"due"`
}

func (p pendingPush) key() string {
	if p.Kind == pendingGoal {
		return pendingGoal + "\x00" + p.Host + "\x00" + p.Thread
	}
	if p.Kind == pendingQuota {
		return pendingQuota + "\x00" + p.Host + "\x00" + p.Thread + "\x00" + p.Window
	}
	return pendingAttention + "\x00" + p.Host + "\x00" + p.Thread
}

func pendingAttentionKey(host, thread string) string {
	return pendingAttention + "\x00" + host + "\x00" + thread
}

type pendingEntry struct {
	push  pendingPush
	timer *time.Timer
}

func quotaCancelledState(st string) bool {
	return st == string(core.Working) || st == string(core.Settled) || st == string(core.Archived)
}

func pendingStillApplies(p pendingPush, cur map[string]any) bool {
	if cur == nil {
		return false
	}
	st := attentionOf(cur)
	switch p.Kind {
	case pendingAttention:
		return st == p.State
	case pendingGoal:
		return true // pendingThread found the goal still
	case pendingQuota:
		return !quotaCancelledState(st)
	}
	return false
}

// loadPending reads delayed pushes left pending across a restart, dropping any
// past pendingPushKeep. Timers are not armed here: rearmPendingLocked arms or
// dispatches each host's entries once that host's fresh state is loaded, so a
// restart never pushes against a stale disk cache.
func (f *Front) loadPending(now time.Time) {
	if f.opt.Store == nil || f.opt.Push == nil {
		return
	}
	raw, err := f.opt.Store.GetKV(pendingPushesKey)
	if err != nil || raw == "" {
		return
	}
	var ps []pendingPush
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		f.opt.Logf("front: push: pending: %v", err)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pending == nil {
		f.pending = map[string]*pendingEntry{}
	}
	dropped := false
	for _, p := range ps {
		if p.Host == "" || p.Thread == "" || p.Due.IsZero() || now.Sub(p.Due) > pendingPushKeep {
			dropped = true
			continue
		}
		if p.Kind != pendingAttention && p.Kind != pendingQuota && p.Kind != pendingGoal {
			dropped = true
			continue
		}
		if p.Kind == pendingAttention && p.State == "" {
			dropped = true
			continue
		}
		f.pending[p.key()] = &pendingEntry{push: p}
	}
	if dropped {
		f.savePendingLocked(now)
	}
}

func (f *Front) savePendingLocked(now time.Time) {
	if f.opt.Store == nil {
		return
	}
	ps := make([]pendingPush, 0, len(f.pending))
	for k, e := range f.pending {
		if now.Sub(e.push.Due) > pendingPushKeep {
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(f.pending, k)
			continue
		}
		ps = append(ps, e.push)
	}
	if len(ps) == 0 {
		if err := f.opt.Store.SetKV(pendingPushesKey, ""); err != nil {
			f.opt.Logf("front: push: pending: %v", err)
		}
		return
	}
	slices.SortFunc(ps, func(a, b pendingPush) int {
		if c := a.Due.Compare(b.Due); c != 0 {
			return c
		}
		return strings.Compare(a.key(), b.key())
	})
	b, err := json.Marshal(ps)
	if err != nil {
		f.opt.Logf("front: push: pending: %v", err)
		return
	}
	if err := f.opt.Store.SetKV(pendingPushesKey, string(b)); err != nil {
		f.opt.Logf("front: push: pending: %v", err)
	}
}

func (f *Front) schedulePendingLocked(p pendingPush, now time.Time) {
	if f.pending == nil {
		f.pending = map[string]*pendingEntry{}
	}
	k := p.key()
	if old := f.pending[k]; old != nil && old.timer != nil {
		old.timer.Stop()
	}
	e := &pendingEntry{push: p}
	f.pending[k] = e
	f.savePendingLocked(now)
	if !f.stopped {
		delay := p.Due.Sub(now)
		if delay < 0 {
			delay = 0
		}
		e.timer = time.AfterFunc(delay, func() { f.firePending(k, e) })
	}
}

func (f *Front) cancelPendingLocked(k string, now time.Time) {
	old := f.pending[k]
	if old == nil {
		return
	}
	if old.timer != nil {
		old.timer.Stop()
	}
	delete(f.pending, k)
	f.savePendingLocked(now)
}

func (f *Front) cancelPendingQuotaLocked(host, thread string, now time.Time) {
	changed := false
	for k, e := range f.pending {
		if e.push.Kind == pendingQuota && e.push.Host == host && e.push.Thread == thread {
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(f.pending, k)
			changed = true
		}
	}
	if changed {
		f.savePendingLocked(now)
	}
}

// stopPendingTimers stops in-memory delayed push timers when Run ends without
// clearing their persisted entries, so the next start still delivers them.
func (f *Front) stopPendingTimers() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
	for _, e := range f.pending {
		if e.timer != nil {
			e.timer.Stop()
			e.timer = nil
		}
	}
}

// rearmPendingLocked arms or dispatches pending pushes loaded from KV once host
// l has delivered its fresh state. Called with f.mu held.
func (f *Front) rearmPendingLocked(l *link, now time.Time) {
	if f.opt.Push == nil || f.stopped || len(f.pending) == 0 {
		return
	}
	host := l.name()
	hostID := f.idOfLocked(l)
	changed := false
	for k, e := range f.pending {
		if e.push.Host != host || e.timer != nil {
			continue
		}
		if now.Sub(e.push.Due) > pendingPushKeep {
			delete(f.pending, k)
			changed = true
			continue
		}
		cur := l.pendingThread(e.push)
		if !pendingStillApplies(e.push, cur) {
			delete(f.pending, k)
			changed = true
			continue
		}
		delay := e.push.Due.Sub(now)
		if delay <= 0 {
			delete(f.pending, k)
			changed = true
			f.dispatchPending(e.push, hostID, cur)
			continue
		}
		if !f.stopped {
			key, entry := k, e
			e.timer = time.AfterFunc(delay, func() { f.firePending(key, entry) })
		}
	}
	if changed {
		f.savePendingLocked(now)
	}
}

func (f *Front) dispatchPending(p pendingPush, hostID string, cur map[string]any) {
	if p.Kind == pendingQuota {
		go f.sendQuotaReset(p.Host, hostID, cur, p.Window, p.Due.Add(-f.opt.NotifyDelay))
		return
	}
	if p.Kind == pendingGoal {
		go f.sendGoal(p.Host, hostID, p.Thread, cur)
		return
	}
	go f.sendSince(p.Host, hostID, cur, p.Due.Add(-f.opt.NotifyDelay))
}

// pendingThread is the thread a pending push is about as it is now, nil when
// it is gone or its goal moves again. Called with f.mu held.
func (l *link) pendingThread(p pendingPush) map[string]any {
	if p.Kind != pendingGoal {
		return l.raw[p.Thread].m()
	}
	if g := l.stillGoal(p.Thread); g != nil {
		return l.raw[g.Still].m()
	}
	return nil
}

func (f *Front) firePending(k string, entry *pendingEntry) {
	now := time.Now()
	f.mu.Lock()
	if f.stopped || f.pending[k] != entry {
		f.mu.Unlock()
		return
	}
	delete(f.pending, k)
	f.savePendingLocked(now)
	var cur map[string]any
	var hostID string
	for _, l := range f.all() {
		if l.name() == entry.push.Host {
			cur = l.pendingThread(entry.push)
			hostID = f.idOfLocked(l)
			break
		}
	}
	f.mu.Unlock()
	if !pendingStillApplies(entry.push, cur) {
		return
	}
	if entry.push.Kind == pendingQuota {
		f.sendQuotaReset(entry.push.Host, hostID, cur, entry.push.Window, entry.push.Due.Add(-f.opt.NotifyDelay))
		return
	}
	if entry.push.Kind == pendingGoal {
		f.sendGoal(entry.push.Host, hostID, entry.push.Thread, cur)
		return
	}
	f.sendSince(entry.push.Host, hostID, cur, entry.push.Due.Add(-f.opt.NotifyDelay))
}

// noticeLocked plans a push for a change of one thread's attention from prev
// to next (both DTOs as the host sent them). prev nil is a thread the front
// has not seen before: no push for old states, as on a host (V0.20).
// Called with f.mu held; the send runs outside it.
//
// V0.notification-polish: every change of state cancels any waiting attention
// push for the thread (and moving to working/settled/archived cancels any
// waiting quota-reset push too). So done, working, done inside the wait is one
// push, not two. V0.persist-delayed-pushes: pending waits are kept in KV so a
// front restart within NotifyDelay does not lose them.
func (f *Front) noticeLocked(l *link, prev, next map[string]any) {
	if f.opt.Push == nil || prev == nil {
		return
	}
	from, to := attentionOf(prev), attentionOf(next)
	if from == to {
		return
	}
	id, _ := next["id"].(string)
	if id == "" {
		return
	}
	host := l.name()
	hostID := f.idOfLocked(l)
	now := time.Now()
	if quotaCancelledState(to) {
		f.cancelPendingQuotaLocked(host, id, now)
	}
	switch notify.PlanFor(from, to) {
	case notify.Now:
		f.cancelPendingLocked(pendingAttentionKey(host, id), now)
		go f.send(host, hostID, next)
	case notify.Later:
		f.schedulePendingLocked(pendingPush{
			Kind:   pendingAttention,
			Host:   host,
			Thread: id,
			State:  to,
			Due:    now.Add(f.opt.NotifyDelay),
		}, now)
	default:
		f.cancelPendingLocked(pendingAttentionKey(host, id), now)
	}
}

// send pushes one thread's state to this front's devices. host is the
// host's name (shown, and what a device hides by); hostID its install id,
// which the tap opens the thread by (V0.client-refs). A push for a thread in
// its project's quiet hours is held for the summary when they end, and done
// and blocked while the owner is away go into the batch
// (V0.push-summary-batch, notify.RouteFor).
func (f *Front) send(host, hostID string, m map[string]any) {
	f.sendSince(host, hostID, m, time.Now())
}

// sendSince is send for a push that came up at at and waited since.
func (f *Front) sendSince(host, hostID string, m map[string]any, at time.Time) {
	d, err := dtoOf(m)
	if err != nil {
		f.opt.Logf("front: push: %v", err)
		return
	}
	if d.PushQuiet { // V0.200: an auto-merge at work is not news
		return
	}
	now := time.Now()
	if f.holding(host, d.ID, at) { // V0.goal-rules
		return
	}
	state := string(d.Attention.State)
	h := notify.Held{Host: host, Thread: d.ID, Project: d.ProjectID, State: state, At: now}
	switch notify.RouteFor(state, f.presence.Watched(d.ID, now), d.QuietUntil, f.presence.Away(now), now) {
	case notify.Drop:
		return
	case notify.Hold:
		h.Until = *d.QuietUntil
		if err := f.held.Hold(h); err != nil {
			f.opt.Logf("front: push: hold: %v", err)
		}
		return
	case notify.Batch:
		f.held.Batch(h)
		return
	}
	f.opt.Push.Notify(core.Owner, f.payloadOf(host, hostID, d))
}

// payloadOf is the push of one thread's state.
func (f *Front) payloadOf(host, hostID string, d api.Thread) push.Payload {
	meta, detail := notify.AttentionDetail(d)
	// V0.140: with several hosts a push says which one the thread runs on.
	if host != "" && len(f.all()) > 1 {
		if meta == "" {
			meta = host
		} else {
			meta = host + " · " + meta
		}
	}
	pl := push.PayloadFor(d.ID, d.Title, string(d.Attention.State), meta, detail)
	pl.Host = hostID
	pl.Origin = &push.Origin{Host: host, ProjectID: d.ProjectID} // V0.207: a device may hide either
	return pl
}

// flushHeld sends the held pushes that are due at now (V0.push-summary-batch):
// one summary per project whose quiet hours ended, and the away batch.
func (f *Front) flushHeld(now time.Time) {
	if f.opt.Push == nil {
		return
	}
	quiet, batch, err := f.held.Due(now, f.presence.LastSeen())
	if err != nil {
		f.opt.Logf("front: push: held: %v", err)
	}
	for _, g := range quiet {
		f.summarise(g, true, now)
	}
	if len(batch) > 0 {
		f.summarise(batch, false, now)
	}
}

// heldNow is a held push's thread as it is now.
type heldNow struct {
	host, hostID string
	d            api.Thread
}

// summarise sends one push for held pushes, made from each thread's state
// now: a thread seen, settled or working since, or watched now, is left out,
// and nothing goes out when none is left. A thread whose project is (again)
// in its quiet hours is held for their end. Each device gets what it would
// have been told: not a project or host it hides, not done when it turned
// finished pushes off. One thread left is that thread's own push, which opens
// it; more are "Acme: 1 asking, 3 finished", which opens the inbox.
func (f *Front) summarise(hs []notify.Held, quiet bool, now time.Time) {
	var items []heldNow
	for _, h := range hs {
		if h.State == notify.HeldGoal || h.State == notify.HeldDeploy { // V0.goal-rules: a push of its own
			f.sendAfterQuiet(h)
			continue
		}
		l, hostID, m := f.threadNamed(h.Host, h.Thread)
		if l == nil || m == nil {
			continue
		}
		d, err := dtoOf(m)
		if err != nil {
			continue
		}
		state := string(d.Attention.State)
		if d.PushQuiet || f.presence.Watched(d.ID, now) || !notify.Summarised(state, quiet) {
			continue
		}
		if f.holding(h.Host, d.ID, h.At) { // V0.goal-rules
			continue
		}
		if d.QuietUntil != nil && now.Before(*d.QuietUntil) {
			h.State, h.Project, h.Until = state, d.ProjectID, *d.QuietUntil
			if err := f.held.Hold(h); err != nil {
				f.opt.Logf("front: push: hold: %v", err)
			}
			continue
		}
		items = append(items, heldNow{h.Host, hostID, d})
	}
	if len(items) == 0 {
		return
	}
	title := "Fyr"
	if quiet && items[0].d.Project != "" {
		title = items[0].d.Project // one group is one project
	}
	several := len(f.all()) > 1
	f.opt.Push.Notify(core.Owner, push.Payload{For: func(s push.Subscription) (push.Payload, bool) {
		var mine []heldNow
		for _, it := range items {
			if s.Hidden.Hides(push.Origin{Host: it.host, ProjectID: it.d.ProjectID}) || (s.NoFinished && it.d.Attention.State == core.Done) {
				continue
			}
			mine = append(mine, it)
		}
		switch len(mine) {
		case 0:
			return push.Payload{}, false
		case 1:
			return f.payloadOf(mine[0].host, mine[0].hostID, mine[0].d), true
		}
		states := make([]string, len(mine))
		for i, it := range mine {
			states[i] = string(it.d.Attention.State)
		}
		body := notify.Counts(states)
		if quiet && several {
			body = mine[0].host + " · " + body // V0.140
		}
		return push.Payload{Title: title, Body: body, State: "summary"}, true
	}})
}

// threadNamed is a host's link by its name, its install id and its thread's
// DTO; nil when the front follows no such host or the host no such thread.
func (f *Front) threadNamed(host, id string) (*link, string, map[string]any) {
	for _, l := range f.all() {
		if l.name() != host {
			continue
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return l, f.idOfLocked(l), l.raw[id].m()
	}
	return nil, "", nil
}

// quotaResetLocked plans a push when a provider's quota window resets for a
// thread (V0.quota-reset-wake): after NotifyDelay, if the thread still waits
// (not working, settled or archived) and push is allowed, the front notifies
// every device that asked for quota reset pushes (push.Prefs.QuotaReset).
// V0.persist-delayed-pushes: persisted in KV so a front restart within
// NotifyDelay does not lose the reset after the host recorded quotaResetSent.
func (f *Front) quotaResetLocked(l *link, d map[string]any) {
	if f.opt.Push == nil {
		return
	}
	id, _ := d["threadId"].(string)
	if id == "" {
		return
	}
	window, _ := d["window"].(string)
	now := time.Now()
	f.schedulePendingLocked(pendingPush{
		Kind:   pendingQuota,
		Host:   l.name(),
		Thread: id,
		Window: window,
		Due:    now.Add(f.opt.NotifyDelay),
	}, now)
}

func (f *Front) sendQuotaReset(host, hostID string, m map[string]any, window string, at time.Time) {
	d, err := dtoOf(m)
	if err != nil {
		f.opt.Logf("front: push: %v", err)
		return
	}
	now := time.Now()
	if f.holding(host, d.ID, at) { // V0.goal-rules
		return
	}
	if !notify.Allowed(f.presence.Watched(d.ID, now), d.QuietUntil, now) {
		return
	}
	meta := "Quota reset"
	if host != "" && len(f.all()) > 1 {
		meta = host + " · " + meta
	}
	detail := "Quota window reset; this thread still waits"
	if window != "" {
		detail = fmt.Sprintf("The %s window reset; this thread still waits", window)
	}
	pl := push.PayloadFor(d.ID, d.Title, "quota", meta, detail)
	pl.Host = hostID
	pl.Origin = &push.Origin{Host: host, ProjectID: d.ProjectID}
	f.opt.Push.Notify(core.Owner, pl)
}

func dtoOf(m map[string]any) (api.Thread, error) {
	var d api.Thread
	b, err := json.Marshal(m)
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return d, err
	}
	if d.Thread == nil {
		return d, fmt.Errorf("thread without fields")
	}
	return d, nil
}
