package core

import (
	"slices"
	"strings"
	"time"
)

// Hold: a thread the owner, or the agent that leads its
// work, told to wait. A pause sent as a message was words only: nothing in the
// record said the thread waits, so it read as finished, and a "settle when
// done" armed before the pause settled it. A hold is a claim: the row says
// who holds the thread and why, no settle Rule and no bulk settle takes it,
// and Resume starts it again.

// Hold is why a thread waits and who may let it go.
type Hold struct {
	At time.Time `json:"at"`
	// By is ByOwner or ByAgent; the owner's hold ends only by the owner.
	By string `json:"by"`
	// From is the thread whose agent put it on hold (the thread itself when
	// its own agent did), and FromTitle its title then.
	From      string `json:"from,omitempty"`
	FromTitle string `json:"fromTitle,omitempty"`
	Why       string `json:"why,omitempty"`
}

const (
	KindHold   = "thread.hold"
	KindResume = "thread.resume"
)

// The events of a hold: {by, from, why} and {by, from}.
const (
	EventHeld    = "thread.held"
	EventResumed = "thread.resumed"
)

// HoldText is the one line of a thread on hold: "On hold: the host is busy",
// "On hold by Release lead: the host is busy".
func HoldText(h *Hold, self string) string {
	s := "On hold"
	if h.By == ByAgent && h.From != self && h.FromTitle != "" {
		s += " by " + h.FromTitle
	}
	if h.Why != "" {
		s += ": " + h.Why
	}
	return s
}

// HoldReach reports why the agent of thread from may not hold or resume t, or
// "" when it may: its own thread, one it started, or one in the same goal.
func HoldReach(t *Thread, g *Goal, from string) string {
	if from == t.ID || t.Parent == from && from != "" {
		return ""
	}
	if g != nil && g.FinishedAt == nil && slices.Contains(g.Threads, from) && slices.Contains(g.Threads, t.ID) {
		return ""
	}
	return "you can hold or resume this thread, a thread it started, or one in its goal"
}

// holdBusy reports work a hold must stop: the agent is told now. An idle
// thread is not woken for a hold; it reads of it at its next turn.
func holdBusy(t *Thread) bool {
	return t.Running || t.Starting != nil || t.RunningTasks() > 0 || t.SlotQueued || t.GateHold != nil
}

func init() {
	register(&OwnerCommand{Name: KindHold, Label: "Put on hold", Bulk: true, Agent: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Hold != nil {
				return "Already on hold"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, _ *View, a Args, now time.Time) (Result, error) {
			by := a.Str(ArgSentBy)
			h := &Hold{At: now, By: by, Why: TruncHead(strings.TrimSpace(a.Str("why")), 200)}
			if by == ByAgent {
				h.From, h.FromTitle = a.Str("from"), TruncHead(a.Str("fromTitle"), 80)
			}
			// A settled thread put on hold has work left after all; it comes
			// back without a turn.
			t.Settle = Settle{}
			t.Hold = h
			return Result{Events: []Event{{EventHeld, map[string]any{"by": by, "from": h.From, "why": h.Why, "text": HoldText(h, t.ID)}}}}, nil
		}})

	register(&OwnerCommand{Name: KindResume, Label: "Resume", Bulk: true, Agent: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Hold == nil {
				return "Not on hold"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, _ *View, a Args, now time.Time) (Result, error) {
			by, from := a.Str(ArgSentBy), a.Str("from")
			if by == ByAgent {
				if t.Hold.By == ByOwner {
					return Result{}, reject(RejectRights, "the owner put this thread on hold; only they resume it")
				}
				if from == t.ID && t.Hold.From != from {
					return Result{}, reject(RejectRights, "%s put this thread on hold; it or the owner resumes it", firstOf(t.Hold.FromTitle, "another thread"))
				}
			}
			t.Hold = nil
			return Result{Events: []Event{{EventResumed, map[string]any{"by": by, "from": from}}}}, nil
		}})
}

