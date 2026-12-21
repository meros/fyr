package core

import (
	"encoding/json"
	"maps"
	"slices"
	"time"
)

// CloneThread is a structural deep copy of a thread, as stored.
// It avoids JSON round-trip overhead on the Engine.mu hot path while
// ensuring no pointers, slices, or maps are shared with the source.
func CloneThread(t *Thread) *Thread {
	if t == nil {
		return &Thread{}
	}
	c := *t
	c.slim = false
	c.Conversation = cloneConversation(t.Conversation)
	c.Decisions = cloneDecisions(t.Decisions)
	c.HeldAsks = cloneDecisions(t.HeldAsks)
	c.Kept = slices.Clone(t.Kept)
	c.NotYet = maps.Clone(t.NotYet)
	if t.Changes != nil {
		c.Changes = make([]Change, len(t.Changes))
		for i := range t.Changes {
			c.Changes[i] = cloneChangeVal(t.Changes[i])
		}
	}
	if t.Issues != nil {
		c.Issues = make([]Issue, len(t.Issues))
		for i := range t.Issues {
			c.Issues[i] = cloneIssue(t.Issues[i])
		}
	}
	c.Refs = slices.Clone(t.Refs)
	c.Actions = cloneActions(t.Actions)
	c.Live = cloneLiveView(t.Live)
	c.Settle = Settle{At: cloneTimePtr(t.Settle.At), Delivery: clonePtr(t.Settle.Delivery), Why: t.Settle.Why}
	c.SettleAsk = clonePtr(t.SettleAsk)
	if c.SettleAsk != nil {
		c.SettleAsk.Delivery = clonePtr(t.SettleAsk.Delivery)
	}
	c.PinnedAt = cloneTimePtr(t.PinnedAt)
	c.Rules = cloneRules(t.Rules)
	c.Feed = cloneFeed(t.Feed)
	c.ArchivedAt = cloneTimePtr(t.ArchivedAt)
	c.ShelvedAt = cloneTimePtr(t.ShelvedAt)
	c.GoalActs = slices.Clone(t.GoalActs)
	c.HandedOverFrom = clonePtr(t.HandedOverFrom)
	c.HandedOverTo = clonePtr(t.HandedOverTo)
	return &c
}

// CloneView is a structural deep copy of a user view (nil returns nil).
func CloneView(v *View) *View {
	if v == nil {
		return nil
	}
	c := *v
	c.Rules = cloneRules(v.Rules)
	c.ChangesLook = cloneChangesLook(v.ChangesLook)
	return &c
}

func cloneView(v *View) *View { return CloneView(v) }

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneTimePtr(p *time.Time) *time.Time { return clonePtr(p) }

func cloneConversation(cv Conversation) Conversation {
	cv.Starting = cloneTimePtr(cv.Starting)
	cv.RunStartedAt = cloneTimePtr(cv.RunStartedAt)
	if cv.Tasks != nil {
		tasks := make([]Task, len(cv.Tasks))
		for i := range cv.Tasks {
			tk := cv.Tasks[i]
			tk.StartedAt = cloneTimePtr(tk.StartedAt)
			tk.QuietSince = cloneTimePtr(tk.QuietSince)
			tk.ReportDue = cloneTimePtr(tk.ReportDue)
			tasks[i] = tk
		}
		cv.Tasks = tasks
	}
	cv.Plan = slices.Clone(cv.Plan)
	cv.Failure = clonePtr(cv.Failure)
	cv.MessageLostAt = cloneTimePtr(cv.MessageLostAt)
	cv.QuotaResumedAt = cloneTimePtr(cv.QuotaResumedAt)
	cv.QuotaOut = clonePtr(cv.QuotaOut)
	if cv.Held != nil {
		held := make([]HeldMsg, len(cv.Held))
		for i := range cv.Held {
			h := cv.Held[i]
			h.Images = slices.Clone(h.Images)
			h.Attachments = slices.Clone(h.Attachments)
			held[i] = h
		}
		cv.Held = held
	}
	cv.FallbackVisited = slices.Clone(cv.FallbackVisited)
	cv.OverloadRetriedAt = cloneTimePtr(cv.OverloadRetriedAt)
	cv.RunEndedAt = cloneTimePtr(cv.RunEndedAt)
	if cv.Outbox != nil {
		outbox := make([]OutMsg, len(cv.Outbox))
		for i := range cv.Outbox {
			m := cv.Outbox[i]
			m.Attachments = slices.Clone(m.Attachments)
			outbox[i] = m
		}
		cv.Outbox = outbox
	}
	cv.Unresponsive = clonePtr(cv.Unresponsive)
	cv.MachineWait = clonePtr(cv.MachineWait)
	cv.GateHold = clonePtr(cv.GateHold)
	if cv.Frozen != nil {
		f := *cv.Frozen
		f.Keys = slices.Clone(f.Keys)
		cv.Frozen = &f
	}
	if cv.Handover != nil {
		h := *cv.Handover
		h.Effort = clonePtr(h.Effort)
		cv.Handover = &h
	}
	cv.ProgressAt = cloneTimePtr(cv.ProgressAt)
	cv.NoProgress = clonePtr(cv.NoProgress)
	return cv
}

