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

// notYet keeps the head the owner said Not yet to on its change and marks
// the result so the agent hears it at its next step, not as a wake
// (V0.quiet-void-notyet (2)): the decline waits for the owner, so a wake
// only started a turn whose output was "waiting".
func notYet(t *Thread, res *Result, req EffectReq) {
	if n := len(res.Events); n > 0 {
		if d, _ := res.Events[n-1].Data.(map[string]any); res.Events[n-1].Type == "effect.result" && d != nil {
			d["notYet"] = true
		}
	}
	head, _ := req.Args["head"].(string)
	url, _ := req.Args["pr"].(string)
	if url != "" && head != "" {
		if t.NotYet == nil {
			t.NotYet = map[string]string{}
		}
		t.NotYet[url] = head
	}
}

// notYetHeld is why the agent's merge ask args may not open: the owner said
// Not yet on that head and has sent no message since. The Next notice can
// reach the agent after its next ask; this refusal says it then.
func notYetHeld(t *Thread, args map[string]any) string {
	head, _ := args["head"].(string)
	url, _ := args["pr"].(string)
	held := t.NotYet[url]
	if head == "" || held == "" || !SameHead(held, head) {
		return ""
	}
	return fmt.Sprintf("The owner said not yet for the merge of %s at %s: do not ask again on this head and do not ask why; wait for the owner's message, or for a new head that needs a new ask", target(args), shortSHA(head))
}

// dropNotYet forgets every Not yet: the owner's message may be the go-ahead.
func dropNotYet(t *Thread) { t.NotYet = nil }
