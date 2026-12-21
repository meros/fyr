package core

// Delivery (V0.delivered, decision 0052): a thread is done when its purpose
// is delivered, wherever the work landed. A merged pull request is one place
// work lands; a push, a command the owner ran, a file, a handoff, something
// sent and an answer are others. The agent says what it delivered and where
// (settle_request {kind, ref}); Fyr checks what it can (facts beat claims);
// one policy then settles the thread or offers the owner the Settle chip,
// whatever route the work took. A thread whose work is open-ended (a
// discussion, options proposed, a pause) has no delivery: it gets neither.

import (
	"slices"
	"time"
)

// DeliveryKind is where a thread's work landed.
type DeliveryKind string

const (
	// DeliveredMerged: a change of the thread landed (a pull request merged,
	// or a branch merged into its base). Fyr reads it from its changes.
	DeliveredMerged DeliveryKind = "merged"
	// DeliveredPushed: commits are on a remote branch (ref: the commit).
	// The host's git adapter checks the remote-tracking refs.
	DeliveredPushed DeliveryKind = "pushed"
	// DeliveredRan: a Run card of the thread ran and exited 0 (ref: its
	// id, default the newest). Fyr reads its own record.
	DeliveredRan DeliveryKind = "ran"
	// DeliveredWrote: a file the work produced (ref: its path). The host
	// checks it exists and records its size and digest.
	DeliveredWrote DeliveryKind = "wrote"
	// DeliveredHandoff: another thread or a person has the rest (ref: the
	// thread's id, or who). The host checks a thread id.
	DeliveredHandoff DeliveryKind = "handoff"
	// DeliveredSent: something left the host: a message, a post, an issue,
	// a mail (ref: where, a link when there is one). Fyr cannot check it.
	DeliveredSent DeliveryKind = "sent"
	// DeliveredAnswered: the agent's reply is the deliverable: an answer,
	// a report, findings. It settles only once the owner has read it.
	DeliveredAnswered DeliveryKind = "answered"
	// DeliveredCancelled: the owner called the work off.
	DeliveredCancelled DeliveryKind = "cancelled"
)

// deliveryKinds are the kinds in the order the tool lists them.
var deliveryKinds = []DeliveryKind{DeliveredMerged, DeliveredPushed, DeliveredRan, DeliveredWrote, DeliveredHandoff,
	DeliveredSent, DeliveredAnswered, DeliveredCancelled}

// DeliveryKinds are the kinds settle_request takes.
func DeliveryKinds() []DeliveryKind { return slices.Clone(deliveryKinds) }

// Valid reports a known kind.
func (k DeliveryKind) Valid() bool { return slices.Contains(deliveryKinds, k) }

// ReadFirst reports a kind whose deliverable is the agent's own words: the
// thread settles by itself only once the owner has seen them.
func (k DeliveryKind) ReadFirst() bool { return k == DeliveredAnswered }

// HostChecked reports a kind only the host can check (git, the file system,
// the other threads): the engine checks it before the reduce and passes
// what it found as proof.
func (k DeliveryKind) HostChecked() bool {
	return k == DeliveredPushed || k == DeliveredWrote || k == DeliveredHandoff
}

// Delivery is what a thread delivered and where (V0.delivered).
type Delivery struct {
	Kind DeliveryKind `json:"kind"`
	// Ref names it: a commit, a Run card's id, a path, a thread, a link.
	Ref string `json:"ref,omitempty"`
	// Proof is what Fyr found when it checked ("abc1234 on origin/main",
	// "exit 0", "1.2 kB, sha256 1f3a…"), empty for a kind Fyr cannot check.
	Proof string `json:"proof,omitempty"`
}

// Line is the delivery in a few words for the owner: "ran the Run card
// (exit 0)", "wrote notes.md".
func (d *Delivery) Line() string {
	if d == nil {
		return ""
	}
	s := string(d.Kind)
	if d.Ref != "" {
		s += " " + d.Ref
	}
	if d.Proof != "" {
		s += " (" + d.Proof + ")"
	}
	return s
}

