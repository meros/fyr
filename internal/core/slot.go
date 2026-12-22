package core

import (
	"errors"
	"time"
)

// The heavy-job slot's Input kinds: what the host's slot queue and memory
// guard tell a thread about its job (V0.86, decision 0029).

const (
	KindSlotGranted  = "slot.granted"  // V0.86: a queued slot is the thread's now
	KindSlotQueued   = "slot.queued"   // V0.185: the thread joined or left the slot queue
	KindSlotMemory   = "slot.memory"   // decision 0029 S2: memory is short; this job grew most
	KindSlotOver     = "slot.over"     // decision 0029 S3: a running job is heavier than predicted
	KindSlotPause    = "slot.pause"    // decision 0029 S5: the memory guard froze or thawed this job
	KindSlotReleased = "slot.released" // V0.ephemeral-slot-notices: the thread's slot was released
)

type (
	// SlotReleasedArgs is slot.released's (V0.ephemeral-slot-notices):
	// MemoryOnly keeps a thaw notice when a foreground heavy call ends
	// mid-turn so the post-tool hook can still explain a timeout.
	SlotReleasedArgs struct {
		MemoryOnly bool
	}
	// SlotGrantedArgs: the kind of a queued job admitted now, and the
	// subagent that was refused it when that subagent has ended
	// (V0.subagent-admission); a plain string is the kind alone.
	SlotGrantedArgs struct{ Kind, Agent, AgentType string }
)

// SlotMemoryArgs is slot.memory's (decision 0029 S2): why memory is short
// and how many bytes the thread's job grew since its grant.
type SlotMemoryArgs struct {
	Why  string `json:"why"`
	Grew uint64 `json:"grew"`
}

// SlotOverArgs is slot.over's (decision 0029 S3; V0.163: in % of the host): the job's class, its cost
// measured now and the cost Fyr predicted.
type SlotOverArgs struct {
	Class     string  `json:"class"`
	Live      float64 `json:"live"`
	Predicted float64 `json:"predicted"`
}

func init() {
	RegisterKind(&InputKind{Name: KindSlotQueued, From: observed, Untouched: true, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
		r.T.SlotQueued, _ = in.Args.(bool)
		return Result{}, nil
	}})
	RegisterKind(&InputKind{Name: KindSlotGranted, From: observed, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
		// The kind alone, or SlotGrantedArgs when a subagent that has
		// ended was refused the job (V0.subagent-admission).
		a, ok := in.Args.(SlotGrantedArgs)
		if !ok {
			a.Kind, _ = in.Args.(string)
		}
		if a.Kind == "" {
			return Result{}, errors.New("slot.granted needs the kind")
		}
		r.T.SlotQueued = false
		r.T.Feed.dropEphemeralSlot() // V0.ephemeral-slot-notices: drop stale notices from a prior job
		d := map[string]any{"kind": a.Kind, "granted": true}
		if a.Agent != "" {
			d["agent"], d["agentType"] = a.Agent, a.AgentType
		}
		return Result{Events: []Event{{EventSlot, d}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindSlotMemory, From: observed, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
		a, err := argsOf[SlotMemoryArgs](in)
		if err != nil || a.Why == "" {
			return Result{}, errors.New("slot.memory needs the reason")
		}
		return Result{Events: []Event{{EventSlot, map[string]any{"memory": a.Why, "grew": a.Grew}}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindSlotOver, From: observed, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
		a, err := argsOf[SlotOverArgs](in)
		if err != nil || a.Class == "" {
			return Result{}, errors.New("slot.over needs the class")
		}
		return Result{Events: []Event{{EventSlot, map[string]any{"over": a.Class, "live": a.Live, "predicted": a.Predicted}}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindSlotPause, From: observed, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
		d := mapArgs(in)
		_, p := d["paused"].(string)
		_, k := d["killed"].(string)
		if _, e := d["ended"].(string); e { // V0.oomd-frozen-work
			k = true
		}
		if _, o := d["oom"].(string); o { // V0.oom-group-job
			k = true
		}
		if !p && !k && d["resumed"] != true && d["waits"] != true && d["retry"] != true {
			return Result{}, errors.New("slot.pause needs paused, resumed, waits, retry, killed, ended or oom")
		}
		if k || d["resumed"] == true {
			unfreeze(r.T, FreezeKey(d["work"])) // V0.freeze-visible
		}
		return Result{Events: []Event{{EventSlot, map[string]any(d)}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindSlotReleased, From: observed, Untouched: true, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
		a, _ := in.Args.(SlotReleasedArgs)
		if a.MemoryOnly {
			r.T.Feed.dropSlotMemory()
		} else {
			r.T.Feed.dropEphemeralSlot()
		}
		return Result{}, nil
	}})
}
