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

// HostIdleMin and HostIdleMax bound a watch's ms: under a minute the calm is
// a pause between commands, over a day it is no longer a wait for calm.
const (
	HostIdleMin = int64(30 * time.Second / time.Millisecond)
	HostIdleMax = int64(24 * time.Hour / time.Millisecond)
)

// HostCalmFact is the host's last grant of a calm spell to the thread: when,
// and how long the host had been calm then (ms).
type HostCalmFact struct {
	At  time.Time `json:"at"`
	For int64     `json:"for"`
}

// HostIdleWait is a thread's armed wait for a calm host, as the engine reads
// it to choose whom to wake: the shortest calm it asks for, and since when
// it has waited.
type HostIdleWait struct {
	Ms    int64
	Since time.Time
}

// HostIdleWaitOf is the thread's armed wait for a calm host, false for none.
func HostIdleWaitOf(t *Thread) (HostIdleWait, bool) {
	var out HostIdleWait
	ok := false
	for _, r := range t.Rules {
		if r.Status != RuleArmed || r.LastValue {
			continue
		}
		r.When.walk(func(x When) bool {
			if x.Kind == WhenHostIdle && x.Ms > 0 {
				if !ok || x.Ms < out.Ms {
					out.Ms = x.Ms
				}
				if !ok || r.ArmedAt.Before(out.Since) {
					out.Since = r.ArmedAt
				}
				ok = true
			}
			return false
		})
	}
	return out, ok
}

// hostCalmAnchor is the HostCalm fact as an anchor value.
func hostCalmAnchor(t *Thread) string {
	if t.HostCalm == nil {
		return ""
	}
	return t.HostCalm.At.UTC().Format(time.RFC3339Nano)
}

// hostIdleEval: a grant came after arming, for a spell of at least ms.
func hostIdleEval(t *Thread, w When, armed map[string]string) tri {
	f := t.HostCalm
	return truth(f != nil && hostCalmAnchor(t) != armed["hostCalm"] && f.For >= w.Ms)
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
	r.T.HostCalm = &f
	return Result{}, nil
}

func init() {
	RegisterKind(&InputKind{Name: KindHostCalm, From: observed, Reduce: reduceHostCalm})
}
