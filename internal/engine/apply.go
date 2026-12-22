package engine

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/stream"
)

// Apply sends one Input down the path and returns the reduce's reply. The
// agent's tools, the agent manager and the pollers call it; Command builds
// the owner's. An Input of a host change record goes down the record's path
// (applyRecord).
func (e *Engine) Apply(in core.Input) (any, error) {
	if core.IsRecordKind(in.Kind) {
		ps, _, err := e.applyRecord(in)
		for _, p := range ps {
			e.publish(p)
		}
		return nil, err
	}
	// V0.cold-threads-engine: a cold thread comes back whole first, its
	// store read outside e.mu (apply thaws under it when this lost a race).
	if err := e.warm(in.Thread); err != nil {
		return nil, err
	}
	p, err := e.apply(in, nil)
	if err != nil {
		return nil, err
	}
	e.publish(p)
	return p.res.Reply, nil
}

// applied is one Input that went down the path, ready to publish.
type applied struct {
	reply        api.Reply
	res          core.Result
	threadID     string
	dto          *api.Thread
	prev         core.State // the attention clients had before
	evs          []store.Event
	newPR        bool
	replayed     bool
	runEnded     bool // V0.86: the thread's run ended in this reduce
	slept        bool // V0.176: the thread settled or was archived in this reduce
	quotaStopped bool // decision 0046 §5: KindRunEnded left the thread QuotaStopped
	heldAdded    bool // decision 0046 §5: holdSend kept a message on an out-of-quota account
}

// apply is the one path (decision 0020): replay the receipt, load, reduce,
// store the records, their events, the receipt and the durable effects in
// one transaction. fresh is the new thread of thread.create; a kind that
// Makes its thread gets a new one with the Input's id. A
// thread the reduce leaves as it was is not written and keeps its
// UpdatedAt: an event alone does not move it up the list (#36).
func (e *Engine) apply(in core.Input, fresh *core.Thread) (*applied, error) {
	e.mu.Lock()
	if in.CmdID != "" {
		if r, done := e.replay(in.CmdID); done {
			e.mu.Unlock()
			if r.Status == 500 {
				return nil, errors.New(r.Error)
			}
			return &applied{reply: r, replayed: true}, nil
		}
	}
	cur := fresh
	if cur == nil {
		if _, err := e.warmLocked(in.Thread); err != nil { // V0.cold-threads-engine
			e.mu.Unlock()
			return nil, err
		}
		if cur = e.threads[in.Thread]; cur == nil {
			// A kind that makes its thread (trans-host handover) names the new id.
			if k := core.Kinds[in.Kind]; k == nil || !k.Makes || in.Thread == "" {
				e.mu.Unlock()
				return nil, &core.Rejection{Code: core.RejectNotFound, Reason: "no thread " + in.Thread}
			}
			fresh = &core.Thread{ID: in.Thread}
			cur = fresh
		}
	}
	s, err := e.stage(cur, in, e.Now(), fresh != nil)
	if err != nil {
		e.mu.Unlock()
		return nil, err
	}
	if s.idle() {
		e.mu.Unlock()
		return s.applied, nil
	}
	if _, err := e.st.Write(s.persist); err != nil {
		e.mu.Unlock()
		log.Printf("thread %s: %s: %v", cur.ID, in.Kind, err)
		return nil, err
	}
	e.commit(s, false)
	check := e.threadChecks(s)
	e.mu.Unlock()
	check()
	return s.applied, nil
}

// threadChecks takes, under e.mu right after the commit of ss, what the
// thread invariants read (V0.thread-invariants); the func it returns checks
// each staged thread and runs without e.mu. Every path that stages a
// thread's reduce (apply, applyProject, applyRecord) checks it this way.
func (e *Engine) threadChecks(ss ...*staged) func() {
	type one struct {
		s       *staged
		last    core.State
		hasLast bool
	}
	autoMerge := maps.Clone(e.autoMerge)
	all := make([]one, 0, len(ss))
	for _, s := range ss {
		last, ok := e.last[s.t.ID]
		all = append(all, one{s, last, ok})
	}
	return func() {
		for _, o := range all {
			e.checkThreadApplied(o.s, autoMerge, o.last, o.hasLast)
		}
	}
}

