package core

import (
	"fmt"
	"slices"
	"time"
)

// The owner's inbox commands on a thread: pin, archive, mark seen or
// unseen, and move to a project.

func init() {
	// V0.104: the owner pins a thread above every other; agents cannot.
	register(&OwnerCommand{Name: "thread.pin", Label: "Pin", Bulk: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.PinnedAt != nil {
				return "Already pinned"
			}
			if t.Settle.At != nil {
				return "Settled threads do not pin"
			}
			if until, _ := SnoozeOf(v); until != nil && until.After(now) {
				return "Snoozed threads do not pin"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, _ *View, _ Args, now time.Time) (Result, error) {
			t.PinnedAt = &now
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.unpin", Label: "Unpin", Bulk: true,
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.PinnedAt == nil {
				return "Not pinned"
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, _ time.Time) (Result, error) {
			t.PinnedAt = nil
			DropAutoSettle(t) // V0.106: what waited for the pin is dropped, not fired
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.archive", Label: "Archive", Key: "#", Bulk: true,
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.ArchivedAt != nil {
				return "Already archived"
			}
			// L3: archived threads have no live work. V0.101: an agent's ask
			// does not hold it; archiving voids the ask.
			if t.Running || t.RunningTasks() > 0 || slices.ContainsFunc(t.Decisions, Decision.NeedsProcess) {
				return "Stop the run first"
			}
			if t.Handover != nil {
				return "Wait for the handover to finish"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			t.ArchivedAt = &now
			t.Starting = nil
			t.MachineWait = nil
			t.PinnedAt = nil // V0.104
			t.SettleAsk = nil
			t.Hold = nil
			DropSettleRules(t)
			Unsnooze(v)
			return Result{Effects: []Effect{{Kind: EffectStop}}}, nil
		}})

	register(&OwnerCommand{Name: "thread.unarchive", Label: "Unarchive", Bulk: true,
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.ArchivedAt == nil {
				return "Not archived"
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, now time.Time) (Result, error) {
			t.ArchivedAt = nil
			// V0.quota-auto-continue: unarchiving a thread whose quota reset
			// already passed surfaces the failure for the owner instead of
			// launching a surprise run.
			if QuotaStopped(t) {
				if at := QuotaResumeAt(t); at != nil && !at.After(now) {
					t.QuotaResumes = MaxQuotaAutoResumes
				}
			}
			// V0.overload-retry: the same for a retry that came due meanwhile.
			if at := OverloadRetryAt(t); at != nil && !at.After(now) {
				f := *t.Failure
				f.Class = ClassAPI
				t.Failure = &f
				t.OverloadRetries, t.OverloadRetriedAt = 0, nil
			}
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.markSeen", Label: "Mark seen",
		// SPEC 6.4: up to the activityAt the client showed, never past now.
		Apply: func(_ *Thread, v *View, a Args, now time.Time) (Result, error) {
			upTo := now
			if s := a.Str("upTo"); s != "" {
				t, err := time.Parse(time.RFC3339Nano, s)
				if err != nil {
					return Result{}, fmt.Errorf("%w: upTo must be RFC 3339", ErrBadArgs)
				}
				if t.Before(now) {
					upTo = t
				}
			}
			if upTo.After(v.SeenAt) {
				v.SeenAt = upTo
			}
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.markUnseen", Label: "Mark unseen", Key: "u", Bulk: true,
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			if t.ActivityAt.IsZero() {
				t.ActivityAt = now
			}
			v.SeenAt = t.ActivityAt.Add(-time.Millisecond)
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.setProject", Label: "Move to project", Fields: map[string]Field{"projectId": FieldThreadProject},
		// SPEC 0.5 V0.23: the engine checks that the project exists.
		// V0.30: "" unfiles the thread, still by hand, so matching leaves it.
		Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
			if _, ok := a["projectId"].(string); !ok {
				return Result{}, fmt.Errorf("%w: projectId is required (\"\" for no project)", ErrBadArgs)
			}
			t.ProjectID, t.ProjectManual = a.Str("projectId"), true
			return Result{}, nil
		}})
}
