package core

import (
	"fmt"
	"strings"
)

// V0.decline-reason: why the owner declined an ask. A merge card offers Not
// yet and Change… with one line of text; the agent hears which, so it never
// puts up a card to ask why.
const (
	DeclineNotYet = "notyet"
	DeclineChange = "change"
)

// declineLegacy is what a decline said before V0.decline-reason; stored
// results still carry it.
const declineLegacy = "The user declined it."

// Decline is the owner's reason for a no: empty Reason is a plain decline.
type Decline struct {
	Reason string
	Text   string
}

// declineOf reads reason and text from thread.answer's args.
func declineOf(a Args) (Decline, error) {
	d := Decline{Reason: a.Str("reason"), Text: strings.Join(strings.Fields(a.Str("text")), " ")}
	switch d.Reason {
	case "", DeclineNotYet:
		d.Text = ""
	case DeclineChange:
		if d.Text == "" {
			return Decline{}, fmt.Errorf("%w: Change needs a line that says what to change", ErrBadArgs)
		}
	default:
		return Decline{}, fmt.Errorf("%w: unknown decline reason %q (notyet or change)", ErrBadArgs, d.Reason)
	}
	return d, nil
}

// text is the whole sentence the agent hears for this decline of req.
func (d Decline) text(req EffectReq) string {
	what := target(req.Args)
	if req.Action != FyrMerge {
		what = req.Action + " on " + what
	} else if head, _ := req.Args["head"].(string); head != "" {
		what += " at " + shortSHA(head)
	}
	switch d.Reason {
	case DeclineNotYet:
		return fmt.Sprintf("The owner said not yet for the merge of %s: do not ask again and do not ask why; wait for the owner's message, or for a new head that needs a new ask.", what)
	case DeclineChange:
		return fmt.Sprintf("The owner wants a change before merging %s: %s. Make the change, push it, and ask again on the new head; do not ask why.", what, strings.TrimSuffix(d.Text, "."))
	}
	return ""
}
