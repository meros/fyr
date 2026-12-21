package core

import (
	"errors"
	"time"
)

// V0.176: leftover processes and temporary files. The host ends a thread's
// leftovers by policy and leaves a line on its thread (leftover.ended, an
// EventSlot with "leftovers"; the agent hears it at its next run, never a
// wake); the owner's End and Keep of one leftover, and Remove of a listed
// worktree, are host commands the engine declares (owner only).
const KindLeftoverEnded = "leftover.ended"

// LeftoverEndedArgs is leftover.ended's: the line, and what the agent hears.
type LeftoverEndedArgs struct {
	Text string `json:"text"`
}

func init() {
	RegisterKind(&InputKind{Name: KindLeftoverEnded, From: observed, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
		a, err := argsOf[LeftoverEndedArgs](in)
		if err != nil || a.Text == "" {
			return Result{}, errors.New("leftover.ended needs the text")
		}
		return Result{Events: []Event{{EventSlot, map[string]any{"leftovers": a.Text}}}}, nil
	}})
}
