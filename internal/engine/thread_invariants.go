package engine

// V0.thread-invariants: runtime, transition, temporal, and process-consistency
// invariants for threads, checked on every Engine.apply, after Engine.Load,
// on Engine.Tick, and after slot-queue sync. Pure state and transition
// invariants live in internal/core/thread_invariants.go; temporal and
// cross-component invariants live here. Violations share V0.load-invariants'
// log line, kv persistence, Needs-you card, Dismiss, Fix it, and Settings list.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
)

// Engine/runtime thread invariant IDs (stable: logs, cards, fix threads).
const (
	InvThreadRestartLiveWork   = "thread-restart-left-live-work"
	InvThreadStartingStuck     = "thread-starting-stuck"
	InvThreadHandoverStuck     = "thread-handover-stuck"
	InvThreadMachineWaitStuck  = "thread-machine-wait-stuck"
	InvThreadSettledStillRuns  = "thread-settled-still-running"
	InvThreadOutboxStuck       = "thread-outbox-stuck"
	InvThreadWakingFeedStalled = "thread-waking-feed-stalled"
	InvThreadRuleOverdue       = "thread-rule-overdue"
	InvThreadActionRunStuck    = "thread-action-run-stuck"
	InvThreadAttentionDrift    = "thread-attention-drift"
	InvThreadSlotQueueDrift    = "thread-slot-queue-drift"
	InvThreadPhantomRunning    = "thread-phantom-running"
	InvThreadGhostRunning      = "thread-ghost-running"
	InvThreadPhantomTasks      = "thread-phantom-tasks"
	InvThreadPhantomDecision   = "thread-phantom-decision"
	InvThreadGhostDecision     = "thread-ghost-decision"
	InvThreadPhantomOutbox     = "thread-phantom-outbox"
	InvThreadSelfWakeChurn     = "thread-self-wake-churn"
	InvThreadDuplicateSend     = "thread-duplicate-send"
	InvThreadFailureChurn      = "thread-failure-churn"
	InvThreadRunSilentStuck    = "thread-run-silent-stuck"
	// InvThreadQuotaMissedOnEnd is the engine's half of core's
	// thread-quota-misclassified (V0.one-predicate (4)): a clean run.ended
	// whose turn summary opens with a quota notice, read from the run's
	// Inputs, which the thread record alone does not hold.
	InvThreadQuotaMissedOnEnd = "thread-quota-missed-on-end"
)

// Thresholds for temporal and process-consistency thread invariants.
const (
	// InvStartingStuck: Starting without a machine wait longer than this.
	InvStartingStuck = 5 * time.Minute
	// InvHandoverStuck: Handover in progress longer than this.
	InvHandoverStuck = 15 * time.Minute
	// InvMachineWaitStuck: MachineWait longer than this (past PressureMaxWait).
	InvMachineWaitStuck = 20 * time.Minute
	// InvSettledRunningGrace: a settled thread still running past this after Settle.At.
	InvSettledRunningGrace = 2 * time.Minute
	// InvOutboxStuck: unread messages sitting in an idle thread's outbox longer than this.
	InvOutboxStuck = 2 * time.Minute
	// InvFeedStuck: a wakeable idle thread with a waking notice within budget longer than this.
	InvFeedStuck = 2 * time.Minute
	// InvActionRunStuck: a pressed action run still marked running past this (maxScriptSec is 1h).
	InvActionRunStuck = 2 * time.Hour
	// InvProcessDriftGrace: engine vs agent process mismatch lasting longer than this.
	InvProcessDriftGrace = 30 * time.Second
	// invThreadRingKeep: how many recent transitions to retain per thread for card evidence.
	invThreadRingKeep = 30
	// InvSelfWakeRuns and InvSelfWakeWindow: V0.thread-self-wake-churn.
	// KindRunStarted is a turn the CLI opened by itself, and a run that ends
	// with no measured duration (the adapter's settle timer closed it before
	// the model answered) or that the provider's quota refused had no turn
	// behind it at all. Three of them inside this window is not a background
	// task waking the thread now and then; it is a loop.
	InvSelfWakeRuns   = 3
	InvSelfWakeWindow = 10 * time.Minute
	// InvDuplicateSendWindow: identical owner text sent with a new commandId within this window.
	InvDuplicateSendWindow = 3 * time.Second
	// InvFailureChurnRuns and InvFailureChurnWindow: unattended consecutive
	// failed runs within this window (without an intervening owner send/retry).
	InvFailureChurnRuns   = 3
	InvFailureChurnWindow = 10 * time.Minute
	// InvRunSilentStuck: a live turn with no open tools, decisions, judge, tasks,
	// or machine wait that emits no stream output for longer than this.
	InvRunSilentStuck = 15 * time.Minute
)

// threadInvariant is one engine/runtime thread invariant: its stable id
// (logs, cards and the invariant.fix command key on it), the one sentence its
// card says, and, for one the tick checks, its check of one thread (tick).
// The others are checked where their facts are: on apply, on load, and after
// the slot-queue sync.
type threadInvariant struct {
	id   string
	text string
	tick func(p *tickPass, it *tickItem)
}

