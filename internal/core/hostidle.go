package core

import (
	"slices"
	"time"
)

// A watch can wait for the host to be calm (V0.watch-host-idle):
// {kind: "hostIdle", ms}, armed by the agent with then notify. What calm
// means is the host's policy (guard.HostCalm); the engine measures it on
// each tick, and when the host has been calm for a watch's ms it wakes one
// waiting thread with KindHostCalm, which stores the HostCalm fact on the
// thread. The Condition is anchored on that fact: a grant after the watch
// was armed, for a calm spell at least as long as it asks, makes it true.
// One grant goes to one thread at a time, so the work one thread starts is
// seen before the next is woken.

// KindHostCalm is the host's grant of a calm spell to one waiting thread.
const KindHostCalm = "host.calm"

// KindCalmFirst is the owner's Move first on the thread's wait in the calm
// line (host.calmLine, V0.calm-line-view).
const KindCalmFirst = "calm.first"

// HostIdleMin and HostIdleMax bound a watch's ms: under a minute the calm is
// a pause between commands, over a day it is no longer a wait for calm.
const (
	HostIdleMin = int64(30 * time.Second / time.Millisecond)
	HostIdleMax = int64(24 * time.Hour / time.Millisecond)
)

// HostIdleDefault is the ms of a watch that says what the calm is for and
// gives none.
const HostIdleDefault = int64(90 * time.Second / time.Millisecond)

// CalmStart is a hostIdle watch's `for` that begins work which makes load
// (V0.calm-line): it waits for the charger unless onBattery, and all such
// starts on the host share one limit (internal/calmline).
const CalmStart = "start"

// HostCalmFact is the host's last grant of a calm spell to the thread: when,
// how long the host had been calm then (ms), and what for (the watch's For).
type HostCalmFact struct {
	At   time.Time `json:"at"`
	For  int64     `json:"for"`
	Kind string    `json:"kind,omitempty"`
	// Until is the end of the quiet turn the grant gives (CalmQuiet).
	Until *time.Time `json:"until,omitempty"`
	// Starts are the thread's grants of the kind start, newest last, those
	// of the last calmStartsKept: the host counts the work each began.
	Starts []time.Time `json:"starts,omitempty"`
}

// calmStartsKept is how long a start's grant is kept on the thread; the line
// counts one no longer than this (calmline.StartMax).
const calmStartsKept = 2 * time.Hour

func cloneHostCalm(f *HostCalmFact) *HostCalmFact {
	c := clonePtr(f)
	if c != nil {
		c.Starts, c.Until = slices.Clone(f.Starts), cloneTimePtr(f.Until)
	}
	return c
}

// HostIdleWait is a thread's armed wait for a calm host of one kind (For), as
// the engine reads it to choose whom to wake: the shortest calm it asks for,
// since when it has waited, and whether it may end on battery.
type HostIdleWait struct {
	For       string
	Ms        int64
	Since     time.Time
	OnBattery bool
	Minutes   int       // the longest CalmQuiet it asks for
	First     time.Time // when the owner moved it first, zero for never
}

// HostIdleWaits are the thread's armed waits for a calm host, one per kind.
// None while the thread is settled, archived or on hold: a grant would wake
// nobody and cost the others their turn.
func HostIdleWaits(t *Thread) []HostIdleWait {
	if t.Settle.At != nil || t.ArchivedAt != nil || t.Hold != nil {
		return nil
	}
	var out []HostIdleWait
	var first time.Time
	if t.CalmFirst != nil {
		first = *t.CalmFirst
	}
	for _, r := range t.Rules {
		if r.Status != RuleArmed || r.LastValue {
			continue
		}
		r.When.walk(func(x When) bool {
			if x.Kind != WhenHostIdle || x.Ms <= 0 {
				return false
			}
			since := r.ArmedAt
			if x.For == CalmQuiet && t.Quiet.repeats(since) {
				since = t.Quiet.Since
			}
			i := slices.IndexFunc(out, func(w HostIdleWait) bool { return w.For == x.For })
			if i < 0 {
				out = append(out, HostIdleWait{For: x.For, Ms: x.Ms, Since: since, OnBattery: x.OnBattery, Minutes: x.Minutes, First: first})
				return false
			}
			w := &out[i]
			w.Ms, w.Minutes = min(w.Ms, x.Ms), max(w.Minutes, x.Minutes)
			w.OnBattery = w.OnBattery && x.OnBattery
			if since.Before(w.Since) {
				w.Since = since
			}
			return false
		})
	}
	return out
}