// holdNotices tell the agent of its hold and its end. The end wakes it; the
// hold wakes it only when it has work to stop.
func holdNotices(r Reduced) []Notice {
	var out []Notice
	for _, ev := range r.Events {
		d, _ := ev.Data.(map[string]any)
		self := str(d["from"]) == r.After.ID
		switch ev.Type {
		case EventHeld:
			u := Next
			if holdBusy(r.Before) && !r.Before.Running {
				u = Wake
			}
			out = append(out, Notice{About: "thread", Key: "hold", Urgency: u, Self: self, What: str(d["text"]) +
				". Stop what you run, commit what you have, and start nothing. Fyr wakes you when the hold is over."})
		case EventResumed:
			out = append(out, Notice{About: "thread", Key: "hold", Urgency: Wake, Self: self, What: "The hold on this thread is over: go on from where you stopped. If nothing is left, call settle_request."})
		}
	}
	return out
}

// Stopped: a thread with no claim left is finished only
// when its agent said what it delivered. Without that word Fyr knows only
// that it stopped.

// Delivered reports that the agent said its work is done, and nothing since
// took that back.
func Delivered(t *Thread) bool { return t.SettleAsk != nil }

// EventStopAsk is the one question to an agent that stopped and did not say
// what for.
const EventStopAsk = "thread.stopAsk"

// stopAskAfter asks, once until the owner writes, an agent whose run ended
// with nothing left that Fyr can see it wait on. Only when another thread
// wrote to it last: when the owner did, the reply is theirs to read and the
// thread waits for them. Suppressed for the lead of an open multi-thread goal
// and for a goal member with an unpushed local branch (V0.multi-repo-hygiene).
func stopAskAfter(g *Goal, before, t *Thread, in Input, now time.Time) []Event {
	if in.Kind != KindRunEnded || t.StopAsked || !t.AskedByAgent || t.Asleep() || t.Failure != nil || Delivered(t) ||
		!before.Running || len(Claims(t, now, nil)) > 0 || stopAskSuppressedByGoal(g, t) {
		return nil
	}
	a, err := argsOf[RunEndedArgs](in)
	if stopped, _ := a.Data["interrupted"].(bool); err != nil || stopped {
		return nil
	}
	t.StopAsked = true
	return []Event{{EventStopAsk, map[string]any{}}}
}

// stopAskSuppressedByGoal reports whether g suppresses stop.ask on t:
// when t leads an open goal with more than one thread, or when t is a member
// of an open goal asked by another thread and holds an unpushed local branch.
func stopAskSuppressedByGoal(g *Goal, t *Thread) bool {
	if g == nil || g.FinishedAt != nil {
		return false
	}
	if g.Lead == t.ID && len(g.Threads) > 1 {
		return true
	}
	return t.AskedByAgent && slices.Contains(g.Threads, t.ID) && hasUnpushedLocalBranch(t)
}

// hasUnpushedLocalBranch reports whether t has an open local branch or
// unpushed commits on an active code change.
func hasUnpushedLocalBranch(t *Thread) bool {
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.openBranch(t) {
			return true
		}
		if !c.Dismissed && !c.IsDone() && !c.Phase.Ended() && !(c.Phase.Reached(PhaseLanded) && c.PhaseBy != ByAgent) {
			if k := condition(c, CondPushed); k != nil && k.Status == CondPending {
				return true
			}
		}
	}
	for _, ref := range t.Refs {
		if !ref.Ended && !slices.ContainsFunc(t.Changes, func(c Change) bool { return c.Observed == ref.ID }) {
			return true
		}
	}
	return false
}

func stopAskNotices(r Reduced) []Notice {
	for _, ev := range r.Events {
		if ev.Type == EventStopAsk {
			return []Notice{{About: "thread", Key: "stop.ask", What: "Fyr cannot see what this thread waits for. Tell it: delivered: settle_request; told to pause: thread_hold; a time, CI or a deploy: watch; the owner: ask. If none fits, end the turn."}}
		}
	}
	return nil
}
