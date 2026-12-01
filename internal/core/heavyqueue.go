package core

import (
	"errors"
	"strings"
	"time"
)

// The owner's actions on the host's one queue of heavy jobs (V0.heavy-queue):
// Run now moves a waiting job to the front, Cancel drops it. Owner only (a
// host command with a receipt); no agent tool sends it, so an agent cannot
// jump the queue or drop another thread's job.
const (
	KindHeavyQueue = "host.heavyQueue"
	// EffectHeavyQueue runs the owner's action on the host's queue.
	EffectHeavyQueue EffectKind = "heavyQueue.act"
	// KindHeavyCancelled: the owner cancelled the thread's waiting heavy
	// job; its agent is told once.
	KindHeavyCancelled = "heavy.cancelled"
	// HeavyFront and HeavyCancel are host.heavyQueue's actions.
	HeavyFront  = "front"
	HeavyCancel = "cancel"
)

// HeavyCancelledArgs is heavy.cancelled's: the class of the job that did not
// run ("" when not known).
type HeavyCancelledArgs struct{ Class string }

func init() {
	RegisterKind(&InputKind{Name: KindHeavyQueue, On: RecHost, From: ownerOnly, Await: true, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
		a := mapArgs(in)
		th, _ := a["thread"].(string)
		act, _ := a["action"].(string)
		th = strings.TrimSpace(th)
		if th == "" || (act != HeavyFront && act != HeavyCancel) {
			return Result{}, reject(RejectBadArgs, "host.heavyQueue needs a thread and an action (%s or %s)", HeavyFront, HeavyCancel)
		}
		return Result{Effects: []Effect{{Kind: EffectHeavyQueue, Request: &EffectReq{Action: KindHeavyQueue, Args: map[string]any{"thread": th, "action": act}}}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindHeavyCancelled, From: observed, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
		a, ok := in.Args.(HeavyCancelledArgs)
		if !ok {
			return Result{}, errors.New("heavy.cancelled needs HeavyCancelledArgs")
		}
		r.T.SlotQueued = false
		return Result{Events: []Event{{EventSlot, map[string]any{"cancelled": a.Class}}}}, nil
	}})
}

// CancelledText is the agent's one line when the owner cancelled its waiting
// heavy job.
func CancelledText(class string) string {
	what := "your waiting heavy command"
	if class != "" {
		what = "your waiting heavy command (`" + class + "`)"
	}
	return "The owner cancelled " + what + " in this host's queue: it did not run, and nothing of it waits any more. Do not run it again on your own; if you needed its result, say in your report that it did not run."
}