// staged is one thread's reduce, ready to store.
type staged struct {
	*applied
	in                             core.Input
	cur, t                         *core.Thread
	prevView, v                    *core.View
	now                            time.Time
	changed, viewChanged, feedOnly bool
	fromEffect                     bool
	doneFx                         string
	stored                         storedJSON // t and v as persist writes them, as sums
	threadJSON, viewJSON           []byte     // the bytes persist writes
}

// storedJSON is a thread and its view as stored (V0.structure-cost (4)): stage
// compares a reduce's result with what is stored and persist writes the
// bytes it compared, so an apply marshals the thread once (twice when it
// moves UpdatedAt). t and v are the records the sums are of: they hold only
// while e.threads and e.views still point at them.
//
// V0.engine-fewer-copies: the engine keeps the SHA-256 of the bytes, not the
// bytes: one per thread for the life of the host, where the bytes were a
// second copy of every thread. A staged apply carries its new bytes to
// persist beside them.
type storedJSON struct {
	t            *core.Thread
	v            *core.View
	thread, view jsonSum
	sans         *jsonSum // the thread without its feed, nil until asked
}

// jsonSum is the SHA-256 of a record's JSON.
type jsonSum [sha256.Size]byte

func sumOf(b []byte) jsonSum { return sha256.Sum256(b) }

// storedOf is the stored JSON of thread id as e.threads and e.views hold
// it now. Call it with e.mu held.
func (e *Engine) storedOf(id string) (*storedJSON, error) {
	t, v := e.threads[id], e.views[id]
	if c := e.stored[id]; c != nil && c.t == t && c.v == v {
		return c, nil
	}
	tb, err := json.Marshal(t)
	if err != nil {
		return nil, fmt.Errorf("marshal thread %s: %w", id, err)
	}
	vb, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal view %s: %w", id, err)
	}
	c := &storedJSON{t: t, v: v, thread: sumOf(tb), view: sumOf(vb)}
	e.stored[id] = c
	return c, nil
}

// sansOf is the sum of the stored thread without its feed.
func (c *storedJSON) sansOf() (jsonSum, error) {
	if c.sans == nil {
		b, err := sansFeed(c.t)
		if err != nil {
			return jsonSum{}, err
		}
		s := sumOf(b)
		c.sans = &s
	}
	return *c.sans, nil
}

