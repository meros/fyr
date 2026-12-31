package core

import (
	"errors"
	"time"
)

// The sleep hold (V0.sleep-hold): Fyr freezes the heavy jobs before the host
// sleeps and keeps them frozen after the wake until the owner is back and
// the host is calm. The thread's frozen record carries the key SleepKey
// with one of the whys below, so its row says why the work stands; at the
// thaw KindSleepStood ends it and tells the agent when its work stood still,
// so it runs a command a timeout ended again instead of hunting a fault.

// SleepKey is the frozen record's key of the sleep hold.
const SleepKey = "sleep"

// The whys of the sleep hold's frozen record (FrozenText shows them as they
// are, without "Frozen by Fyr").
const (
	SleepWhyAsleep = "the computer sleeps"
	SleepWhyWaking = "waits while the computer wakes up"
)

// KindSleepStood is the thaw of a thread's work the sleep hold kept.
const KindSleepStood = "sleep.stood"

// SleepStoodArgs is sleep.stood's: when the work stood still.
type SleepStoodArgs struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

func init() {
	RegisterKind(&InputKind{Name: KindSleepStood, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, ok := in.Args.(SleepStoodArgs)
		if !ok {
			return Result{}, errors.New("sleep.stood needs SleepStoodArgs")
		}
		unfreeze(r.T, SleepKey, now)
		return Result{Events: []Event{{EventSlot, map[string]any{"stood": true, "from": a.From.UTC().Format(time.RFC3339), "to": a.To.UTC().Format(time.RFC3339)}}}}, nil
	}})
}

// StoodText is the agent's line at the thaw: when its work stood still.
func StoodText(from, to time.Time) string {
	return "Your heavy command stood still " + span(from, to) + ": Fyr froze it before the computer slept and kept it frozen after the wake until the owner was back and the computer was calm. It runs again now. If it fails on a timeout, a lost connection or a lock, that came from the stand-still, not from your change: run it again. Otherwise its own end reports its result."
}

// span is "from 22:14 to 08:59 (30 Dec)" in the host's time, with both days
// when they differ.
func span(from, to time.Time) string {
	from, to = from.Local(), to.Local()
	if from.YearDay() == to.YearDay() && from.Year() == to.Year() {
		return "from " + from.Format("15:04") + " to " + to.Format("15:04") + " (" + from.Format("2 Jan") + ")"
	}
	return "from " + from.Format("2 Jan 15:04") + " to " + to.Format("2 Jan 15:04")
}
