package core

import (
	"slices"
	"time"
)

// Cold threads (V0.cold-threads-engine): a thread that settled or was
// archived long ago, with nothing armed, waiting or in flight, is kept in
// the host's memory as its row only; its full record stays in the store and
// is read back when it is opened or acted on.

// Cold reports that t, with the owner's view v, may be kept as its row only:
// it has been asleep (settled or archived) for after or longer at now, and
// nothing about it can move with time or wait on the host. after <= 0 is
// never: cold threads are off.
func Cold(t *Thread, v *View, now time.Time, after time.Duration) bool {
	if t == nil || after <= 0 || !t.Asleep() || t.slim {
		return false
	}
	since := t.Settle.At
	if a := t.ArchivedAt; a != nil && (since == nil || a.After(*since)) {
		since = a
	}
	cut := now.Add(-after)
	if since == nil || since.After(cut) || t.UpdatedAt.After(cut) {
		return false
	}
	// The board's Finished list and the home log cover the last after and
	// leave cold threads out: a change that landed, merged or was marked
	// done within it keeps its thread whole.
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.LandedAt != nil && c.LandedAt.After(cut) || c.Done != nil && c.Done.At.After(cut) ||
			c.PR != nil && c.PR.MergedAt != nil && c.PR.MergedAt.After(cut) {
			return false
		}
	}
	if t.PinnedAt != nil || t.SettleAsk != nil || t.ViewOn() {
		return false
	}
	// The run and everything the host holds for it.
	if t.Running || t.RunningTasks() > 0 || t.Starting != nil || t.SlotQueued ||
		t.Handover != nil || t.GateHold != nil || t.MachineWait != nil || t.Frozen != nil || t.Unresponsive != nil {
		return false
	}
	if q := t.QuotaOut; q != nil && q.Until.After(now) {
		return false
	}
	if QuotaStopped(t) {
		if r := QuotaReset(t.Failure); r != nil && r.After(now) {
			return false
		}
	}
	if len(t.Held) > 0 || len(t.Outbox) > 0 || len(t.Decisions) > 0 || len(t.HeldAsks) > 0 {
		return false
	}
	if slices.ContainsFunc(t.Offers, func(a ActionSpec) bool { return a.Request }) {
		return false
	}
	for i := range t.Changes {
		if c := &t.Changes[i]; c.Phase.InFlight() && !c.IsDone() {
			return false
		}
	}
	// Anything the clock or a poller would still act on: armed Rules and
	// wakes, the view's Rules, a held feed, the stop, quota, merge and
	// no-progress checks; the PRs and deploys the pollers read.
	if NextCheck(t, v, now) != nil || len(PRURLs(t, now)) > 0 || len(DeployWatches(t, now)) > 0 {
		return false
	}
	if u, _ := SnoozeOf(v); u != nil || (v != nil && len(v.Rules) > 0) {
		return false
	}
	return true
}

// Slim reports a cold thread's row (SlimThread): never reduced, stored or
// handed to a reduce.
func (t *Thread) Slim() bool { return t != nil && t.slim }

// SlimThread is the row of a cold thread: the fields the inbox row, the
// board, search and the host's scans across threads read (its changes
// trimmed to their identity, phase and PR). It is marked slim; CloneThread
// (a JSON round trip) drops the mark, so never clone a row and pass it on.
func SlimThread(t *Thread) *Thread {
	s := &Thread{
		ID: t.ID, Title: t.Title, TitleBy: t.TitleBy, TitleAuto: t.TitleAuto, Cwd: t.Cwd,
		ProjectID: t.ProjectID, ProjectManual: t.ProjectManual, Owner: t.Owner, Visibility: t.Visibility,
		Profile: t.Profile, Model: t.Model, Effort: t.Effort, SessionID: t.SessionID, Branch: t.Branch,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, ActivityAt: t.ActivityAt,
		MainChange: t.MainChange, Settle: t.Settle, PinnedAt: t.PinnedAt, ArchivedAt: t.ArchivedAt, ShelvedAt: t.ShelvedAt,
		Parent: t.Parent, HandedOverFrom: t.HandedOverFrom, HandedOverTo: t.HandedOverTo, NoGoalOffer: t.NoGoalOffer, GoalActs: t.GoalActs,
		Refs: slices.Clone(t.Refs), Issues: slices.Clone(t.Issues),
		slim: true,
	}
	s.Activity, s.ActivityKind, s.Summary, s.Subagents, s.Failure = t.Activity, t.ActivityKind, t.Summary, t.Subagents, t.Failure
	if len(t.Changes) > 0 {
		s.Changes = make([]Change, len(t.Changes))
		for i := range t.Changes {
			s.Changes[i] = slimChange(&t.Changes[i])
		}
	}
	return s
}

// slimChange is a change as a cold row keeps it.
func slimChange(c *Change) Change {
	out := Change{ID: c.ID, Key: c.Key, Kind: c.Kind, Title: c.Title, Targets: c.Targets, Branch: c.Branch, Phase: c.Phase,
		PhaseBy: c.PhaseBy, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, LandedAt: c.LandedAt, Observed: c.Observed,
		Done: c.Done, Dismissed: c.Dismissed}
	if w := c.Workspace; w != nil {
		out.Workspace = &Workspace{Path: w.Path, MadeByFyr: w.MadeByFyr}
	}
	if p := c.PR; p != nil {
		out.PR = &PR{URL: p.URL, Repo: p.Repo, Number: p.Number, Title: p.Title, State: p.State, Branch: p.Branch,
			Head: p.Head, MergeSHA: p.MergeSHA, MergedAt: p.MergedAt}
	}
	return out
}
