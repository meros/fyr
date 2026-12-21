package core

import (
	"fmt"
	"strings"
	"time"
)

// V0.kept-sends: another thread's agent may write to a thread whose agent
// waits on the owner's question or approval. Its message is kept on the
// thread (Thread.Kept), never shown to that agent while a card is open, and
// goes to it as an ordinary message from the sending thread once no card is
// open: after the owner's answer, or after the card is withdrawn. It reads as
// having waited, so it is never taken for the owner's answer. Nothing here
// answers or closes a card.

// KindThreadKeep is another thread's agent's message kept for the target
// thread (thread_send while the target has an open card).
const KindThreadKeep = "thread.keep"

// KeptMsg is one message kept for the thread: who wrote it, what and when.
type KeptMsg struct {
	ID   string    `json:"id"`
	From string    `json:"from"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// maxKept bounds the queue; the send limit bounds each sender already.
const maxKept = 50

func init() {
	RegisterKind(&InputKind{Name: KindThreadKeep, From: agentOnly, Available: notArchived, Reduce: reduceKeep})
}

func reduceKeep(r Rec, in Input, now time.Time) (Result, error) {
	a := mapArgs(in)
	text := strings.TrimSpace(a.Str("text"))
	if text == "" {
		return Result{}, fmt.Errorf("%w: empty message", ErrBadArgs)
	}
	if in.From == "" || in.From == r.T.ID {
		return Result{}, fmt.Errorf("%w: a kept message comes from another thread", ErrBadArgs)
	}
	if len(r.T.Kept) >= maxKept {
		return Result{}, fmt.Errorf("%w: %d messages already wait for this thread", ErrBadArgs, maxKept)
	}
	id := fmt.Sprintf("kept-%d", now.UnixNano())
	r.T.Kept = append(r.T.Kept, KeptMsg{ID: id, From: in.From, Text: text, At: now})
	return Result{Events: []Event{{"thread.kept", map[string]any{"id": id, "from": in.From}}}}, nil
}

// keptReleaseAfter runs after the notices: with no card open on the thread,
// the kept messages go to its agent in order, as another thread's messages,
// after whatever told the agent the owner's answer in this same reduce.
func keptReleaseAfter(t *Thread, v *View, now time.Time) ([]Event, []Effect) {
	if len(t.Kept) == 0 || len(t.Decisions) > 0 || t.Handover != nil || notArchived(t, v, now) != "" {
		return nil, nil
	}
	if QuotaWaitText(t, now) != "" || (AccountOut(t, now) && !t.Running) {
		return nil, nil // V0.quota-held-wakes: it goes at the reset, at the reduce that clears the wait
	}
	send := sendApply("thread.send")
	var evs []Event
	var fx []Effect
	kept := t.Kept
	t.Kept = nil
	for _, k := range kept {
		res, err := send(t, v, Args{"text": KeptText(k, now), "from": k.From}, now)
		if err != nil {
			continue // an empty text never got kept
		}
		evs = append(evs, Event{"thread.keptSent", map[string]any{"id": k.ID, "from": k.From, "waited": now.Sub(k.At).Round(time.Second).String()}})
		fx = append(fx, res.Effects...)
	}
	return evs, fx
}

// KeptText is how a kept message reads to the agent: marked as having waited
// for the owner, so it is never read as the owner's answer.
func KeptText(k KeptMsg, now time.Time) string {
	return fmt.Sprintf("(Kept %s while this thread waited on the owner; written before the owner answered, so it is not the owner's answer.)\n\n%s",
		waitedFor(now.Sub(k.At)), k.Text)
}

func waitedFor(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d/time.Minute))
	default:
		return fmt.Sprintf("%dh %dmin", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
}