// stage reduces one Input of a thread and works out what to store. Call it
// with e.mu held.
func (e *Engine) stage(cur *core.Thread, in core.Input, now time.Time, fresh bool) (*staged, error) {
	// V0.cold-threads-engine: a cold thread's row is never reduced, so it is
	// never stored over the record. Every caller takes cur from e.threads,
	// where no row is; this is the second line.
	if cur.Slim() || e.cold[cur.ID] != nil {
		return nil, fmt.Errorf("thread %s is cold: thaw it before a reduce", cur.ID)
	}
	in.Thread = cur.ID
	prevView := viewOrEmpty(e.views[cur.ID], cur.ID)
	env := core.Env{Projects: e.projects, Goal: core.GoalOf(e.goals, cur.ID)}
	if cur.Profile == "" {
		env.DefaultProfile = e.defaultProfile()
	}
	t, v, res, err := core.ReduceIn(env, cur, e.views[cur.ID], in, now)
	if err != nil {
		return nil, err
	}
	k := core.Kinds[in.Kind]
	s := &staged{in: in, cur: cur, t: t, prevView: prevView, v: v, now: now}
	var was *storedJSON
	if e.threads[cur.ID] == cur {
		was, err = e.storedOf(cur.ID)
		if err != nil {
			return nil, err
		}
	} else { // a fresh thread, not stored yet
		tb, err := json.Marshal(cur)
		if err != nil {
			return nil, fmt.Errorf("marshal thread %s: %w", cur.ID, err)
		}
		vb, err := json.Marshal(e.views[cur.ID])
		if err != nil {
			return nil, fmt.Errorf("marshal view %s: %w", cur.ID, err)
		}
		was = &storedJSON{t: cur, thread: sumOf(tb), view: sumOf(vb)}
	}
	is, err := json.Marshal(t)
	if err != nil {
		return nil, fmt.Errorf("marshal thread %s: %w", t.ID, err)
	}
	isSum := sumOf(is)
	s.changed = fresh || was.thread != isSum
	// The agent's notice queue is not news for the owner (#47): a change of
	// it alone is stored, never broadcast, and keeps UpdatedAt.
	var sans *jsonSum
	if s.changed && !fresh {
		sb, err := sansFeed(t)
		if err != nil {
			return nil, fmt.Errorf("marshal thread %s sans feed: %w", t.ID, err)
		}
		wasSans, err := was.sansOf()
		if err != nil {
			return nil, fmt.Errorf("marshal stored thread %s sans feed: %w", t.ID, err)
		}
		sum := sumOf(sb)
		sans = &sum
		s.feedOnly = wasSans == sum
	}
	vis, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal view %s: %w", t.ID, err)
	}
	s.viewChanged = was.view != sumOf(vis)
	if k.Touch || (s.changed && !s.feedOnly && !k.Untouched) {
		if !t.UpdatedAt.Equal(now) {
			t.UpdatedAt = now
			sans = nil
			is, err = json.Marshal(t)
			if err != nil {
				return nil, fmt.Errorf("marshal thread %s: %w", t.ID, err)
			}
			isSum = sumOf(is)
		}
		s.changed, s.feedOnly = true, false
	}
	s.threadJSON, s.viewJSON = is, vis
	s.stored = storedJSON{t: t, v: v, thread: isSum, sans: sans, view: sumOf(vis)}
	s.applied = &applied{res: res, threadID: t.ID, reply: api.Reply{OK: true, ThreadID: t.ID, Status: 200, Result: res.Reply}}
	for i := range s.res.Effects {
		ef := &s.res.Effects[i]
		ef.ID = NewID("fx_")
		// V0.33: the message id is known before the agent writes it, so the
		// client can follow its delivery.
		if msg := ef.AsSend(); ef.Kind == core.EffectSend && msg.MessageID == "" {
			msg.MessageID = NewMessageID()
			ef.SendFx = &msg
			if res.Reply == nil {
				s.reply.Result = map[string]any{"messageId": msg.MessageID}
			}
		}
	}
	s.runEnded = cur.Running && !t.Running
	s.slept = !cur.Asleep() && t.Asleep()
	s.quotaStopped = in.Kind == core.KindRunEnded && core.QuotaStopped(t)
	s.heldAdded = len(t.Held) > len(cur.Held)
	s.doneFx, s.fromEffect = strings.CutPrefix(string(in.Source), "effect:")
	return s, nil
}

// idle reports a reduce with nothing to store.
func (s *staged) idle() bool {
	return !s.changed && !s.viewChanged && len(s.res.Events) == 0 && s.in.CmdID == "" && !slices.ContainsFunc(s.res.Effects, core.Effect.Durable) && !s.fromEffect
}

// persist writes a staged reduce in tx: the thread, its view, events,
// durable effects, the applied effect and the receipt.
func (s *staged) persist(tx *store.Tx) error {
	t, from := s.t, len(tx.Events)
	if s.changed {
		if err := tx.PutThreadJSON(t.ID, s.threadJSON); err != nil {
			return err
		}
	}
	if s.viewChanged {
		if err := tx.PutViewJSON(s.v.User, s.v.Entity, s.viewJSON); err != nil {
			return err
		}
	}
	for i, ev := range s.res.Events {
		at := s.now
		if i < len(s.res.At) && !s.res.At[i].IsZero() {
			at = s.res.At[i]
		}
		if err := tx.Append(t.ID, ev.Type, ev.Data, at); err != nil {
			return err
		}
	}
	s.evs = tx.Events[from:]
	for _, ef := range s.res.Effects {
		if ef.Durable() {
			if err := tx.PutEffect(ef.ID, t.ID, ef, s.now); err != nil {
				return err
			}
		}
	}
	if s.fromEffect {
		if err := tx.EffectDone(s.doneFx); err != nil {
			return err
		}
	}
	if s.in.CmdID != "" {
		return tx.PutReceipt(s.in.CmdID, s.reply, s.now)
	}
	return nil
}

