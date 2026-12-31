package front

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/kvstore"
	"github.com/meros/fyr/internal/notify"
	"github.com/meros/fyr/internal/push"
)

// Notifications (decision 0016): the front holds the device
// data (push subscriptions, presence) and sends the push for a thread on any
// of its hosts. It sees each host's threads on the host's stream and applies
// the same plan a host used to: asking and failed push at once, done
// and blocked after notify.Delay if still true; never for a thread a device
// of this front is watching. A push in its project's quiet hours is
// held for one summary when they end, and done and blocked while the owner
// is away are batched. Hosts send no push.
//
// The notifier does this work. It reads the hosts only through notifyHosts,
// which Front implements (notifyhosts.go), and its own lock guards only the
// delayed pushes: see the package doc for the lock order.

// notifier sends this front's pushes and keeps what they wait on: the
// devices' presence, the pushes held for quiet hours and the away batch, and
// the delayed pushes.
type notifier struct {
	push  Pusher // nil: the front sends no push, and the notifier does nothing
	store kvstore.Table
	logf  func(format string, args ...any)
	delay time.Duration // Options.NotifyDelay
	hosts notifyHosts

	// book: the offers on the notifications of the native apps (notices.go).
	book *noticeBook

	presence *notify.Presence
	// held: the pushes held for quiet hours and the away batch.
	held *notify.Queue

	// mu guards pending and stopped. It is a leaf: nothing is locked while it
	// is held, and notifyHosts is never called with it held.
	mu sync.Mutex
	// pending: delayed done/blocked and quota-reset pushes waiting for their
	// NotifyDelay deadline, keyed by pendingPush.key; persisted under
	// front.pendingPushes.
	pending map[string]*pendingEntry
	stopped bool

	// subMu guards the read and write of the record of which client made
	// which push subscription (pushsubs.go).
	subMu sync.Mutex
}

// notifyHosts is what the notifier reads of the hosts the front follows. Each
// method takes Front.mu itself.
type notifyHosts interface {
	// hostCount is how many hosts the front follows.
	hostCount() int
	// answersAtHead: the host of that name checks a merge's head with the
	// answer, so Merge may be offered on a notification.
	answersAtHead(host string) bool
	// threadNamed is a host's install id and its thread's DTO; ok false when
	// the front follows no host of that name, m nil when the host has no
	// such thread.
	threadNamed(host, id string) (hostID string, m map[string]any, ok bool)
	// holding tells whether a goal's rule on host holds a push about thread
	// that came up at at.
	holding(host, thread string, at time.Time) bool
	// stillGoal is a goal/workspace on host while its rule holds and it stands
	// still: the workspace view, the DTO of the thread it waits on (nil when
	// g.Still is empty or not a thread in l.raw), the earliest end of
	// workspace-wide quiet hours across g.Projects (nil if not quiet), and the
	// host's install id. ok is false when it does not stand still.
	stillGoal(host, goal string) (g core.GoalView, waits map[string]any, quietUntil *time.Time, hostID string, ok bool)
	// pendingNow is the thread a pending push is about as it is now, and its
	// host's install id; cur nil when it is gone.
	pendingNow(p pendingPush) (cur map[string]any, hostID string)
}

func newNotifier(opt Options, hosts notifyHosts) *notifier {
	n := &notifier{push: opt.Push, store: opt.Store, logf: opt.Logf, delay: opt.NotifyDelay, hosts: hosts,
		presence: &notify.Presence{}, held: &notify.Queue{KV: opt.Store}}
	n.presence.Seen(time.Now()) // a restart is not an owner long gone
	if err := n.held.Load(time.Now()); err != nil {
		opt.Logf("front: push: %v", err)
	}
	n.loadPending(time.Now())
	var withdraw func(notice, ref, why string)
	if np, ok := opt.Push.(NativePusher); ok {
		withdraw = np.Withdraw
	}
	n.book = newNoticeBook(opt.Store, opt.Logf, withdraw)
	return n
}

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
	// pushes waiting for NotifyDelay.
	pendingPushesKey = "front.pendingPushes"
	// pendingPushKeep drops a delayed push that is still waiting this long
	// past its deadline.
	pendingPushKeep = time.Hour

	pendingAttention = "attention"
	pendingQuota     = "quota"
	pendingGoal      = "goal" // Thread is the goal's id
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
// past pendingPushKeep. Timers are not armed here: rearm arms or
// dispatches each host's entries once that host's fresh state is loaded, so a
// restart never pushes against a stale disk cache.
func (n *notifier) loadPending(now time.Time) {
	if n.store == nil || n.push == nil {
		return
	}
	raw, err := n.store.GetKV(pendingPushesKey)
	if err != nil || raw == "" {
		return
	}
	var ps []pendingPush
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		n.logf("front: push: pending: %v", err)
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.pending == nil {
		n.pending = map[string]*pendingEntry{}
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
		n.pending[p.key()] = &pendingEntry{push: p}
	}
	if dropped {
		n.savePendingLocked(now)
	}
}