func cloneDecisions(ds []Decision) []Decision {
	if ds == nil {
		return nil
	}
	out := make([]Decision, len(ds))
	for i := range ds {
		d := ds[i]
		if d.Questions != nil {
			qs := make([]Question, len(d.Questions))
			for j := range d.Questions {
				q := d.Questions[j]
				q.Options = slices.Clone(q.Options)
				qs[j] = q
			}
			d.Questions = qs
		}
		d.Input = cloneAny(d.Input)
		d.Shape = clonePtr(d.Shape)
		d.Effect = cloneEffectReq(d.Effect)
		out[i] = d
	}
	return out
}

func cloneEffectReq(r *EffectReq) *EffectReq {
	if r == nil {
		return nil
	}
	c := *r
	c.Args = cloneAnyMap(r.Args)
	if r.Brief != nil {
		b := *r.Brief
		b.LookAt = slices.Clone(r.Brief.LookAt)
		b.Verified = slices.Clone(r.Brief.Verified)
		b.Evidence = slices.Clone(r.Brief.Evidence)
		c.Brief = &b
	}
	if r.Facts != nil {
		f := *r.Facts
		f.Kinds = slices.Clone(r.Facts.Kinds)
		f.Sensitive = slices.Clone(r.Facts.Sensitive)
		c.Facts = &f
	}
	return &c
}

func cloneChangeVal(ch Change) Change {
	ch.Targets = slices.Clone(ch.Targets)
	ch.Revisions = slices.Clone(ch.Revisions)
	ch.Conditions = slices.Clone(ch.Conditions)
	ch.Evidence = slices.Clone(ch.Evidence)
	ch.After = slices.Clone(ch.After)
	ch.TrainFresh = clonePtr(ch.TrainFresh)
	ch.PR = clonePR(ch.PR)
	ch.Actions = cloneActions(ch.Actions)
	ch.Annotations = slices.Clone(ch.Annotations)
	ch.LandedAt = cloneTimePtr(ch.LandedAt)
	ch.Staged = slices.Clone(ch.Staged)
	ch.Aliases = slices.Clone(ch.Aliases)
	ch.Workspace = clonePtr(ch.Workspace)
	ch.Parked = clonePtr(ch.Parked)
	ch.Done = clonePtr(ch.Done)
	ch.TouchedAt = cloneTimePtr(ch.TouchedAt)
	ch.AutoApproved = clonePtr(ch.AutoApproved)
	ch.Merging = clonePtr(ch.Merging)
	ch.SettleOnLand = clonePtr(ch.SettleOnLand)
	ch.ThenOnLand = clonePtr(ch.ThenOnLand)
	return ch
}

func clonePR(p *PR) *PR {
	if p == nil {
		return nil
	}
	c := *p
	c.CheckedAt = cloneTimePtr(p.CheckedAt)
	c.MergedAt = cloneTimePtr(p.MergedAt)
	c.Annotations = nil // json:"-", not stored on PR
	c.InDefault = clonePtr(p.InDefault)
	c.FailedChecks = slices.Clone(p.FailedChecks)
	c.Rules = slices.Clone(p.Rules)
	c.MissingChecks = slices.Clone(p.MissingChecks)
	c.Closes = nil // json:"-", not stored on PR
	c.MainAt = cloneTimePtr(p.MainAt)
	c.CIAt = cloneTimePtr(p.CIAt)
	return &c
}

