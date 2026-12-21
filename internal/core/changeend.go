package core

import "time"

// The owner's End this change (V0.72).

func init() {
	register(&OwnerCommand{Name: KindChangeEnd, Label: "End this change",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			for i := range t.Changes {
				if !t.Changes[i].Phase.Ended() {
					return ""
				}
			}
			return "No change to end"
		},
		Apply: endChange})
}

const (
	KindChangeEnd = "change.end" // the owner's command (V0.72)
)
