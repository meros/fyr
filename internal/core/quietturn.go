package core

import (
	"errors"
	"strings"
	"time"
)

// A quiet turn (V0.quiet-turns): the host gave this thread a bounded time in
// which the computer stays calm, to measure or to record. It is stored on the
// thread, so it goes on over a restart of Fyr, and its report stays readable
// after it ended. internal/calmline has the rule, the engine runs it.

// CalmQuiet is a hostIdle watch's `for` that asks for a quiet turn.
const CalmQuiet = "quiet"

// QuietMinutesDefault and QuietMinutesMax bound a watch's minutes.
const (
	QuietMinutesDefault = 5
	QuietMinutesMax     = 10
)

// QuietTurn is the thread's last quiet turn.
type QuietTurn struct {
	// Rule is the watch that asked; the agent gives the turn back by it.
	Rule  string     `json:"rule"`
	From  time.Time  `json:"from"`
	Until time.Time  `json:"until"`
	Ended *time.Time `json:"ended,omitempty"`
	// Report says whether the computer stayed calm, once it ended; Disturbed
	// that it did not.
	Report    string `json:"report,omitempty"`
	Disturbed bool   `json:"disturbed,omitempty"`
	// Since is when the thread began to wait for it, and Again how many
	// disturbed turns it repeats: asked again soon, it keeps that place.
	Since time.Time `json:"since"`
	Again int       `json:"again,omitempty"`
}

// A turn asked for within QuietAgainIn of a disturbed one keeps the place in
// the line that one had, at most QuietAgainMax times in a row.
const (
	QuietAgainIn  = 30 * time.Minute
	QuietAgainMax = 2
)

// repeats says that a wait armed at armed repeats the turn q, which was
// disturbed.
func (q *QuietTurn) repeats(armed time.Time) bool {
	return q != nil && q.Ended != nil && q.Disturbed && q.Again < QuietAgainMax && !armed.Before(q.From) && armed.Sub(*q.Ended) < QuietAgainIn
}

// Open says the turn runs still.
func (q *QuietTurn) Open() bool { return q != nil && q.Ended == nil }

func cloneQuietTurn(q *QuietTurn) *QuietTurn {
	c := clonePtr(q)
	if c != nil {
		c.Ended = cloneTimePtr(q.Ended)
	}
	return c
}

// KindQuietEnd is the end of a thread's quiet turn.
const KindQuietEnd = "quiet.end"

// EventQuietEnd is its event: {report, tell}.
const EventQuietEnd = "quiet.ended"

// QuietEndArgs is quiet.end's: what the agent hears of the turn, and whether
// it is told in a notice (else it asked, or nobody needs to know).
type QuietEndArgs struct {
	Report string `json:"report"`
	Tell   bool   `json:"tell,omitempty"`
	// Disturbed: the computer did not stay calm.
	Disturbed bool `json:"disturbed,omitempty"`
}

func init() {
	RegisterKind(&InputKind{Name: KindQuietEnd, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, ok := in.Args.(QuietEndArgs)
		if !ok {
			return Result{}, errors.New("quiet.end needs QuietEndArgs")
		}
		if !r.T.Quiet.Open() {
			return Result{}, nil
		}
		at := now.UTC()
		r.T.Quiet.Ended, r.T.Quiet.Report, r.T.Quiet.Disturbed = &at, a.Report, a.Disturbed
		return Result{Events: []Event{{EventQuietEnd, map[string]any{"report": a.Report, "tell": a.Tell}}}}, nil
	}})
}

// quietGiven is the line a fired quiet watch adds: until when, and how to
// give the turn back.
func quietGiven(q *QuietTurn) string {
	return "The computer is quiet for you until " + q.Until.Local().Format("15:04") + ": new heavy jobs of other threads wait. Do it now, and end the quiet as soon as you are done with mcp__fyr__watch {remove: \"" + q.Rule + "\"}: the reply says whether the computer stayed calm."
}

func quietNotices(r Reduced) []Notice {
	var out []Notice
	for _, ev := range r.Events {
		d, _ := ev.Data.(map[string]any)
		if ev.Type == EventQuietEnd && d["tell"] == true {
			out = append(out, Notice{About: "thread", Key: "quiet", Urgency: Wake, What: strings.TrimSpace("Your quiet turn is over. " + str(d["report"]))})
		}
	}
	return out
}