// engineThreadInvariants is every engine/runtime thread invariant, in display
// order; the tick runs their checks in this order too. A sentence that names
// a threshold takes it from its constant, so the two cannot drift apart.
var engineThreadInvariants = []threadInvariant{
	{id: InvThreadRestartLiveWork, text: "After host restart recovery, a thread still had live process state from before the restart."},
	{id: InvThreadStartingStuck, text: "A thread stayed in Starting without a machine wait for more than " + invSpan(InvStartingStuck) + ".", tick: tickStartingStuck},
	{id: InvThreadHandoverStuck, text: "A handover stayed in progress for more than " + invSpan(InvHandoverStuck) + ".", tick: tickHandoverStuck},
	{id: InvThreadMachineWaitStuck, text: "A thread waited for the machine for more than " + invSpan(InvMachineWaitStuck) + " (past PressureMaxWait).", tick: tickMachineWaitStuck},
	{id: InvThreadSettledStillRuns, text: "A settled thread stayed running for more than " + invSpan(InvSettledRunningGrace) + " after settling.", tick: tickSettledStillRuns},
	{id: InvThreadOutboxStuck, text: "A thread stayed idle with unread messages in its outbox for more than " + invSpan(InvOutboxStuck) + ".", tick: tickOutboxStuck},
	{id: InvThreadWakingFeedStalled, text: "A wakeable idle thread had a waking notice within budget that did not start a turn for more than " + invSpan(InvFeedStuck) + ".", tick: tickWakingFeedStalled},
	{id: InvThreadRuleOverdue, text: "A thread's armed rule held without firing after the clock pass.", tick: tickRuleOverdue},
	{id: InvThreadActionRunStuck, text: "A pressed action run stayed marked running for more than " + invSpan(InvActionRunStuck) + ".", tick: tickActionRunStuck},
	{id: InvThreadAttentionDrift, text: "The host's last broadcast attention state disagreed with the thread's computed attention.", tick: tickAttentionDrift},
	{id: InvThreadSlotQueueDrift, text: "A thread's SlotQueued flag disagreed with the host's heavy-job queue after sync."},
	{id: InvThreadPhantomRunning, text: "A thread is marked Running, but the agent manager has no live turn for it for more than " + invSpan(InvProcessDriftGrace) + ".", tick: tickPhantomRunning},
	{id: InvThreadGhostRunning, text: "The agent manager has a live turn for a thread that the engine marks as not Running for more than " + invSpan(InvProcessDriftGrace) + ".", tick: tickGhostRunning},
	{id: InvThreadPhantomTasks, text: "A thread's running background tasks disagreed with its agent process for more than " + invSpan(InvProcessDriftGrace) + ".", tick: tickPhantomTasks},
	{id: InvThreadPhantomDecision, text: "A thread has an open process-bound question or approval that the agent manager is not waiting on for more than " + invSpan(InvProcessDriftGrace) + ".", tick: tickPhantomDecision},
	{id: InvThreadGhostDecision, text: "The agent manager is blocked waiting on a permission or question that is not open on the thread for more than " + invSpan(InvProcessDriftGrace) + ".", tick: tickGhostDecision},
	{id: InvThreadPhantomOutbox, text: "A thread has unread messages in its outbox that the agent manager is not tracking for more than " + invSpan(InvProcessDriftGrace) + ".", tick: tickPhantomOutbox},
	{id: InvThreadSelfWakeChurn, text: fmt.Sprintf("The CLI started %d or more turns by itself within %s, each ended before the model answered or refused by the provider's quota.", InvSelfWakeRuns, invSpan(InvSelfWakeWindow))},
	{id: InvThreadDuplicateSend, text: "The same owner message text arrived twice on one thread within " + invSpan(InvDuplicateSendWindow) + " with distinct command ids."},
	{id: InvThreadFailureChurn, text: fmt.Sprintf("A thread hit %d or more consecutive failed runs within %s without an owner send or retry.", InvFailureChurnRuns, invSpan(InvFailureChurnWindow))},
	{id: InvThreadRunSilentStuck, text: "A live turn with no open tools, tasks, decisions, or approval judge emitted no stream output for more than " + invSpan(InvRunSilentStuck) + ".", tick: tickRunSilentStuck},
	{id: InvThreadQuotaMissedOnEnd, text: "A run ended cleanly while its turn summary opened with a provider quota notice: the quota halt was not classified."},
}

