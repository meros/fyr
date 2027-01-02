package core

import "time"

// The steps after a kind's Reduce. ReduceIn runs them in
// this order, in the same records and the same transaction; each reads what
// the steps before it left. The order is the contract: a step's Why says
// which step it must follow and why. after_test.go pins the order, so a
// move is a deliberate edit of both.

// afterPass is what a step reads and changes: the thread and view after the
// kind's Reduce, the thread before it, the Input, the clock and the Result
// the steps add to.
type afterPass struct {
	env    Env
	before *Thread
	t      *Thread
	v      *View
	in     Input
	now    time.Time
	res    *Result
}

func (p *afterPass) events(evs ...Event)  { p.res.Events = append(p.res.Events, evs...) }
func (p *afterPass) effects(fx ...Effect) { p.res.Effects = append(p.res.Effects, fx...) }
func (p *afterPass) result(r Result)      { p.events(r.Events...); p.effects(r.Effects...) }
func (p *afterPass) rec() Rec             { return Rec{T: p.t, V: p.v} }

// afterStep is one row: a name for the test, why it sits where it does, and
// the work.
type afterStep struct {
	Name string
	Why  string
	Run  func(p *afterPass)
}

// afterSteps is the post-reduce pipeline, in order.
var afterSteps = []afterStep{
	{"merge.stale", "first: a merge left in flight too long is dropped before anything reads the change's need (V0.merge-in-flight)",
		func(p *afterPass) { dropStaleMerging(p.t, p.now) }},
	{"branch.rebind", "before branch.stale and merge.gate: an accepted async branch update whose new head was observed rebinds its merge ask before expiry or head-moved close (V0.stale-branch-update)",
		func(p *afterPass) { p.events(rebindAcceptedBranchUpdate(p.t, p.now)...) }},
	{"branch.stale", "with merge.stale: an in-flight branch update left too long is cleared before merge.gate reads it (V0.stale-branch-update)",
		func(p *afterPass) { dropStaleBranchUpdate(p.t, p.now) }},
	{"merge.mark", "after merge.stale, before the rules: a merge this Input started is in flight for everything below (V0.merge-in-flight)",
		func(p *afterPass) { markMerging(p.t, p.res.Effects, p.now) }},
	{"file", "before the rules: the thread lands in its project before they read it (V0.review-correctness (2))",
		func(p *afterPass) { p.env.file(p.t) }},
	{"void.ended", "before the rules and retries: an ask on an ended change or closed PR is void, and quota.continue, overload.retry and held.release act only with no open ask (0024 §5)",
		func(p *afterPass) { p.events(voidAsks(p.t)...) }},
	{"unpark", "before the rules: a change that moved since Not now is back before they read its need (V0.84 (3))",
		func(p *afterPass) { unparkStale(p.t) }},
	{"then.live", "before the rules: a then watch whose change went live without its stage says so when it fires (V0.then-stage-live)",
		func(p *afterPass) { thenLiveUnseen(p.t) }},
	{"rules", "after the facts above: the Rules this Input made true fire now, in the same transaction (#46)",
		func(p *afterPass) { p.result(EvalRules(p.rec(), p.now)) }},
	{"quota.continue", "after the rules: a quota wait at its reset + buffer clears the failure and wakes the agent (V0.quota-auto-continue)",
		func(p *afterPass) { p.events(quotaContinueAfter(p.t, p.in, p.now)...) }},
	{"overload.retry", "after quota.continue: the same for a passing provider failure, at its next retry (V0.overload-retry)",
		func(p *afterPass) { p.events(overloadRetryAfter(p.t, p.in, p.now)...) }},
	{"goal.restart", "with the retries, before stopped and notices: a run whose process died starts again by its goal's rule (V0.goal-rules)",
		func(p *afterPass) { p.events(goalRestart(p.env.Goal, p.before, p.t, p.in, p.now)...) }},
	{"held.release", "after the retries: the owner's kept messages go at the account's reset (V0.quota-account-out)",
		func(p *afterPass) {
			ev, fx := heldReleaseAfter(p.t, p.in, p.now)
			p.events(ev...)
			p.effects(fx...)
		}},
	{"done", "after the rules: a rule can end a change (a deploy watch's end), so touchedAt and the done marks follow them (V0.98)",
		func(p *afterPass) { markDone(p.before, p.t, p.now) }},
	{"void.done", "after done: an ask on a change this reduce marked done is void too; void.ended could not see it, as the mark did not exist yet (V0.101)",
		func(p *afterPass) { p.events(voidAsks(p.t)...) }},
	{"merge.gate", "after void.done: merge asks open on green CI and close on red, among the asks still standing (V0.136)",
		func(p *afterPass) { p.events(gateMergeAsks(p.t, p.now)...) }},
	{"settle.land", "after done and merge.gate: a landed change does what its settle intent says; a merge that will not happen drops it (V0.merge-settle)",
		func(p *afterPass) { p.events(settleOnLand(p.t, p.now)...) }},
	{"then.land", "with settle.land: a landed change arms the agent's watch on the stage it named; a merge that will not happen drops the word (V0.merge-then-stage)",
		func(p *afterPass) { p.events(armThenOnLand(p.t, p.now)...) }},
	{"after.land", "with settle.land and then.land: a landed, ended, dismissed or no-longer-merging change clears its after-merge note (V0.merge-post-intent)",
		func(p *afterPass) { dropAfterOnLand(p.t) }},
	{"stopped", "after the asks settle: Stopped reads the open asks and the failure's 5 minutes at every reduce (V0.101)",
		func(p *afterPass) { p.t.Stopped = stoppedNow(p.t, p.now) }},
	{"noprogress", "after stopped, before notices: a live run's silence is an event the notices read (V0.no-progress)",
		func(p *afterPass) { p.events(noProgressAfter(p.before, p.t, p.in, p.now)...) }},
	{"report.lost", "before notices: a subagent's report that will not come (V0.stall-on-row (2))",
		func(p *afterPass) { p.events(reportLostAfter(p.t, p.now)...) }},
	{"split", "before notices: a thread that grows past one topic is told once (V0.thread-focus), and a lead at its first own change (V0.lead-hands-over)",
		func(p *afterPass) { p.events(splitAfter(p.env.Goal, p.before, p.t)...) }},
	{"stop.ask", "before notices, after everything that arms a wait: an agent that stopped and named none is asked once (V0.hold-and-stopped)",
		func(p *afterPass) { p.events(stopAskAfter(p.env.Goal, p.before, p.t, p.in, p.now)...) }},
	{"notices", "after every event above: the notice rules project this reduce into the agent feed (#47)",
		func(p *afterPass) {
			fx, evs := project(Reduced{Before: p.before, After: p.t, In: p.in, Events: p.res.Events, Now: p.now})
			p.effects(fx...)
			p.events(evs...)
		}},
	{"kept.release", "after notices: another thread's kept message reaches the agent after what told it the owner's answer, and before wake.done and settle.done read the run it starts (V0.kept-sends)",
		func(p *afterPass) {
			ev, fx := keptReleaseAfter(p.t, p.v, p.now)
			p.events(ev...)
			p.effects(fx...)
		}},
	{"wake.done", "after notices: the snooze until work is done reads all of the above (V0.185)",
		func(p *afterPass) { p.result(wakeWhenDone(p.rec(), p.in, p.now)) }},
	{"settle.done", "after wake.done: so does settle when done (V0.203)",
		func(p *afterPass) { p.result(settleWhenWorkDone(p.rec(), p.in, p.now)) }},
	{"settle.goal", "after settle.done, for the same reason: the goal's rule settles a thread whose agent is done (V0.goal-rules)",
		func(p *afterPass) { p.events(goalSettle(p.env.Goal, p.rec(), p.in, p.now)...) }},
	{"settle.delivered", "after settle.goal: a delivery on a project that settles settles the thread once nothing waits (V0.delivered); the goal's rule had its turn first",
		func(p *afterPass) { p.events(settleDelivered(p.rec(), p.in, p.now)...) }},
	{"merge.text", "after settle.done: so does a merge asked in text (V0.settle-merge-fixes (1))",
		func(p *afterPass) { p.effects(mergeTextAfter(p.before, p.t, p.in).Effects...) }},
	{"title.auto", "after the run is known: the first run and a clear goal ask for a title (V0.auto-title)",
		func(p *afterPass) { p.effects(titleAutoAfter(p.before, p.t, p.in, p.now)...) }},
	{"shelve.return", "last: new work brings a shelved thread back, so it reads every run and question the steps above opened (V0.project-archive)",
		func(p *afterPass) { p.events(returnShelved(p.t)...) }},
}

// runAfter runs afterSteps on one reduce.
func runAfter(p *afterPass) {
	for _, s := range afterSteps {
		s.Run(p)
	}
}
