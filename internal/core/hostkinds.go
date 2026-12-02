package core

import "time"

// The thread kinds whose reply waits for their effect (#48, InputKind.Await)
// or that bring a thread in from another host. The host's own commands (the
// provider registry, deploy and update, setup fixes, host order and marks)
// are in core/hostkinds (V0.core-hostkinds).
const (
	// KindCancelMessage needs the agent's answer before it can say the agent
	// never sees the message (V0.33).
	KindCancelMessage = "thread.cancelMessage"
	// KindThreadHandedIn creates a thread received from another host, with its
	// copied conversation history (decision 0039, V0.trans-host-handover):
	// args Adopted.
	KindThreadHandedIn = "thread.handedIn"
)

// Adopted is a thread received with its owner's view and its history
// with the times it happened (trans-host handover). Project is the project
// the sender chose for it ("" for none): the reduce files the thread in it
// by hand, or by its folder when none is chosen (Filed,
// V0.handover-filed); Thread's own project is not read.
type Adopted struct {
	Thread  *Thread
	View    *View
	History []Event
	At      []time.Time
	Project string
}

func init() {
	RegisterKind(&InputKind{Name: KindCancelMessage, From: ownerOnly, Await: true, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
		id := mapArgs(in).Str("messageId")
		if id == "" {
			return Result{}, reject(RejectBadArgs, "messageId is required")
		}
		if OutboxState(r.T, id) == "" {
			return Result{}, reject(RejectConflict, "The agent has already read this message")
		}
		return Result{Effects: []Effect{{Kind: EffectCancelMessage, MessageID: id}}}, nil
	}})
	adoptReduce := func(r Rec, in Input, _ time.Time) (Result, error) {
		a, err := argsOf[Adopted](in)
		if err != nil {
			return Result{}, err
		}
		*r.T, *r.V = *CloneThread(a.Thread), *cloneView(a.View)
		r.T.ID, r.V.Entity = in.Thread, in.Thread
		// V0.handover-filed: the chosen project is a filing by hand; ReduceIn
		// files the thread (Filed) right after this reduce.
		r.T.ProjectID, r.T.ProjectManual = a.Project, a.Project != ""
		return Result{Events: a.History, At: a.At}, nil
	}
	RegisterKind(&InputKind{Name: KindThreadHandedIn, From: observed, Makes: true, Untouched: true, Reduce: adoptReduce})
}
