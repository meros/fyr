package core

import (
	"fmt"
	"time"
)

// The owner's commands on the agent's run: stop, retry, restart, dismiss
// a failure and change the model.

func init() {
	register(&OwnerCommand{Name: "thread.interrupt", Label: "Stop run", Key: "Escape",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if !t.Running && t.Starting == nil {
				return "No run is going"
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, _ time.Time) (Result, error) {
			return Result{Effects: []Effect{{Kind: EffectInterrupt}}}, nil
		}})

	register(&OwnerCommand{Name: "thread.retry", Label: "Retry", Key: "r",
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Failure == nil {
				return "The last run did not fail"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			msg := "The last run stopped with an error (" + t.Failure.Message + "). Continue from where you stopped."
			revive(t, v, now)
			if !t.Running && t.Starting == nil {
				t.Starting = &now
			}
			return Result{Effects: []Effect{{Kind: EffectSend, SendFx: &SendFx{Text: msg}}}}, nil
		}})

	// V0.143: the agent process does not take what Fyr writes; end it and
	// resume the session, delivering the unread messages again.
	register(&OwnerCommand{Name: "thread.restart", Label: "Restart agent",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.Unresponsive == nil {
				return "The agent is responding"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			v.SeenAt = now
			return Result{Effects: []Effect{{Kind: EffectRestart}}}, nil
		}})

	register(&OwnerCommand{Name: "thread.dismiss", Label: "Dismiss failure",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.Failure == nil {
				return "No failure to dismiss"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			t.Failure = nil
			resetAutoResumes(t)
			t.FallbackVisited = nil
			v.SeenAt = now
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.setModel", Label: "Change model",
		Available: notArchived,
		Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
			m := a.Str("model")
			_, hasEffort := a["effort"]
			if m == "" && !hasEffort {
				return Result{}, fmt.Errorf("%w: empty model", ErrBadArgs)
			}
			if m == "" {
				m = t.Model
			}
			t.Model = m
			e := Effect{Kind: EffectSetModel, ModelFx: &ModelFx{Model: m}}
			if hasEffort {
				eff := a.Str("effort")
				t.Effort, e.ModelFx.Effort = eff, &eff
			}
			return Result{Effects: []Effect{e}}, nil
		}})
}