// savePendingLocked writes the pending pushes to KV. Called with n.mu held.
func (n *notifier) savePendingLocked(now time.Time) {
	if n.store == nil {
		return
	}
	ps := make([]pendingPush, 0, len(n.pending))
	for k, e := range n.pending {
		if now.Sub(e.push.Due) > pendingPushKeep {
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(n.pending, k)
			continue
		}
		ps = append(ps, e.push)
	}
	if len(ps) == 0 {
		if err := n.store.SetKV(pendingPushesKey, ""); err != nil {
			n.logf("front: push: pending: %v", err)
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
		n.logf("front: push: pending: %v", err)
		return
	}
	if err := n.store.SetKV(pendingPushesKey, string(b)); err != nil {
		n.logf("front: push: pending: %v", err)
	}
}

func (n *notifier) schedulePendingLocked(p pendingPush, now time.Time) {
	if n.pending == nil {
		n.pending = map[string]*pendingEntry{}
	}
	k := p.key()
	if old := n.pending[k]; old != nil && old.timer != nil {
		old.timer.Stop()
	}
	e := &pendingEntry{push: p}
	n.pending[k] = e
	n.savePendingLocked(now)
	if !n.stopped {
		delay := p.Due.Sub(now)
		if delay < 0 {
			delay = 0
		}
		e.timer = time.AfterFunc(delay, func() { n.firePending(k, e) })
	}
}

func (n *notifier) cancelPendingLocked(k string, now time.Time) {
	old := n.pending[k]
	if old == nil {
		return
	}
	if old.timer != nil {
		old.timer.Stop()
	}
	delete(n.pending, k)
	n.savePendingLocked(now)
}

func (n *notifier) cancelPendingQuotaLocked(host, thread string, now time.Time) {
	changed := false
	for k, e := range n.pending {
		if e.push.Kind == pendingQuota && e.push.Host == host && e.push.Thread == thread {
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(n.pending, k)
			changed = true
		}
	}
	if changed {
		n.savePendingLocked(now)
	}
}

// stopPendingTimers stops in-memory delayed push timers when Run ends without
// clearing their persisted entries, so the next start still delivers them.
func (n *notifier) stopPendingTimers() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.stopped = true
	for _, e := range n.pending {
		if e.timer != nil {
			e.timer.Stop()
			e.timer = nil
		}
	}
}

// rearm arms or dispatches pending pushes loaded from KV once host has
// delivered its fresh state; cur reads a pending push's thread on that host
// as it is now. The caller holds Front.mu, which cur relies on.
func (n *notifier) rearm(host, hostID string, now time.Time, cur func(pendingPush) map[string]any) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.push == nil || n.stopped || len(n.pending) == 0 {
		return
	}
	changed := false
	for k, e := range n.pending {
		if e.push.Host != host || e.timer != nil {
			continue
		}
		if now.Sub(e.push.Due) > pendingPushKeep {
			delete(n.pending, k)
			changed = true
			continue
		}
		m := cur(e.push)
		if !pendingStillApplies(e.push, m) {
			delete(n.pending, k)
			changed = true
			continue
		}
		delay := e.push.Due.Sub(now)
		if delay <= 0 {
			delete(n.pending, k)
			changed = true
			n.dispatchPending(e.push, hostID, m)
			continue
		}
		key, entry := k, e
		e.timer = time.AfterFunc(delay, func() { n.firePending(key, entry) })
	}
	if changed {
		n.savePendingLocked(now)
	}
}

func (n *notifier) dispatchPending(p pendingPush, hostID string, cur map[string]any) {
	if p.Kind == pendingQuota {
		go n.sendQuotaReset(p.Host, hostID, cur, p.Window, p.Due.Add(-n.delay))
		return
	}
	if p.Kind == pendingGoal {
		go n.dispatchGoalStill(p.Host, hostID, p.Thread, cur)
		return
	}
	go n.sendSince(p.Host, hostID, cur, p.Due.Add(-n.delay))
}

// pendingThread is the thread a pending push is about as it is now, nil when
// it is gone or its goal moves again. For a workspace standstill whose Still is
// not a thread in l.raw (owner-led workspace), returns a non-nil marker map so
// pendingStillApplies preserves it through rearm/fire. Called with Front.mu held.
func (l *link) pendingThread(p pendingPush) map[string]any {
	if p.Kind != pendingGoal {
		return l.raw[p.Thread].m()
	}
	if g := l.stillGoal(p.Thread); g != nil {
		if m := l.raw[g.Still].m(); m != nil {
			return m
		}
		return map[string]any{"_workspaceStill": g.ID}
	}
	return nil
}