// checkDelivery checks what core can read itself and fills the proof. A
// claim the facts contradict is refused with the next step.
func checkDelivery(t *Thread, d *Delivery) error {
	switch d.Kind {
	case DeliveredMerged:
		c := landedChange(t, d.Ref)
		if c == nil {
			if d.Ref != "" {
				return reject(RejectConflict, "no change %q of this thread has landed: settle when it merges with change_request {ask: \"merge\", settle: true}", d.Ref)
			}
			return reject(RejectConflict, "no change of this thread has landed: when your last work is a merge, ask for it with change_request {ask: \"merge\", settle: true}")
		}
		if open := OpenWork(t); len(open) > 0 {
			return reject(RejectConflict, "work of this thread is still open (%s): land it or end it first", openWorkLine(open))
		}
		d.Ref = changeName(c)
		d.Proof = string(PhaseLanded)
	case DeliveredRan:
		r := ranRequest(t, d.Ref)
		switch {
		case r == nil && d.Ref != "":
			return reject(RejectConflict, "no Run card %q ran in this thread", d.Ref)
		case r == nil:
			return reject(RejectConflict, "no Run card ran in this thread; when your last step is a command, give run_request settle: true")
		case r.Running:
			return reject(RejectConflict, "the Run card %q still runs: Fyr tells you when it ends", r.Label)
		case !r.OK:
			return reject(RejectConflict, "the Run card %q failed (exit %d): it delivered nothing", r.Label, r.Exit)
		}
		d.Ref, d.Proof = r.Action, "exit 0"
	case DeliveredPushed, DeliveredWrote:
		if d.Ref == "" {
			return reject(RejectBadArgs, "%s needs ref: %s", d.Kind, map[DeliveryKind]string{DeliveredPushed: "the commit", DeliveredWrote: "the file's path"}[d.Kind])
		}
		if d.Proof == "" { // only the host fills it, after it checked
			return reject(RejectConflict, "Fyr could not check %s %s", d.Kind, d.Ref)
		}
	case DeliveredHandoff, DeliveredSent:
		if d.Ref == "" {
			return reject(RejectBadArgs, "%s needs ref: %s", d.Kind, map[DeliveryKind]string{DeliveredHandoff: "the thread or the person who has the rest", DeliveredSent: "where it went, a link when there is one"}[d.Kind])
		}
	}
	return nil
}

// landedChange is the thread's change ref names (any landed one when ref
// is empty), if it landed and did not end.
func landedChange(t *Thread, ref string) *Change {
	if ref != "" {
		if c := FindChange(t, ref); c != nil && c.landed() && !c.Phase.Ended() {
			return c
		}
		return nil
	}
	for i := len(t.Changes) - 1; i >= 0; i-- {
		if c := &t.Changes[i]; c.landed() && !c.Phase.Ended() {
			return c
		}
	}
	return nil
}

// ranRequest is the thread's newest run of a Run card: the one with id,
// or any when id is empty.
func ranRequest(t *Thread, id string) *ActionRun {
	for i := len(t.Runs) - 1; i >= 0; i-- {
		if r := &t.Runs[i]; r.Request && (id == "" || r.Action == id) {
			return r
		}
	}
	return nil
}

// deliver applies the one policy to a delivery (V0.delivered): with auto
// (the project settles on the agent's word, or a goal's rule covers the
// thread) Fyr settles the thread once it is idle, nothing waits for the
// owner, nothing is open and, for a reply, the owner has read it; without
// it the owner sees the Settle chip. The merge's land, a handoff chip's
// start and a Run card's exit 0 come here as settle_request does.
func deliver(t *Thread, why string, d *Delivery, auto bool, goal string, now time.Time) {
	if why == "" && d != nil {
		why = d.Line()
	}
	t.SettleAsk = &SettleAsk{At: now, Why: TruncHead(why, 200), Delivery: d, Auto: auto && d != nil, Goal: goal}
}

// settleDelivered settles a thread whose agent delivered, on a project that
// settles or under a goal's rule, once nothing of it waits (V0.delivered).
// It runs after the rules, as goalSettle did, which it now is: the goal's
// rule only makes the agent's word auto.
func settleDelivered(r Rec, in Input, now time.Time) []Event {
	t := r.T
	ask := t.SettleAsk
	if ask == nil || !ask.Auto || t.Asleep() || t.PinnedAt != nil {
		return nil
	}
	// A feed.take took a notice whose turn has not begun (settleWhenWorkDone).
	if in.Kind == KindFeedTake || NeedsOwnerAt(t, now) || !WorkDoneAt(t, now) || !idle(t) {
		return nil
	}
	if ask.Delivery.Kind.ReadFirst() && (r.V == nil || t.ActivityAt.After(r.V.SeenAt)) {
		return nil // V0.delivered: a reply settles once the owner saw it
	}
	d := *ask
	settleNow(t, now)
	return []Event{{EventDelivered, map[string]any{"kind": d.Delivery.Kind, "ref": d.Delivery.Ref, "proof": d.Delivery.Proof, "why": d.Why, "goal": d.Goal}}}
}

// idle is WhenIdle's value: no run, nothing starting, no failure, nothing
// unread by the agent.
func idle(t *Thread) bool {
	return !t.Running && t.Starting == nil && t.Handover == nil && t.Failure == nil && len(t.Outbox) == 0
}

// EventDelivered is a thread Fyr settled on its agent's delivery.
const EventDelivered = "settle.delivered"