func cloneActions(a Actions) Actions {
	if a.Offers != nil {
		offers := make([]ActionSpec, len(a.Offers))
		for i := range a.Offers {
			o := a.Offers[i]
			o.Argv = slices.Clone(o.Argv)
			o.When = slices.Clone(o.When)
			offers[i] = o
		}
		a.Offers = offers
	}
	if a.Runs != nil {
		runs := make([]ActionRun, len(a.Runs))
		for i := range a.Runs {
			r := a.Runs[i]
			r.EndedAt = cloneTimePtr(r.EndedAt)
			runs[i] = r
		}
		a.Runs = runs
	}
	return a
}

func cloneIssue(is Issue) Issue {
	is.CheckedAt = cloneTimePtr(is.CheckedAt)
	return is
}

func cloneLiveView(lv *LiveView) *LiveView {
	if lv == nil {
		return nil
	}
	c := *lv
	c.State = cloneAnyMap(lv.State)
	c.Actions = cloneActions(lv.Actions)
	return &c
}

func cloneRules(rs []Rule) []Rule {
	if rs == nil {
		return nil
	}
	out := make([]Rule, len(rs))
	for i := range rs {
		r := rs[i]
		r.When = cloneWhen(r.When)
		r.Then = Then{Kind: r.Then.Kind, Args: cloneAnyMap(r.Then.Args)}
		r.SuspendedBy = slices.Clone(r.SuspendedBy)
		r.Armed = maps.Clone(r.Armed)
		r.RetryAt = cloneTimePtr(r.RetryAt)
		r.Observe = clonePtr(r.Observe)
		out[i] = r
	}
	return out
}

func cloneWhen(w When) When {
	w.At = cloneTimePtr(w.At)
	if w.Any != nil {
		anyW := make([]When, len(w.Any))
		for i := range w.Any {
			anyW[i] = cloneWhen(w.Any[i])
		}
		w.Any = anyW
	}
	if w.All != nil {
		allW := make([]When, len(w.All))
		for i := range w.All {
			allW[i] = cloneWhen(w.All[i])
		}
		w.All = allW
	}
	if w.Not != nil {
		n := cloneWhen(*w.Not)
		w.Not = &n
	}
	return w
}

func cloneFeed(f Feed) Feed {
	if f.Queue != nil {
		q := make([]Notice, len(f.Queue))
		for i := range f.Queue {
			n := f.Queue[i]
			n.States = slices.Clone(n.States)
			n.said, n.state = "", "" // transient, not stored
			q[i] = n
		}
		f.Queue = q
	}
	f.Told = maps.Clone(f.Told)
	f.Said = maps.Clone(f.Said)
	f.Woke = slices.Clone(f.Woke)
	return f
}

func cloneChangesLook(l *ChangesLook) *ChangesLook {
	if l == nil {
		return nil
	}
	c := *l
	c.Files = maps.Clone(l.Files)
	c.Viewed = maps.Clone(l.Viewed)
	return &c
}

func cloneAnyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneAny(v)
	}
	return out
}

func cloneAny(v any) any {
	switch x := v.(type) {
	case nil, bool, string,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64,
		time.Time, time.Duration:
		return x
	case map[string]any:
		return cloneAnyMap(x)
	case Args:
		return Args(cloneAnyMap(map[string]any(x)))
	case []any:
		if x == nil {
			return []any(nil)
		}
		out := make([]any, len(x))
		for i := range x {
			out[i] = cloneAny(x[i])
		}
		return out
	case []string:
		return slices.Clone(x)
	case json.RawMessage:
		return slices.Clone(x)
	case []byte:
		return slices.Clone(x)
	default:
		// Fallback for uncommon composite values inside any (e.g. typed structs/slices).
		b, err := json.Marshal(v)
		if err != nil {
			return v
		}
		var out any
		if err := json.Unmarshal(b, &out); err != nil {
			return v
		}
		return out
	}
}
