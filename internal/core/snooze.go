package core

import (
	"fmt"
	"time"
)

// The owner's snooze commands: snooze, until work is done, and unsnooze.

func init() {
	register(&OwnerCommand{Name: "thread.snooze", Label: "Snooze", Key: "s", Bulk: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Settle.At != nil {
				return "Settled threads do not snooze"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			until, err := time.Parse(time.RFC3339, a.Str("until"))
			if err != nil || !until.After(now) {
				return Result{}, fmt.Errorf("%w: until must be a future RFC 3339 time", ErrBadArgs)
			}
			Snooze(v, until, now)
			t.PinnedAt = nil // V0.104
			v.SeenAt = now
			return Result{}, nil
		}})

	// V0.185: until work is done. Off with a reason when no work goes on or
	// the thread needs the owner, so nothing is hidden silently.
	register(&OwnerCommand{Name: "thread.snoozeWhenDone", Label: "Snooze until work is done", Bulk: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Settle.At != nil {
				return "Settled threads do not snooze"
			}
			if r := notArchived(t, v, now); r != "" {
				return r
			}
			return snoozeDoneReason(t, now)
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			SnoozeWhenDone(v, now)
			t.PinnedAt = nil // V0.104
			v.SeenAt = now
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.unsnooze", Label: "Unsnooze", Bulk: true,
		Available: func(_ *Thread, v *View, now time.Time) string {
			if until, _ := SnoozeOf(v); until == nil || !until.After(now) {
				return "Not snoozed"
			}
			return ""
		},
		Apply: func(_ *Thread, v *View, _ Args, _ time.Time) (Result, error) {
			Unsnooze(v)
			return Result{}, nil
		}})
}
