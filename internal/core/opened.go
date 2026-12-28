package core

import "time"

// KindThreadOpened: a device of the owner started showing the thread
// (V0.round-measure). The host sends it from the front's focus beat, once
// per device and visit (engine/opened.go); it changes no record and writes
// one "thread.opened" event, which no notice rule reads, so the agent never
// hears of it. It is how the event log counts thread switches.
const KindThreadOpened = "thread.opened"

// ThreadOpenedArgs is a thread.opened's argument: the device that shows it.
type ThreadOpenedArgs struct {
	Device string `json:"device"`
}

func init() {
	RegisterKind(&InputKind{Name: KindThreadOpened, From: ownerOnly, Untouched: true, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
		a, err := argsOf[ThreadOpenedArgs](in)
		if err != nil {
			return Result{}, err
		}
		return Result{Events: []Event{{KindThreadOpened, withActor(map[string]any{"device": a.Device}, in)}}}, nil
	}})
}