// HostIdleRules are the ids of the thread's armed watches that wait for a calm
// host.
func HostIdleRules(t *Thread) []string {
	var out []string
	for _, r := range t.Rules {
		if r.Status == RuleArmed && r.When.has(WhenHostIdle) {
			out = append(out, r.ID)
		}
	}
	return out
}

// hostCalmAnchor is the HostCalm fact as an anchor value.
func hostCalmAnchor(t *Thread) string {
	if t.HostCalm == nil {
		return ""
	}
	return t.HostCalm.At.UTC().Format(time.RFC3339Nano)
}

// hostIdleEval: a grant of the watch's kind came after arming, for a spell of
// at least ms.
func hostIdleEval(t *Thread, w When, armed map[string]string) tri {
	f := t.HostCalm
	return truth(f != nil && f.Kind == w.For && hostCalmAnchor(t) != armed["hostCalm"] && f.For >= w.Ms)
}

func reduceHostCalm(r Rec, in Input, _ time.Time) (Result, error) {
	f, err := argsOf[HostCalmFact](in)
	if err != nil {
		return Result{}, err
	}
	if f.At.IsZero() || f.For <= 0 {
		return Result{}, nil
	}
	if !slices.ContainsFunc(r.T.Rules, func(x Rule) bool { return x.When.has(WhenHostIdle) }) {
		return Result{}, nil // the watch went meanwhile: nothing waits for it
	}
	f.At = f.At.UTC()
	f.Starts = nil
	if r.T.HostCalm != nil {
		for _, at := range r.T.HostCalm.Starts {
			if f.At.Sub(at) < calmStartsKept {
				f.Starts = append(f.Starts, at)
			}
		}
	}
	if f.Kind == CalmStart {
		f.Starts = append(f.Starts, f.At)
	}
	if f.Kind == CalmQuiet && f.Until != nil {
		i := slices.IndexFunc(r.T.Rules, func(x Rule) bool {
			quiet := false
			x.When.walk(func(w When) bool { quiet = quiet || w.Kind == WhenHostIdle && w.For == CalmQuiet; return false })
			return quiet && x.Status == RuleArmed
		})
		if i < 0 {
			return Result{}, nil
		}
		q, rule := QuietTurn{From: f.At, Until: f.Until.UTC()}, r.T.Rules[i]
		q.Rule, q.Since = rule.ID, rule.ArmedAt
		if was := r.T.Quiet; was.repeats(rule.ArmedAt) {
			q.Since, q.Again = was.Since, was.Again+1
		}
		r.T.Quiet = &q
	}
	r.T.HostCalm = &f
	r.T.CalmFirst = nil // it had its turn
	return Result{}, nil
}

func init() {
	RegisterKind(&InputKind{Name: KindHostCalm, From: observed, Reduce: reduceHostCalm})
	RegisterKind(&InputKind{Name: KindCalmFirst, From: observed, Reduce: func(r Rec, _ Input, now time.Time) (Result, error) {
		if len(HostIdleWaits(r.T)) == 0 {
			return Result{}, reject(RejectNotFound, "this thread does not wait for a calm computer")
		}
		at := now.UTC()
		r.T.CalmFirst = &at
		return Result{}, nil
	}})
}