// invSpan says a threshold the way an invariant's sentence does: "30
// seconds", "5 minutes", "an hour".
func invSpan(d time.Duration) string {
	n, unit := int64(d/time.Second), "second"
	switch {
	case d%time.Hour == 0:
		n, unit = int64(d/time.Hour), "hour"
	case d%time.Minute == 0:
		n, unit = int64(d/time.Minute), "minute"
	}
	switch {
	case n == 1 && unit == "hour":
		return "an hour"
	case n == 1:
		return "a " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// upperFirst capitalises the first letter of an ASCII sentence fragment.
func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// threadInvOrder is every thread invariant in display order (core pure + engine runtime).
var threadInvOrder = func() []string {
	ids := make([]string, 0, len(core.CoreThreadInvariants)+len(engineThreadInvariants))
	for _, inv := range core.CoreThreadInvariants {
		ids = append(ids, inv.ID)
	}
	for _, inv := range engineThreadInvariants {
		ids = append(ids, inv.id)
	}
	return ids
}()

// threadInvTexts is each thread invariant's sentence by id.
var threadInvTexts = func() map[string]string {
	m := make(map[string]string, len(threadInvOrder))
	for _, inv := range core.CoreThreadInvariants {
		m[inv.ID] = inv.Text
	}
	for _, inv := range engineThreadInvariants {
		m[inv.id] = inv.text
	}
	return m
}()

// threadInvText returns the one-sentence description of a thread invariant, or "".
func threadInvText(id string) string {
	return threadInvTexts[id]
}

// recordThreadTransition appends a compact trace line for thread id into its
// in-memory ring buffer so a broken thread invariant card shows what led up to it.
func (e *Engine) recordThreadTransition(threadID string, at time.Time, line string) {
	if threadID == "" {
		return
	}
	c := &e.inv
	c.mu.Lock()
	if c.threadRing == nil {
		c.threadRing = map[string][]string{}
	}
	ls := append(c.threadRing[threadID], at.Format("15:04:05")+" "+line)
	if len(ls) > invThreadRingKeep {
		ls = append([]string(nil), ls[len(ls)-invThreadRingKeep:]...)
	}
	c.threadRing[threadID] = ls
	c.mu.Unlock()
}

// threadLines returns a copy of threadID's recent transition lines.
func (e *Engine) threadLines(threadID string) []string {
	if threadID == "" {
		return nil
	}
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	if ls := c.threadRing[threadID]; len(ls) > 0 {
		return append([]string(nil), ls...)
	}
	return nil
}

// checkThreadApplied checks pure state, transition, and broadcast-sync
// invariants after one Engine.apply commit. Call it without e.mu held.
func (e *Engine) checkThreadApplied(s *staged, autoMerge map[string]bool, lastAfter core.State, hasLast bool) {
	if s == nil || s.t == nil {
		return
	}
	on := autoMergeFunc(autoMerge)
	beforeAtt := core.ComputeWith(s.cur, s.prevView, s.now, on)
	afterAtt := core.ComputeWith(s.t, s.v, s.now, on)

	var evNames []string
	for _, ev := range s.res.Events {
		evNames = append(evNames, ev.Type)
	}
	evSummary := ""
	if len(evNames) > 0 {
		evSummary = " events=" + strings.Join(evNames, ",")
	}
	e.recordThreadTransition(s.t.ID, s.now, fmt.Sprintf("%s (%s) %s→%s running=%t tasks=%d dec=%d out=%d settled=%t archived=%t%s",
		s.in.Kind, s.in.Source, beforeAtt.State, afterAtt.State,
		s.t.Running, s.t.RunningTasks(), len(s.t.Decisions), len(s.t.Outbox),
		s.t.Settle.At != nil, s.t.ArchivedAt != nil, evSummary))

	var vs []violation
	for _, v := range core.CheckTransition(s.cur, s.prevView, s.t, s.v, s.in, s.res, s.now, on) {
		vs = append(vs, violation{id: v.ID, evidence: v.Evidence, thread: s.t.ID})
	}
	for _, v := range core.CheckThread(s.t, s.v, s.now, on) {
		vs = append(vs, violation{id: v.ID, evidence: fmt.Sprintf("after=%s %s", s.in.Kind, v.Evidence), thread: s.t.ID})
	}
	if e.serialCheckDue() {
		for _, v := range core.CheckSerialization(s.t, s.v, s.now, on) {
			vs = append(vs, violation{id: v.ID, evidence: fmt.Sprintf("after=%s %s", s.in.Kind, v.Evidence), thread: s.t.ID})
		}
	}
	if hasLast && lastAfter != afterAtt.State {
		vs = append(vs, violation{
			id:       InvThreadAttentionDrift,
			evidence: fmt.Sprintf("thread=%s after=%s last=%s computed=%s feedOnly=%t", s.t.ID, s.in.Kind, lastAfter, afterAtt.State, s.feedOnly),
			thread:   s.t.ID,
		})
	}
	if v := e.selfWakeRun(s); v != nil {
		vs = append(vs, *v)
	}
	dupV, isDup := e.duplicateSend(s)
	if dupV != nil {
		vs = append(vs, *dupV)
	}
	if v := e.failureChurn(s, isDup); v != nil {
		vs = append(vs, *v)
	}
	if v := e.cleanEndQuotaNotice(s); v != nil {
		vs = append(vs, *v)
	}
	e.reportThreadViolations(vs, s.now)
	if s.t.ArchivedAt != nil {
		e.pruneThreadInv(s.t.ID)
	}
}

// duplicateSend flags identical non-empty owner thread.send texts arriving on
// the same thread within InvDuplicateSendWindow with distinct command ids
// (V0.thread-invariants-recent-bugs: catches double-submit / duplicate-handler
// storms such as three identical sends arriving within milliseconds).
func (e *Engine) duplicateSend(s *staged) (*violation, bool) {
	if s.in.Kind != "thread.send" || s.in.Source != core.FromOwner {
		return nil, false
	}
	a, _ := s.in.Args.(core.Args)
	if a == nil {
		if m, ok := s.in.Args.(map[string]any); ok {
			a = core.Args(m)
		}
	}
	text := strings.TrimSpace(a.Str("text"))
	if text == "" || hasMediaArgs(a) {
		return nil, false
	}
	id := s.t.ID
	actor := s.in.Actor
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastSend == nil {
		c.lastSend = map[string]sendRecord{}
	}
	prev, ok := c.lastSend[id]
	c.lastSend[id] = sendRecord{text: text, actor: actor, at: s.now}
	if !ok || prev.text != text || prev.actor != actor {
		return nil, false
	}
	delta := s.now.Sub(prev.at)
	if delta < 0 || delta > InvDuplicateSendWindow {
		return nil, false
	}
	return &violation{
		id:       InvThreadDuplicateSend,
		evidence: fmt.Sprintf("thread=%s actor=%q delta=%s len=%d cmdId=%s", id, actor, delta.Round(time.Millisecond), len(text), s.in.CmdID),
		thread:   id,
	}, true
}

func hasMediaArgs(a core.Args) bool {
	if a == nil {
		return false
	}
	for _, k := range []string{"images", "attachments"} {
		switch v := a[k].(type) {
		case []any:
			if len(v) > 0 {
				return true
			}
		case []string:
			if len(v) > 0 {
				return true
			}
		}
	}
	return false
}

// failureChurn flags 3 or more consecutive failed runs on a thread within
// InvFailureChurnWindow without an intervening owner send or retry
// (V0.thread-invariants-recent-bugs: catches unattended quota auto-continue
// loops, feed-wake failure loops, and watchdog crash loops).
func (e *Engine) failureChurn(s *staged, isDupSend bool) *violation {
	id := s.t.ID
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failRuns == nil {
		c.failRuns = map[string][]time.Time{}
	}
	switch s.in.Kind {
	case "thread.send", "thread.retry":
		if s.in.Source == core.FromOwner && !isDupSend {
			delete(c.failRuns, id)
		}
		return nil
	case core.KindRunEnded:
		a, _ := s.in.Args.(core.RunEndedArgs)
		if a.Failure == nil {
			delete(c.failRuns, id)
			return nil
		}
		return e.recordFailureChurnLocked(id, a.Failure.Class, s.now)
	case core.KindSendFailed:
		return e.recordFailureChurnLocked(id, "process", s.now)
	case core.KindProcessLost:
		if s.t.Failure != nil && s.t.Failure != s.cur.Failure {
			return e.recordFailureChurnLocked(id, s.t.Failure.Class, s.now)
		}
	}
	return nil
}

func (e *Engine) recordFailureChurnLocked(id, class string, now time.Time) *violation {
	c := &e.inv
	runs := append(c.failRuns[id], now)
	runs = slices.DeleteFunc(runs, func(t time.Time) bool { return now.Sub(t) > InvFailureChurnWindow })
	c.failRuns[id] = runs
	if len(runs) >= InvFailureChurnRuns {
		c.failRuns[id] = nil
		return &violation{
			id:       InvThreadFailureChurn,
			evidence: fmt.Sprintf("thread=%s failures=%d class=%s in %s last=%s", id, len(runs), class, InvFailureChurnWindow, now.Format(time.RFC3339)),
			thread:   id,
		}
	}
	return nil
}

// cleanEndQuotaNotice flags a run that ended cleanly (no Failure, not
// interrupted) while the summary produced during that run opens with a
// provider out-of-quota notice (V0.quota-wait-midturn: catches adapters or
// manager paths that fail to classify a mid-turn quota halt as ClassQuota).
func (e *Engine) cleanEndQuotaNotice(s *staged) *violation {
	id := s.t.ID
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.summaryInRun == nil {
		c.summaryInRun = map[string]bool{}
	}
	switch s.in.Kind {
	case core.KindRunStarted:
		c.summaryInRun[id] = false
	case core.KindMessageSent:
		if a, ok := s.in.Args.(core.MessageSentArgs); ok && a.First {
			c.summaryInRun[id] = false
		}
	case core.KindDigest:
		if a, ok := s.in.Args.(core.DigestArgs); ok && a.Summary != "" {
			c.summaryInRun[id] = true
		}
	case core.KindRunEnded:
		dirty := c.summaryInRun[id]
		delete(c.summaryInRun, id)
		a, _ := s.in.Args.(core.RunEndedArgs)
		interrupted, _ := a.Data["interrupted"].(bool)
		if a.Summary != nil && *a.Summary != "" {
			dirty = true
		}
		if s.cur.Running && !interrupted && a.Failure == nil && s.t.Failure == nil && dirty {
			if notice := core.QuotaNotice(s.t.Summary); notice != "" {
				return &violation{
					id:       InvThreadQuotaMissedOnEnd,
					evidence: fmt.Sprintf("thread=%s clean run.ended with quota notice in summary: %q", id, notice),
					thread:   id,
				}
			}
		}
	}
	return nil
}

// selfWakeRun follows thread-self-wake-churn. KindRunStarted exists only for
// a turn the CLI began by itself (the agent manager emits it when a stream
// message starts a turn that no send opened), so a start Fyr never asked
// for. A run it then ends with no measured duration is one the adapter's
// settle timer closed before the model answered; a run the provider's quota
// refused is the same to the thread. Three of those in ten minutes is a loop
// the owner must see, not a background task waking the thread now and then.
// It reads one Input at a time, so a thread whose runs the owner's message
// opens (the ordinary case) never enters it.
func (e *Engine) selfWakeRun(s *staged) *violation {
	id := s.t.ID
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.wakeRuns == nil {
		c.wakeRuns, c.wakeStart = map[string][]time.Time{}, map[string]time.Time{}
	}
	switch s.in.Kind {
	case core.KindRunStarted:
		c.wakeStart[id] = s.now
	case core.KindRunEnded:
		at, self := c.wakeStart[id]
		delete(c.wakeStart, id)
		if !self {
			break
		}
		a, _ := s.in.Args.(core.RunEndedArgs)
		interrupted, _ := a.Data["interrupted"].(bool)
		quota := a.Failure != nil && a.Failure.Class == core.ClassQuota
		if interrupted || (a.Data["durationMs"] != nil && !quota) {
			break
		}
		runs := append(c.wakeRuns[id], at)
		runs = slices.DeleteFunc(runs, func(t time.Time) bool { return s.now.Sub(t) > InvSelfWakeWindow })
		c.wakeRuns[id] = runs
		if len(runs) >= InvSelfWakeRuns {
			c.wakeRuns[id] = nil // a new window from here
			return &violation{
				id:       InvThreadSelfWakeChurn,
				evidence: fmt.Sprintf("thread=%s selfStarts=%d in %s last=%s", id, len(runs), InvSelfWakeWindow, s.now.Format(time.RFC3339)),
				thread:   id,
			}
		}
	}
	return nil
}

// serialEvery is how often an apply checks that its thread survives a store
// and a load (core.CheckSerialization): a marshal and an unmarshal of the
// thread and the view and two attention computations, too dear for every
// apply (V0.structure-cost (4)). Load checks every thread, and under go test every
// apply is checked.
const serialEvery = 64

// SerialCheckEveryApply checks every apply instead of every serialEvery-th.
// Tests turn it on in their TestMain (a benchmark of the production path turns
// it off again); the daemon leaves it off, so it does not link the testing
// package (V0.engine-boundaries).
var SerialCheckEveryApply bool

// serialCheckDue reports whether this apply runs the serialization check.
func (e *Engine) serialCheckDue() bool {
	if SerialCheckEveryApply {
		return true
	}
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	c.serialSkips++
	if c.serialSkips < serialEvery {
		return false
	}
	c.serialSkips = 0
	return true
}

// tickRecords are the thread records the tick checks read without e.mu. A
// record is never changed in place (e.threads), so the tick reads the
// records themselves: V0.engine-fewer-copies dropped the deep copy of every
// thread it kept, a second copy of the host's threads. Call it with e.mu held.
func (e *Engine) tickRecords() map[string]*core.Thread {
	out := make(map[string]*core.Thread, len(e.threads))
	for id, t := range e.threads {
		out[id] = t
	}
	for id := range e.stored {
		if e.threads[id] == nil {
			delete(e.stored, id)
		}
	}
	return out
}

// checkThreadLoad checks post-restart recovery invariants right after
// Engine.Load finishes its host.restarted pass. Call it without e.mu held.
func (e *Engine) checkThreadLoad() {
	e.mu.Lock()
	now := e.Now()
	autoMerge := maps.Clone(e.autoMerge)
	kept := maps.Clone(e.Kept)
	type item struct {
		t *core.Thread
		v *core.View
	}
	items := make([]item, 0, len(e.threads))
	for id, t := range e.threads {
		items = append(items, item{core.CloneThread(t), viewOrEmpty(e.views[id], id)})
	}
	e.mu.Unlock()

	on := autoMergeFunc(autoMerge)
	var vs []violation
	for _, it := range items {
		t := it.t
		var probs []string
		if t.Starting != nil && !t.StartedByGoal() { // V0.goal-rules: that start is this boot's own
			probs = append(probs, "starting!=nil")
		}
		if t.MachineWait != nil {
			probs = append(probs, "machineWait!=nil")
		}
		if t.Handover != nil {
			probs = append(probs, "handover!=nil")
		}
		if !kept[t.ID] {
			if t.Running {
				probs = append(probs, "running=true")
			}
			if n := t.RunningTasks(); n > 0 {
				probs = append(probs, fmt.Sprintf("runningTasks=%d", n))
			}
			if len(t.Outbox) > 0 {
				probs = append(probs, fmt.Sprintf("outbox=%d", len(t.Outbox)))
			}
			for _, d := range t.Decisions {
				if d.NeedsProcess() {
					probs = append(probs, fmt.Sprintf("process-decision=%s", d.ID))
					break
				}
			}
		}
		if len(probs) > 0 {
			vs = append(vs, violation{
				id:       InvThreadRestartLiveWork,
				evidence: fmt.Sprintf("thread=%s kept=%t %s", t.ID, kept[t.ID], strings.Join(probs, "; ")),
				thread:   t.ID,
			})
		}
		for _, v := range core.CheckThread(t, it.v, now, on) {
			vs = append(vs, violation{id: v.ID, evidence: "at=load " + v.Evidence, thread: t.ID})
		}
		for _, v := range core.CheckSerialization(t, it.v, now, on) {
			vs = append(vs, violation{id: v.ID, evidence: "at=load " + v.Evidence, thread: t.ID})
		}
		if overdue := core.OverdueRule(t, it.v, now); overdue != "" {
			vs = append(vs, violation{
				id:       InvThreadRuleOverdue,
				evidence: fmt.Sprintf("at=load thread=%s %s", t.ID, overdue),
				thread:   t.ID,
			})
		}
	}
	e.reportThreadViolations(vs, now)
}

// checkSlotQueueInvariant checks that every thread's SlotQueued flag agrees
// with the slot pool's waiting list right after syncSlotQueue. Call without e.mu.
//
// V0.slot-queue-drift-race: the pool is not under e.mu, so another goroutine
// can queue or admit a thread between this caller's sync and this check.
// The records then lag until that goroutine's own sync, which is not drift.
// So the check runs only while the pool's waiting list is still the one the
// last sync applied; when it has moved, the mover's sync and check follow.
func (e *Engine) checkSlotQueueInvariant() {
	if e.Slots == nil {
		return
	}
	waiting := map[string]bool{}
	for _, h := range e.Slots.Snapshot().Waiting {
		waiting[h.Owner] = true
	}
	e.mu.Lock()
	if !sameSet(waiting, e.Guard.syncedWaiting) {
		e.mu.Unlock()
		return
	}
	now := e.Now()
	var vs []violation
	for id, t := range e.threads {
		want := waiting[id]
		if t.SlotQueued != want {
			vs = append(vs, violation{
				id:       InvThreadSlotQueueDrift,
				evidence: fmt.Sprintf("thread=%s thread.slotQueued=%t pool.waiting=%t", id, t.SlotQueued, want),
				thread:   id,
			})
		}
	}
	e.mu.Unlock()
	e.reportThreadViolations(vs, now)
}

// checkThreadTick checks temporal, overdue-rule, broadcast-drift, and
// process-consistency invariants on Engine.Tick: every engineThreadInvariants
// entry with a tick check, on every thread. Call it without e.mu held.
func (e *Engine) checkThreadTick(tickNow time.Time) {
	// Read AgentInspect outside e.mu (V0.147 / V0.182 lock rule).
	var agentSnap map[string]AgentState
	hasAgentSnap := e.AgentInspect != nil
	if hasAgentSnap {
		agentSnap = e.AgentInspect()
	}
	hasAgents := e.Agents != nil

	e.mu.Lock()
	now := e.Now()
	autoMerge := maps.Clone(e.autoMerge)
	items := make([]tickItem, 0, len(e.threads))
	copies := e.tickRecords()
	for id := range e.threads {
		l, ok := e.last[id]
		items = append(items, tickItem{
			t:    copies[id],
			v:    viewOrEmpty(e.views[id], id),
			last: l,
			hasL: ok,
		})
	}
	e.mu.Unlock()

	c := &e.inv
	c.mu.Lock()
	if c.once == nil {
		c.once = map[string]time.Time{}
	}
	if c.driftSince == nil {
		c.driftSince = map[string]time.Time{}
	}
	for k, at := range c.once {
		if now.Sub(at) > InvCardEvery {
			delete(c.once, k)
		}
	}
	p := &tickPass{
		now:          now,
		tickNow:      tickNow,
		on:           autoMergeFunc(autoMerge),
		hasAgents:    hasAgents,
		hasAgentSnap: hasAgentSnap,
		c:            c,
		activeGrace:  map[string]bool{},
	}
	for i := range items {
		it := &items[i]
		if hasAgentSnap {
			it.agent = agentSnap[it.t.ID]
		}
		for j := range engineThreadInvariants {
			if inv := &engineThreadInvariants[j]; inv.tick != nil {
				inv.tick(p, it)
			}
		}
	}

	// Clear any drift timer whose condition resolved (or whose thread went away).
	for k := range c.driftSince {
		if !p.activeGrace[k] {
			delete(c.driftSince, k)
		}
	}
	c.mu.Unlock()

	for _, v := range p.vs {
		e.violate(v, now)
	}
	e.pruneInvMaps(now)
}

// tickItem is one thread as the tick reads it: its record and view, the
// attention state the host last broadcast for it, and its agent process.
type tickItem struct {
	t     *core.Thread
	v     *core.View
	last  core.State
	hasL  bool
	agent AgentState // zero unless the tick has an agent snapshot
}

// tickPass is what one tick's checks share: the clock, whether the agent
// manager is wired, the reporting state under e.inv.mu, and the violations
// found so far.
type tickPass struct {
	now, tickNow time.Time
	on           func(repo string) bool
	hasAgents    bool // an agent manager is wired
	hasAgentSnap bool // AgentInspect is wired: the process checks run
	c            *invariants
	activeGrace  map[string]bool
	vs           []violation
}

// first reports whether key has not been reported within InvCardEvery, and
// marks it reported.
func (p *tickPass) first(key string) bool {
	if _, ok := p.c.once[key]; ok {
		return false
	}
	p.c.once[key] = p.now
	return true
}

// graceFired tracks a condition without an inherent timestamp on the thread
// (idle outbox, agent-vs-engine drift): it fires once the condition has held
// past grace, and returns how long it has held.
func (p *tickPass) graceFired(key string, grace time.Duration) (time.Duration, bool) {
	p.activeGrace[key] = true
	since, ok := p.c.driftSince[key]
	if !ok {
		p.c.driftSince[key] = p.now
		return 0, false
	}
	d := p.now.Sub(since)
	if d > grace && p.first(key+"@"+since.Format(time.RFC3339Nano)) {
		return d, true
	}
	return d, false
}

// add records a violation of id on thread t.
func (p *tickPass) add(id string, t *core.Thread, format string, args ...any) {
	p.vs = append(p.vs, violation{id: id, evidence: "thread=" + t.ID + " " + fmt.Sprintf(format, args...), thread: t.ID})
}

// tickAttentionDrift: after Tick's clock and broadcast passes, e.last must
// match ComputeWith at tickNow (threads updated after tickNow are skipped).
func tickAttentionDrift(p *tickPass, it *tickItem) {
	t := it.t
	if !it.hasL || t.UpdatedAt.After(p.tickNow) {
		return
	}
	if got := core.ComputeWith(t, it.v, p.tickNow, p.on).State; got != it.last && p.first("attdrift:"+t.ID+":"+string(it.last)+"->"+string(got)) {
		p.add(InvThreadAttentionDrift, t, "last=%s computed=%s", it.last, got)
	}
}

// tickRuleOverdue: after Tick's clock pass, no armed rule without a future
// RetryAt evaluates true with LastValue==false.
func tickRuleOverdue(p *tickPass, it *tickItem) {
	t := it.t
	if t.UpdatedAt.After(p.tickNow) {
		return
	}
	if overdue := core.OverdueRule(t, it.v, p.tickNow); overdue != "" && p.first("overdue:"+t.ID+":"+overdue) {
		p.add(InvThreadRuleOverdue, t, "%s", overdue)
	}
}

func tickStartingStuck(p *tickPass, it *tickItem) {
	t := it.t
	if !p.hasAgents || t.Starting == nil || t.MachineWait != nil {
		return
	}
	if d := p.now.Sub(*t.Starting); d > InvStartingStuck && p.first("starting:"+t.ID+"@"+t.Starting.Format(time.RFC3339Nano)) {
		p.add(InvThreadStartingStuck, t, "startingFor=%s", d.Round(time.Second))
	}
}

func tickHandoverStuck(p *tickPass, it *tickItem) {
	t := it.t
	if !p.hasAgents || t.Handover == nil {
		return
	}
	if d := p.now.Sub(t.Handover.At); d > InvHandoverStuck && p.first("handover:"+t.ID+"@"+t.Handover.At.Format(time.RFC3339Nano)) {
		p.add(InvThreadHandoverStuck, t, "to=%s for=%s", t.Handover.To, d.Round(time.Second))
	}
}

func tickMachineWaitStuck(p *tickPass, it *tickItem) {
	t := it.t
	if t.MachineWait == nil {
		return
	}
	if d := p.now.Sub(t.MachineWait.Since); d > InvMachineWaitStuck && p.first("mwait:"+t.ID+"@"+t.MachineWait.Since.Format(time.RFC3339Nano)) {
		p.add(InvThreadMachineWaitStuck, t, "why=%q for=%s", t.MachineWait.Why, d.Round(time.Second))
	}
}

func tickSettledStillRuns(p *tickPass, it *tickItem) {
	t := it.t
	if !p.hasAgents || t.Settle.At == nil || !t.Running {
		return
	}
	if d := p.now.Sub(*t.Settle.At); d > InvSettledRunningGrace && p.first("settle-run:"+t.ID+"@"+t.Settle.At.Format(time.RFC3339Nano)) {
		p.add(InvThreadSettledStillRuns, t, "running %s after settle", d.Round(time.Second))
	}
}

func tickOutboxStuck(p *tickPass, it *tickItem) {
	t := it.t
	if !p.hasAgents || len(t.Outbox) == 0 || t.Running || t.Starting != nil || t.MachineWait != nil || t.Unresponsive != nil {
		return
	}
	if d, ok := p.graceFired("outbox-stuck:"+t.ID, InvOutboxStuck); ok {
		p.add(InvThreadOutboxStuck, t, "outbox=%d idleFor=%s", len(t.Outbox), d.Round(time.Second))
	}
}

func tickWakingFeedStalled(p *tickPass, it *tickItem) {
	t := it.t
	if !p.hasAgents || t.Running || t.Starting != nil || t.MachineWait != nil {
		return
	}
	oldest := core.OldestWakingNotice(t, p.now)
	if oldest.IsZero() || (p.hasAgentSnap && it.agent.Starting) {
		return
	}
	if d := p.now.Sub(oldest); d > InvFeedStuck && p.first("feed-stuck:"+t.ID+"@"+oldest.Format(time.RFC3339Nano)) {
		p.add(InvThreadWakingFeedStalled, t, "queue=%d oldestWake=%s", len(t.Feed.Queue), d.Round(time.Second))
	}
}

func tickActionRunStuck(p *tickPass, it *tickItem) {
	t := it.t
	if stuck := stuckActionRun(t, p.now); stuck != "" && p.first("action-run:"+t.ID+":"+stuck) {
		p.add(InvThreadActionRunStuck, t, "%s", stuck)
	}
}

// The process checks below compare the thread with its agent process and run
// only when AgentInspect is wired.

func tickPhantomRunning(p *tickPass, it *tickItem) {
	t, st := it.t, it.agent
	if !p.hasAgentSnap || !t.Running || st.Starting || (st.Live && st.TurnLive) {
		return
	}
	if d, ok := p.graceFired("phantom-run:"+t.ID, InvProcessDriftGrace); ok {
		p.add(InvThreadPhantomRunning, t, "engine.running=true agent.live=%t agent.turnLive=%t for=%s", st.Live, st.TurnLive, d.Round(time.Second))
	}
}

func tickGhostRunning(p *tickPass, it *tickItem) {
	t, st := it.t, it.agent
	if !p.hasAgentSnap || t.Running || !st.Live || !st.TurnLive {
		return
	}
	if d, ok := p.graceFired("ghost-run:"+t.ID, InvProcessDriftGrace); ok {
		p.add(InvThreadGhostRunning, t, "engine.running=false agent.turnLive=true for=%s", d.Round(time.Second))
	}
}

// tickPhantomTasks: running tasks with no live process, or an idle live
// process with background tasks the thread does not have.
func tickPhantomTasks(p *tickPass, it *tickItem) {
	t, st := it.t, it.agent
	if !p.hasAgentSnap {
		return
	}
	if n := t.RunningTasks(); n > 0 && !st.Live && !st.Starting {
		if d, ok := p.graceFired("phantom-tasks:"+t.ID, InvProcessDriftGrace); ok {
			p.add(InvThreadPhantomTasks, t, "runningTasks=%d agent.live=false for=%s", n, d.Round(time.Second))
		}
	}
	if st.Live && !st.TurnLive && !t.Running && st.BG > 0 && t.RunningTasks() == 0 {
		if d, ok := p.graceFired("ghost-bg:"+t.ID, InvProcessDriftGrace); ok {
			p.add(InvThreadPhantomTasks, t, "runningTasks=0 agent.bg=%d idle for=%s", st.BG, d.Round(time.Second))
		}
	}
}

func tickPhantomDecision(p *tickPass, it *tickItem) {
	t, st := it.t, it.agent
	if !p.hasAgentSnap {
		return
	}
	for _, dec := range t.Decisions {
		if dec.NeedsProcess() && (!st.Live || !slices.Contains(st.Asks, dec.ID)) {
			if d, ok := p.graceFired("phantom-dec:"+t.ID+":"+dec.ID, InvProcessDriftGrace); ok {
				p.add(InvThreadPhantomDecision, t, "decision=%s kind=%s agent.live=%t agent.asks=%d for=%s", dec.ID, dec.Kind, st.Live, len(st.Asks), d.Round(time.Second))
			}
		}
	}
}

func tickGhostDecision(p *tickPass, it *tickItem) {
	t, st := it.t, it.agent
	if !p.hasAgentSnap || !st.Live {
		return
	}
	for _, askID := range st.Asks {
		if !slices.ContainsFunc(t.Decisions, func(d core.Decision) bool { return d.ID == askID }) {
			if d, ok := p.graceFired("ghost-dec:"+t.ID+":"+askID, InvProcessDriftGrace); ok {
				p.add(InvThreadGhostDecision, t, "agent.ask=%s missing from engine decisions for=%s", askID, d.Round(time.Second))
			}
		}
	}
}

// tickPhantomOutbox: unread messages with no live process, or messages a
// live process does not hold.
func tickPhantomOutbox(p *tickPass, it *tickItem) {
	t, st := it.t, it.agent
	if !p.hasAgentSnap || t.MachineWait != nil {
		return
	}
	if len(t.Outbox) > 0 && !st.Live && !st.Starting {
		if d, ok := p.graceFired("phantom-outbox:"+t.ID, InvProcessDriftGrace); ok {
			p.add(InvThreadPhantomOutbox, t, "outbox=%d agent.live=false for=%s", len(t.Outbox), d.Round(time.Second))
		}
	}
	if st.Live {
		for _, m := range t.Outbox {
			if !slices.Contains(st.Outbox, m.ID) {
				if d, ok := p.graceFired("phantom-outbox-id:"+t.ID+":"+m.ID, InvProcessDriftGrace); ok {
					p.add(InvThreadPhantomOutbox, t, "outbox=%s state=%s missing from live agent outbox for=%s", m.ID, m.State, d.Round(time.Second))
				}
			}
		}
	}
}

func tickRunSilentStuck(p *tickPass, it *tickItem) {
	t, st := it.t, it.agent
	if !p.hasAgentSnap || !t.Running || !st.Live || !st.TurnLive || st.OpenTools != 0 || st.Answered || st.Judging != 0 || len(t.Decisions) != 0 || t.RunningTasks() != 0 || t.MachineWait != nil || t.Unresponsive != nil {
		return
	}
	since := st.LastOut
	if t.RunStartedAt != nil && t.RunStartedAt.After(since) {
		since = *t.RunStartedAt
	}
	if since.IsZero() {
		return
	}
	if d := p.now.Sub(since); d > InvRunSilentStuck && p.first("silent-run:"+t.ID+"@"+since.Format(time.RFC3339Nano)) {
		p.add(InvThreadRunSilentStuck, t, "silentFor=%s activity=%q", d.Round(time.Second), t.Activity)
	}
}

// pruneThreadInv drops per-thread invariant tracking entries for deleted,
// cold, or archived threads. Call without e.mu held.
func (e *Engine) pruneThreadInv(ids ...string) {
	if len(ids) == 0 {
		return
	}
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		delete(c.threadRing, id)
		delete(c.lastSend, id)
		delete(c.failRuns, id)
		delete(c.wakeStart, id)
		delete(c.wakeRuns, id)
		delete(c.summaryInRun, id)
		delete(c.thaws, id)
		delete(c.cycled, id)
	}
}

// pruneInvMaps removes stale time-windowed entries and drops per-thread
// invariant map entries whose threads are deleted, cold, or archived.
// Call without e.mu held (respects lock order: never takes inv.mu under e.mu).
func (e *Engine) pruneInvMaps(now time.Time) {
	c := &e.inv
	c.mu.Lock()
	for id, rec := range c.lastSend {
		if now.Sub(rec.at) > InvDuplicateSendWindow {
			delete(c.lastSend, id)
		}
	}
	for id, runs := range c.failRuns {
		runs = slices.DeleteFunc(runs, func(t time.Time) bool { return now.Sub(t) > InvFailureChurnWindow })
		if len(runs) == 0 {
			delete(c.failRuns, id)
		} else {
			c.failRuns[id] = runs
		}
	}
	for id, runs := range c.wakeRuns {
		runs = slices.DeleteFunc(runs, func(t time.Time) bool { return now.Sub(t) > InvSelfWakeWindow })
		if len(runs) == 0 {
			delete(c.wakeRuns, id)
		} else {
			c.wakeRuns[id] = runs
		}
	}
	for id, ts := range c.thaws {
		ts = slices.DeleteFunc(ts, func(t time.Time) bool { return now.Sub(t) >= InvCycleWindow })
		if len(ts) == 0 {
			delete(c.thaws, id)
		} else {
			c.thaws[id] = ts
		}
	}
	for id, at := range c.cycled {
		if now.Sub(at) >= InvCycleWindow {
			delete(c.cycled, id)
		}
	}
	candidates := map[string]struct{}{}
	for id := range c.threadRing {
		candidates[id] = struct{}{}
	}
	for id := range c.lastSend {
		candidates[id] = struct{}{}
	}
	for id := range c.failRuns {
		candidates[id] = struct{}{}
	}
	for id := range c.wakeStart {
		candidates[id] = struct{}{}
	}
	for id := range c.wakeRuns {
		candidates[id] = struct{}{}
	}
	for id := range c.summaryInRun {
		candidates[id] = struct{}{}
	}
	for id := range c.thaws {
		candidates[id] = struct{}{}
	}
	for id := range c.cycled {
		candidates[id] = struct{}{}
	}
	c.mu.Unlock()

	if len(candidates) == 0 {
		return
	}
	var drop []string
	e.mu.Lock()
	for id := range candidates {
		if t := e.threads[id]; t == nil || t.ArchivedAt != nil {
			drop = append(drop, id)
		}
	}
	e.mu.Unlock()
	e.pruneThreadInv(drop...)
}

// reportThreadViolations deduplicates identical episode violations within
// InvCardEvery and records each new violation.
func (e *Engine) reportThreadViolations(vs []violation, now time.Time) {
	if len(vs) == 0 {
		return
	}
	var emit []violation
	c := &e.inv
	c.mu.Lock()
	if c.once == nil {
		c.once = map[string]time.Time{}
	}
	for k, at := range c.once {
		if now.Sub(at) > InvCardEvery {
			delete(c.once, k)
		}
	}
	for _, v := range vs {
		key := "th:" + v.id + ":" + v.thread + ":" + v.evidence
		if _, seen := c.once[key]; seen {
			continue
		}
		c.once[key] = now
		emit = append(emit, v)
	}
	c.mu.Unlock()
	for _, v := range emit {
		e.violate(v, now)
	}
}

func stuckActionRun(t *core.Thread, now time.Time) string {
	check := func(where string, runs []core.ActionRun) string {
		for _, r := range runs {
			if r.Running && now.Sub(r.At) > InvActionRunStuck {
				return fmt.Sprintf("action=%s on=%s runningFor=%s", r.Action, where, now.Sub(r.At).Round(time.Minute))
			}
		}
		return ""
	}
	if s := check("thread", t.Runs); s != "" {
		return s
	}
	if t.Live != nil {
		if s := check("view", t.Live.Runs); s != "" {
			return s
		}
	}
	for i := range t.Changes {
		if s := check("change:"+t.Changes[i].ID, t.Changes[i].Runs); s != "" {
			return s
		}
	}
	return ""
}

func autoMergeFunc(m map[string]bool) func(string) bool {
	if len(m) == 0 {
		return nil
	}
	return func(repo string) bool { return m[core.RepoKey(repo)] }
}

func viewOrEmpty(v *core.View, threadID string) *core.View {
	if v == nil {
		return &core.View{User: core.Owner, Entity: threadID}
	}
	return core.CloneView(v)
}

// sameSet reports whether two sets of thread ids hold the same ids.
func sameSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}
