package core

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Settling (SPEC 13.1 `e` and `m`, V0.59 (7), #33, #46, V0.203). Settle
// settles now. A thread settles later only when a settle Rule was armed for
// it: its work is done, or a change reached a phase ("when merged" is the main change reaching landed). The owner and
// the agent may arm several; the first that fires settles the thread, and
// settling clears them all. Each settle Rule also waits for idle: a
// condition that holds while a run is live waits for the run to end, so a
// working thread is never hidden, and a failed run keeps the thread in the
// inbox until it is dismissed or retried.

// Settle is when the thread settled. What settles it are its settle Rules.
type Settle struct {
	At *time.Time `json:"at,omitempty"`
	// Delivery and Why are what the agent delivered when Fyr settled the
	// thread on its word (V0.delivered); the settled row says so.
	Delivery *Delivery `json:"delivery,omitempty"`
	Why      string    `json:"why,omitempty"`
}

const settleDoneRule = "settle:done"

// settleRule is a settle Rule: when w holds and the thread is idle, it
// settles.
func settleRule(id, about string, w When, by string, also ...When) Rule {
	return Rule{ID: id, Purpose: PurposeSettle, About: about, When: All(append([]When{w, {Kind: WhenIdle}}, also...)...),
		Then: Then{Kind: KindRuleSettle}, After: AfterDisarm, CreatedBy: by}
}

// SettleDoneIdle is why "settle when done" is off on a thread with nothing
// left to wait for: Settle does it now.
const SettleDoneIdle = "Nothing to wait for"

// SettleWhenDone arms "settle when the work is done" (V0.203, WorkDone).
func SettleWhenDone(t *Thread, by string, now time.Time) {
	ArmRule(t, settleRule(settleDoneRule, "", When{Kind: WhenWorkDone}, by), now)
}

// WorkDoneAt reports that nothing is left on the thread at now (V0.203): no
// work goes on, nothing waits for the owner, and no PR is open. The thread's
// own settle Rules do not count as work: they are what waits for this
// (V0.quota-wait: a quota wait ends at its reset).
func WorkDoneAt(t *Thread, now time.Time) bool {
	// V0.settle-keeps-wake: a wake-up SettleWakeAhead or more ahead is not
	// work going on either: it stays armed while the thread is settled.
	counts := func(r Rule) bool { return r.Purpose != PurposeSettle && !farWake(r, now) }
	if NeedsOwnerNowAt(t, now) || workGoing(t, counts, now) {
		return false
	}
	return !OpenPR(t) && !OpenBranch(t)
}

// OpenBranch reports a change of the thread with no PR whose branch has
// commits of its own that git has not shown on its base: it follows a host
// record still in flight (V0.local-merge-landed (4)). In a project that
// merges without PRs it is what an open PR is elsewhere. The agent's own
// landed does not end it; the owner's done, dismiss or end does, and so does
// the agent's abandon.
func OpenBranch(t *Thread) bool {
	return slices.ContainsFunc(t.Changes, func(c Change) bool { return c.openBranch(t) })
}

func (c *Change) openBranch(t *Thread) bool {
	if c.PR != nil || c.Observed == "" || c.Dismissed || c.IsDone() || c.Phase.Ended() {
		return false
	}
	if c.Phase.Reached(PhaseLanded) && c.PhaseBy != ByAgent {
		return false
	}
	i := slices.IndexFunc(t.Refs, func(x Ref) bool { return x.ID == c.Observed })
	return i >= 0 && !t.Refs[i].Ended
}

// OpenPR reports a PR of the thread that is open and still counts
// (Change.OpenPR).
func OpenPR(t *Thread) bool {
	return slices.ContainsFunc(t.Changes, func(c Change) bool { return c.OpenPR() })
}

// OpenPR is the one predicate of a PR that counts as open
// (V0.one-predicate (1)): GitHub shows it open, and the owner has not
// dismissed it, marked it done or ended it.
func (c *Change) OpenPR() bool {
	return c.PR.Open() && !c.Dismissed && !c.IsDone() && !c.Phase.Ended()
}

// PRWaitsOnCI reports an open PR (OpenPR) whose checks Fyr read as running.
// A PR never read waits on nothing: a repo with no CI, or one Fyr cannot
// read, must not wait for ever (V0.one-predicate (1)).
func (c *Change) PRWaitsOnCI() bool {
	return c.OpenPR() && c.PR.CIRunning() && c.PR.CheckedAt != nil
}

// CIRunning reports checks still going on the PR's head: pending, or failed
// while others still run (V0.ci-failed-still-running). A red check does not
// end the head's CI: a fix job, or a slower check, may still change it.
func (p *PR) CIRunning() bool {
	return p.Checks == ChecksPending || (p.Checks == ChecksFail && p.ChecksDone < p.ChecksTotal)
}

// settleWhenWorkDone fires the thread's Rules that read workDone (the
// owner's "settle when done" among them) when they hold: due skips every
// such Rule, so this takes each one (V0.one-predicate (2)). It runs last in
// Reduce, as wakeWhenDone does: what ends the work is read only after the
// merge asks are gated and the agent's notices are queued. A feed.take is
// skipped: the notice has left the queue and its turn has not begun.
func settleWhenWorkDone(r Rec, in Input, now time.Time) Result {
	var res Result
	if in.Kind == KindFeedTake {
		return res
	}
	var ids []string
	for _, x := range r.T.Rules {
		if x.When.doneBound() {
			ids = append(ids, x.ID)
		}
	}
	for _, id := range ids {
		// A firing may change the Rules (settle drops the settle Rules).
		x := FindRule(r.T, id)
		if x == nil {
			continue
		}
		suspend(x, r.T, now)
		if x.Status == RuleArmed && (x.RetryAt == nil || !now.Before(*x.RetryAt)) && x.When.eval(r.T, x.Armed, now) == yes {
			fire(r, x.ID, false, now, &res)
		}
	}
	return res
}

// SettleWhenReached arms "settle when the change reaches phase", replacing
// the one on the same change.
func SettleWhenReached(t *Thread, changeID string, phase Phase, by string, now time.Time) {
	ArmRule(t, settleRule("settle:"+changeID, changeID, When{Kind: WhenReached, Change: changeID, Phase: phase}, by), now)
}

// SettleWhenMerged arms "settle when merged" (SPEC 13.1 `m`, #32): the
// thread settles when its main change lands and no other PR of the thread
// is open (V0.settle-merge-fixes (2)). It reports false when the thread has
// no open main PR.
func SettleWhenMerged(t *Thread, by string, now time.Time) bool {
	c := OpenMain(t)
	if c == nil {
		return false
	}
	ArmRule(t, settleRule("settle:"+c.ID, c.ID, When{Kind: WhenReached, Change: c.ID, Phase: PhaseLanded}, by, When{Kind: WhenNoOpenPR}), now)
	return true
}

// settleNow settles the thread and clears every settle Rule and the pin
// (V0.104).
func settleNow(t *Thread, now time.Time) {
	t.Settle = Settle{At: &now}
	if a := t.SettleAsk; a != nil { // V0.delivered: the settled row keeps what was delivered
		t.Settle.Delivery, t.Settle.Why = a.Delivery, a.Why
	}
	t.Starting = nil
	t.MachineWait = nil
	t.GateHold = nil
	t.Frozen = nil
	t.PinnedAt = nil
	t.SettleAsk = nil
	t.Plan = nil // V0.agent-plan: the work it listed is done
	DropSettleRules(t)
}

// DropSettleRules disarms every settle Rule, the agent's too.
func DropSettleRules(t *Thread) {
	DropRules(t, func(r Rule) bool { return r.Purpose == PurposeSettle })
}

// dropSettleDone disarms "when done": it was for the run that ended or the
// one a message replaces.
func dropSettleDone(t *Thread) {
	DropRules(t, func(r Rule) bool { return r.ID == settleDoneRule })
}

// autoSettle is a settle Rule that the owner did not arm: the agent's
// watch (once also settle_when), or Fyr's own. It never fires while the thread is
// pinned, and unpin drops it (V0.106). The owner's Settle, now or deferred
// (when done, when merged), is the owner's press and still fires.
func autoSettle(r Rule) bool { return r.Purpose == PurposeSettle && r.CreatedBy != ByOwner }

// DropAutoSettle disarms the settle Rules the owner did not arm (V0.106).
// The agent's auto delivery waited for the pin too: it becomes the
// owner's Settle chip (V0.delivered), so the word is not lost.
func DropAutoSettle(t *Thread) {
	DropRules(t, autoSettle)
	if t.SettleAsk != nil {
		t.SettleAsk.Auto = false
	}
}

// settlesWhenDoneByOwner reports a "settle when done" that will fire: the
// owner's, or anyone's on a thread that is not pinned (V0.106).
func settlesWhenDoneByOwner(t *Thread) bool {
	r := FindRule(t, settleDoneRule)
	return r != nil && (t.PinnedAt == nil || !autoSettle(*r))
}

// Settling reports an armed settle Rule.
func Settling(t *Thread) bool { return len(RulesOf(t, PurposeSettle)) > 0 }

// SettlesWhenDone reports an armed "settle when done", or the agent's
// delivery that Fyr settles once nothing waits (V0.delivered).
func SettlesWhenDone(t *Thread) bool {
	return FindRule(t, settleDoneRule) != nil || (t.SettleAsk != nil && t.SettleAsk.Auto)
}

// SettleOn is a change settle Rule as clients read it (settleWhen).
type SettleOn struct {
	Kind   string `json:"kind"`
	Change string `json:"change"`
	Phase  Phase  `json:"phase"`
}

// reached is the change and phase of a change settle Rule.
func (r Rule) reached() (SettleOn, bool) {
	if r.Purpose != PurposeSettle || len(r.When.All) == 0 || r.When.All[0].Kind != WhenReached {
		return SettleOn{}, false
	}
	w := r.When.All[0]
	return SettleOn{Kind: "change", Change: w.Change, Phase: w.Phase}, true
}

// SettlesWhenMerged reports that the thread settles when its main PR merges.
func SettlesWhenMerged(t *Thread) bool {
	m := t.Main()
	return m != nil && slices.ContainsFunc(t.Rules, func(r Rule) bool {
		s, ok := r.reached()
		return ok && s.Phase == PhaseLanded && FindChange(t, s.Change) == m
	})
}

// SettleWhenChange is the armed change settle Rule a client shows, the one
// that is not "when merged" first, or nil.
func SettleWhenChange(t *Thread) *SettleOn {
	var first *SettleOn
	m := t.Main()
	for _, r := range t.Rules {
		s, ok := r.reached()
		if !ok {
			continue
		}
		if m == nil || s.Phase != PhaseLanded || FindChange(t, s.Change) != m {
			return &s
		}
		if first == nil {
			first = &s
		}
	}
	return first
}

// SettleAsk is the agent's word that its work is done (V0.settle-request):
// when it said so, why, and what it delivered (V0.delivered).
type SettleAsk struct {
	At  time.Time `json:"at"`
	Why string    `json:"why,omitempty"`
	// Goal is the goal whose settle rule covered the thread when the agent
	// asked (V0.goal-rules, goalSettle).
	Goal string `json:"goal,omitempty"`
	// Delivery is what the agent delivered and where; nil for a word that
	// names none (an older agent): that one only ever offers the chip.
	Delivery *Delivery `json:"delivery,omitempty"`
	// Auto: the project settles on the agent's word, so Fyr settles the
	// thread itself once nothing waits (settleDelivered) and the owner sees
	// no offer.
	Auto bool `json:"auto,omitempty"`
}

// SettleAskAuto and SettleAskShown are reduceSettleRequest's replies.
const (
	SettleAskAuto  = "auto"
	SettleAskShown = "shown"
)

// reduceSettleRequest is the agent's settle_request (V0.settle-request,
// V0.delivered): its work is delivered and nothing it asked waits. args.kind
// and args.ref say what and where; core checks what it can read (a landed
// change, a Run card's exit) and the engine passes the host's proof for the
// rest. On a project that settles on request (args.auto, which the engine
// reads from the project) Fyr settles the thread once nothing waits;
// otherwise the owner sees a Settle chip. A word without a kind only
// offers the chip.
func reduceSettleRequest(r Rec, in Input, now time.Time) (Result, error) {
	a := mapArgs(in)
	t := r.T
	if t.ArchivedAt != nil {
		return Result{}, reject(RejectUnavailable, "the thread is archived")
	}
	if t.Settle.At != nil {
		return Result{}, errors.New("the thread is already settled")
	}
	var d *Delivery
	if k := DeliveryKind(a.trimmed("kind")); k != "" {
		if !k.Valid() {
			return Result{}, reject(RejectBadArgs, "kind must be one of %s; open-ended work has none: do not call settle_request", strings.Join(Names(deliveryKinds), ", "))
		}
		d = &Delivery{Kind: k, Ref: TruncHead(a.trimmed("ref"), 300), Proof: TruncHead(a.trimmed("proof"), 200)}
		if err := checkDelivery(t, d); err != nil {
			return Result{}, err
		}
	}
	goal := ""
	if settlesByGoal(r.G, t) {
		goal = r.G.ID
	}
	auto, _ := a["auto"].(bool)
	deliver(t, a.trimmed("why"), d, auto && goal == "", goal, now)
	if t.SettleAsk.Auto || goal != "" {
		return Result{Reply: SettleAskAuto}, nil
	}
	return Result{Reply: SettleAskShown}, nil
}

// keepsSettled reports a wake-up that settling does not suspend
// (V0.settle-keeps-wake, SPEC 7.4): the agent's or the owner's watch on a
// time or a quota reset that notifies. It has a time, so the owner sees on
// the settled row when the thread comes back and can cancel it there; a
// watch on a change or a run has none and still waits while settled.
func keepsSettled(r Rule) bool {
	return r.Purpose == PurposeWatch && (r.CreatedBy == ByAgent || r.CreatedBy == ByOwner) && r.Then.Kind == KindRuleNotify &&
		(r.When.Kind == WhenAt || r.When.Kind == WhenQuota) && r.When.At != nil
}

// farWake reports an armed wake-up SettleWakeAhead or more after now: the
// thread may settle with it (V0.settle-keeps-wake).
func farWake(r Rule, now time.Time) bool {
	return keepsSettled(r) && r.Status == RuleArmed && !r.When.At.Before(now.Add(SettleWakeAhead))
}

// SettleWakeAhead is how far ahead a wake-up must be for the thread to
// settle with it armed (V0.settle-keeps-wake): a nearer one is work still
// going on.
const SettleWakeAhead = 4 * time.Hour

// SettledWakeLate is how late a wake-up may fire on a settled thread
// (V0.settled-overdue-wake): one whose time passed longer ago (the host was
// down, or it was suspended by an older rule) is dropped, not fired, so it
// never brings back a thread the owner settled.
const SettledWakeLate = time.Hour

// EventRuleDropped is a Rule Fyr removed without firing it, with why.
const EventRuleDropped = "rule.dropped"

// dropOverdueWakes removes the wake-ups of a settled thread whose time passed
// more than SettledWakeLate ago (V0.settled-overdue-wake), before any Rule is
// resumed or evaluated: they would fire at once and unsettle the thread. That
// covers a host that was down when one came due and a wake suspended by
// settle under the rule before V0.settle-keeps-wake. Each drop is an event
// the agent reads at its next run (notice watch.dropped); it wakes nothing.
func dropOverdueWakes(t *Thread, now time.Time) []Event {
	if t.Settle.At == nil {
		return nil
	}
	var evs []Event
	DropRules(t, func(x Rule) bool {
		if !keepsSettled(x) || now.Sub(*x.When.At) <= SettledWakeLate {
			return false
		}
		note, _ := x.Then.Args["note"].(string)
		evs = append(evs, Event{EventRuleDropped, map[string]any{"rule": x.ID, "by": x.CreatedBy, "at": *x.When.At, "note": note,
			"reason": "came due while the thread was settled"}})
		return true
	})
	return evs
}