func (n *notifier) firePending(k string, entry *pendingEntry) {
	now := time.Now()
	n.mu.Lock()
	if n.stopped || n.pending[k] != entry {
		n.mu.Unlock()
		return
	}
	delete(n.pending, k)
	n.savePendingLocked(now)
	n.mu.Unlock()
	cur, hostID := n.hosts.pendingNow(entry.push)
	if !pendingStillApplies(entry.push, cur) {
		return
	}
	if entry.push.Kind == pendingQuota {
		n.sendQuotaReset(entry.push.Host, hostID, cur, entry.push.Window, entry.push.Due.Add(-n.delay))
		return
	}
	if entry.push.Kind == pendingGoal {
		n.dispatchGoalStill(entry.push.Host, hostID, entry.push.Thread, cur)
		return
	}
	n.sendSince(entry.push.Host, hostID, cur, entry.push.Due.Add(-n.delay))
}

// notice plans a push for a change of one thread's attention from prev to
// next (both DTOs as the host sent them) on host, whose install id is hostID.
// prev nil is a thread the front has not seen before: no push for old
// states, as on a host. The send runs on its own goroutine.
//
// every change of state cancels any waiting attention
// push for the thread (and moving to working/settled/archived cancels any
// waiting quota-reset push too). So done, working, done inside the wait is one
// push, not two. pending waits are kept in KV so a
// front restart within NotifyDelay does not lose them.
func (n *notifier) notice(host, hostID string, prev, next map[string]any) {
	if n.push == nil || prev == nil {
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
	now := time.Now()
	n.mu.Lock()
	defer n.mu.Unlock()
	if quotaCancelledState(to) {
		n.cancelPendingQuotaLocked(host, id, now)
	}
	switch notify.PlanFor(from, to) {
	case notify.Now:
		n.cancelPendingLocked(pendingAttentionKey(host, id), now)
		go n.send(host, hostID, next)
	case notify.Later:
		n.schedulePendingLocked(pendingPush{
			Kind:   pendingAttention,
			Host:   host,
			Thread: id,
			State:  to,
			Due:    now.Add(n.delay),
		}, now)
	default:
		n.cancelPendingLocked(pendingAttentionKey(host, id), now)
	}
}

// schedule waits out p's due time, then sends it if it still applies; a
// push already waiting under its key waits no more.
func (n *notifier) schedule(p pendingPush) {
	if n.push == nil {
		return
	}
	now := time.Now()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.schedulePendingLocked(p, now)
}

// cancel drops the push waiting under key k, if any.
func (n *notifier) cancel(k string) {
	now := time.Now()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.cancelPendingLocked(k, now)
}

// send pushes one thread's state to this front's devices. host is the
// host's name (shown, and what a device hides by); hostID its install id,
// which the tap opens the thread by. A push for a thread in
// its project's quiet hours is held for the summary when they end, and done
// and blocked while the owner is away go into the batch
// (notify.RouteFor).
func (n *notifier) send(host, hostID string, m map[string]any) {
	n.sendSince(host, hostID, m, time.Now())
}

// sendSince is send for a push that came up at at and waited since.
func (n *notifier) sendSince(host, hostID string, m map[string]any, at time.Time) {
	d, err := dtoOf(m)
	if err != nil {
		n.logf("front: push: %v", err)
		return
	}
	if d.PushQuiet { // an auto-merge at work is not news
		return
	}
	now := time.Now()
	if n.hosts.holding(host, d.ID, at) {
		return
	}
	state := string(d.Attention.State)
	h := notify.Held{Host: host, Thread: d.ID, Project: d.ProjectID, State: state, At: at}
	switch notify.RouteFor(state, n.presence.Watched(d.ID, now), d.QuietUntil, n.presence.Away(now), now) {
	case notify.Drop:
		return
	case notify.Hold:
		h.Until = *d.QuietUntil
		if err := n.held.Hold(h); err != nil {
			n.logf("front: push: hold: %v", err)
		}
		return
	case notify.Batch:
		n.held.Batch(h)
		return
	}
	n.push.Notify(core.Owner, n.payloadOf(host, hostID, d))
}

// payloadOf is the push of one thread's state.
func (n *notifier) payloadOf(host, hostID string, d api.Thread) push.Payload {
	meta, detail := notify.AttentionDetail(d)
	// with several hosts a push says which one the thread runs on.
	if host != "" && n.hosts.hostCount() > 1 {
		if meta == "" {
			meta = host
		} else {
			meta = host + " · " + meta
		}
	}
	pl := push.PayloadFor(d.ID, d.Title, string(d.Attention.State), meta, detail)
	pl.Host = hostID
	pl.Origin = &push.Origin{Host: host, ProjectID: d.ProjectID} // a device may hide either
	pl.Offer = n.offer(host, hostID, d, offerFor)
	return pl
}

// offer keeps the offer make makes of d and returns it for the push; nil when
// no native device reads offers, or the thing was handled meanwhile.
func (n *notifier) offer(host, hostID string, d api.Thread, make func(api.Thread, bool) offered) *push.Offer {
	np, ok := n.push.(NativePusher)
	if !ok || !np.WantsOffers(core.Owner) {
		return nil
	}
	atHead := n.hosts.answersAtHead(host)
	o := make(d, atHead)
	o.Host, o.HostID = host, hostID
	id := n.book.open(o.notice, time.Now())
	// The thread may have changed since d was read, before the notice was kept:
	// then no frame closes it. From here on each does (Front.noticesLocked).
	if _, m, ok := n.hosts.threadNamed(host, d.ID); ok {
		var now *api.Thread
		if m != nil {
			t, err := dtoOf(m)
			if err != nil {
				t = d
			}
			now = &t
		}
		if code, word, over := o.over(now, atHead); over {
			n.book.close(id, code, word, time.Now())
		}
	}
	o.offer.Notice = id
	o.offer.Live = func() bool { return n.book.live(id) }
	return &o.offer
}

// flushHeld sends the held pushes that are due at now:
// one summary per project whose quiet hours ended, and the away batch.
func (n *notifier) flushHeld(now time.Time) {
	if n.push == nil {
		return
	}
	quiet, batch, err := n.held.Due(now, n.presence.LastSeen())
	if err != nil {
		n.logf("front: push: held: %v", err)
	}
	for _, g := range quiet {
		n.summarise(g, true, now)
	}
	if len(batch) > 0 {
		n.summarise(batch, false, now)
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
func (n *notifier) summarise(hs []notify.Held, quiet bool, now time.Time) {
	var items []heldNow
	for _, h := range hs {
		if h.State == notify.HeldGoal || h.State == notify.HeldDeploy { // a push of its own
			n.sendAfterQuiet(h)
			continue
		}
		hostID, m, ok := n.hosts.threadNamed(h.Host, h.Thread)
		if !ok || m == nil {
			continue
		}
		d, err := dtoOf(m)
		if err != nil {
			continue
		}
		state := string(d.Attention.State)
		if d.PushQuiet || n.presence.Watched(d.ID, now) || !notify.Summarised(state, quiet) {
			continue
		}
		if n.hosts.holding(h.Host, d.ID, h.At) {
			continue
		}
		if d.QuietUntil != nil && now.Before(*d.QuietUntil) {
			h.State, h.Project, h.Until = state, d.ProjectID, *d.QuietUntil
			if err := n.held.Hold(h); err != nil {
				n.logf("front: push: hold: %v", err)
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
	several := n.hosts.hostCount() > 1
	n.push.Notify(core.Owner, push.Payload{For: func(s push.Subscription) (push.Payload, bool) {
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
			return n.payloadOf(mine[0].host, mine[0].hostID, mine[0].d), true
		}
		states := make([]string, len(mine))
		for i, it := range mine {
			states[i] = string(it.d.Attention.State)
		}
		body := notify.Counts(states)
		if quiet && several {
			body = mine[0].host + " · " + body
		}
		return push.Payload{Title: title, Body: body, State: "summary"}, true
	}})
}

func (n *notifier) sendQuotaReset(host, hostID string, m map[string]any, window string, at time.Time) {
	d, err := dtoOf(m)
	if err != nil {
		n.logf("front: push: %v", err)
		return
	}
	now := time.Now()
	if n.hosts.holding(host, d.ID, at) {
		return
	}
	if !notify.Allowed(n.presence.Watched(d.ID, now), d.QuietUntil, now) {
		return
	}
	meta := "Quota reset"
	if host != "" && n.hosts.hostCount() > 1 {
		meta = host + " · " + meta
	}
	detail := "Quota window reset; this thread still waits"
	if window != "" {
		detail = fmt.Sprintf("The %s window reset; this thread still waits", window)
	}
	pl := push.PayloadFor(d.ID, d.Title, "quota", meta, detail)
	pl.Host = hostID
	pl.Origin = &push.Origin{Host: host, ProjectID: d.ProjectID}
	pl.Offer = n.offer(host, hostID, d, openOnly)
	n.push.Notify(core.Owner, pl)
}

func openOnly(d api.Thread, _ bool) offered { return openOffer(d) }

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
