package core

import "time"

// The owner's settle commands (V0.203): settle now, when done, when merged,
// and unsettle.

func init() {
	// V0.203: Settle settles, now, whatever the thread is doing. A settled
	// thread does not run: a live run is stopped and the messages the agent
	// has not read are withdrawn. Args{"now": true} is the bulk form, which
	// leaves pinned and running threads alone.
	register(&OwnerCommand{Name: "thread.settle", Label: "Settle", Key: "e", Bulk: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Settle.At != nil {
				return "Already settled"
			}
			if t.Handover != nil {
				return "Wait for the handover to finish"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			bulk, _ := a["now"].(bool)
			if bulk && t.PinnedAt != nil {
				// V0.162: a bulk settle skips a pinned thread; only the
				// thread's own Settle (or unpin) lets it go.
				return Result{}, reject(RejectConflict, "A pinned thread settles only by its own Settle")
			}
			if bulk && (t.Running || t.Starting != nil) {
				return Result{}, reject(RejectConflict, "A running thread settles only by its own Settle")
			}
			if bulk && t.Hold != nil { // V0.hold-and-stopped
				return Result{}, reject(RejectConflict, "A thread on hold settles only by its own Settle")
			}
			var fx []Effect
			for _, m := range t.Outbox {
				fx = append(fx, Effect{Kind: EffectCancelMessage, SendFx: &SendFx{MessageID: m.ID}})
			}
			if t.Running || t.Starting != nil {
				fx = append(fx, Effect{Kind: EffectInterrupt})
			}
			settleNow(t, now)
			t.Failure = nil
			resetAutoResumes(t)
			t.FallbackVisited = nil
			v.SeenAt = now
			Unsnooze(v)
			return Result{Effects: fx}, nil
		}})

	// V0.203: the explicit wait. The thread settles when its work is done
	// (WorkDone). Off with a reason when there is nothing it could wait for.
	register(&OwnerCommand{Name: "thread.settleWhenDone", Label: "Settle when done",
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Settle.At != nil {
				return "Already settled"
			}
			if r := notArchived(t, v, now); r != "" {
				return r
			}
			switch {
			case settlesWhenDoneByOwner(t):
				return "Already set"
			case t.Failure != nil && ProviderWaitText(t, now) == "":
				return "The last run failed"
			case WorkDoneAt(t, now):
				return SettleDoneIdle
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, now time.Time) (Result, error) {
			SettleWhenDone(t, ByOwner, now)
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.unsettle", Label: "Unsettle", Bulk: true,
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.Settle.At == nil && !Settling(t) {
				return "Not settled"
			}
			return ""
		},
		// #33: clears the settle and every settle Rule, the agent's too.
		Apply: func(t *Thread, _ *View, _ Args, _ time.Time) (Result, error) {
			t.Settle = Settle{}
			t.SettleAsk = nil
			DropSettleRules(t)
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.settleWhenMerged", Label: "Settle when merged", Key: "m",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if OpenMain(t) == nil {
				return "No open PR"
			}
			if SettlesWhenMerged(t) {
				return "Already set"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			SettleWhenMerged(t, ByOwner, now)
			v.SeenAt = now
			return Result{}, nil
		}})
}

const (
	KindSettleRequest = "settle.request" // V0.settle-request
)

func init() {
	RegisterKind(&InputKind{Name: KindSettleRequest, From: agentOnly, Reduce: reduceSettleRequest})
}