// commit keeps a stored reduce in memory and builds the DTO to broadcast;
// show builds it also when only a record the thread shows moved. Call it
// with e.mu held.
func (e *Engine) commit(s *staged, show bool) {
	t := s.t
	defer e.keepStored(s)
	if s.feedOnly && !s.viewChanged && !show {
		e.putThread(t)
		return
	}
	if s.cur.ProjectID != t.ProjectID || e.resolveProjectByIDLocked(t.ProjectID).Rank() != e.ProjectRank(t.ID) {
		e.putThread(t)
		e.publishRanksLocked() // V0.project-priority: a new thread, or one filed elsewhere
	}
	if s.changed || s.viewChanged || show {
		s.newPR = hasNewPR(s.cur, t)
		e.putThread(t)
		e.views[t.ID] = s.v
		e.bump(t.ID)
		d, prev := e.seen(t, s.now)
		s.dto, s.prev = &d, prev
	}
}

// keepStored keeps the bytes stage compared as the stored JSON of what
// commit left in e.threads and e.views. A view commit did not take is the
// stored one, whose bytes are the reduce's (it did not change).
func (e *Engine) keepStored(s *staged) {
	id := s.t.ID
	if e.threads[id] != s.t {
		return
	}
	c := s.stored
	c.v = e.views[id]
	e.stored[id] = &c
}

// hasNewPR reports whether t has any non-dismissed PR URL that cur did not
// have yet, so the poller wakes for a second or third PR on the thread too.
func hasNewPR(cur, t *core.Thread) bool {
	seen := map[string]bool{}
	if cur != nil {
		for i := range cur.Changes {
			if c := &cur.Changes[i]; c.PR != nil && !c.Dismissed && c.PR.URL != "" {
				seen[c.PR.URL] = true
			}
		}
	}
	for i := range t.Changes {
		if c := &t.Changes[i]; c.PR != nil && !c.Dismissed && c.PR.URL != "" && !seen[c.PR.URL] {
			return true
		}
	}
	return false
}

// sansFeed is a thread as JSON without its notice queue.
func sansFeed(t *core.Thread) ([]byte, error) {
	c := *t
	c.Feed = core.Feed{}
	return json.Marshal(&c)
}

// publish broadcasts what apply stored, then starts its effects. Call it
// without e.mu held.
func (e *Engine) publish(p *applied) {
	if p.replayed {
		return
	}
	if p.dto != nil {
		e.Hub.Send(stream.FrameThread, *p.dto)
	}
	e.sendEvents(p.evs)
	if p.dto != nil {
		e.goalsMoved(p.threadID) // V0.goals-record
	}
	if p.dto != nil {
		e.notify(*p.dto, p.prev)
	}
	e.publishQuotaResets(p)
	e.markAccountOut(p) // V0.quota-account-out
	if p.quotaStopped || p.heldAdded {
		e.enqueueAutoFallback(p.threadID) // decision 0046 §5 (V0.auto-quota-fallback)
	}
	if p.newPR && e.OnPR != nil {
		e.OnPR(p.threadID)
	}
	if p.runEnded {
		e.slotRunEnded(p.threadID)
	}
	if p.slept {
		e.clearRerunWait(p.threadID)
	}
	if (p.runEnded || p.slept) && e.LeftoverSweep != nil {
		e.goBG(e.LeftoverSweep) // V0.176: it may wait seconds for a process to end
	}
	e.start(p.threadID, p.res.Effects)
	if p.threadID != "" {
		e.autoApprove(p.threadID) // V0.102
		e.autoDeploy(p.threadID)  // V0.111
	}
}

// record appends events to a thread without changing it.
func (e *Engine) record(threadID string, evs ...core.Event) {
	e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindRecord, Thread: threadID, Args: evs})
}
