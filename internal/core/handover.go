package core

import (
	"fmt"
	"time"
)

// The data of a trans-host handover (decision 0039, V0.trans-host-handover),
// shared by the agent manager, the engine and the server (V0.engine-boundaries).

// HandoverGit summarizes the source checkout's git state so the handover
// dialog can inform the owner about uncommitted/unpushed work and the target
// host can inject host-move context (decision 0039, V0.trans-host-handover).
type HandoverGit struct {
	Repo     string `json:"repo,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Default  string `json:"default,omitempty"`
	Head     string `json:"head,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Unpushed int    `json:"unpushed,omitempty"`
	Dirty    int    `json:"dirty,omitempty"`
	Worktree bool   `json:"worktree,omitempty"`
}

// HandoverInReq asks the target host's agent manager to bring a newly imported
// thread live via the 3-rung ladder (decision 0039, V0.trans-host-handover).
type HandoverInReq struct {
	FromHostID     string
	FromHostName   string
	FromThreadID   string
	FromProfile    string
	FromCwd        string
	FromCLI        string
	ToHostID       string
	ToHostName     string
	Profile        string
	Model          string
	Effort         *string
	SessionID      string
	SessionArchive []byte
	SessionNote    string
	Conversation   string
	Brief          string
	Git            *HandoverGit
	WorktreeNote   string
	OpenChanges    string
}

// HandoverInResult reports which rung succeeded (or that a rung-3 Brief is
// needed from the source host).
type HandoverInResult struct {
	Rung      string `json:"rung,omitempty"`
	Path      string `json:"path,omitempty"`
	Note      string `json:"note,omitempty"`
	NeedBrief bool   `json:"needBrief,omitempty"`
}

func init() {
	register(&OwnerCommand{Name: "thread.handover", Label: "Hand over",
		// SPEC 0.5 V0.45, decision 0013: only the owner starts it; the host
		// moves the context by the first rung that works.
		Available: func(t *Thread, v *View, now time.Time) string {
			if r := notArchived(t, v, now); r != "" {
				return r
			}
			switch {
			case t.Handover != nil:
				return "A handover is already going"
			case t.Running:
				return "Wait for the run to end"
			case len(t.Decisions) > 0:
				return "Answer the open question first"
			case len(t.Outbox) > 0:
				return "Wait until the agent has read your message"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			p := a.Str("profile")
			if p == "" {
				return Result{}, fmt.Errorf("%w: profile is required", ErrBadArgs)
			}
			if p == t.Profile {
				return Result{}, fmt.Errorf("%w: the thread already runs on %s", ErrBadArgs, p)
			}
			// V0.handover-revives-settled: handing over revives a settled or
			// snoozed thread (keeping Failure until handover.done so a failed
			// handover does not lose the failure).
			t.Settle = Settle{}
			t.SettleAsk = nil
			t.FallbackVisited = nil
			Unsnooze(v)
			t.Handover = &Handover{To: p, Model: a.Str("model"), At: now}
			v.SeenAt = now
			e := Effect{Kind: EffectHandover, ModelFx: &ModelFx{Model: a.Str("model")}, HandoverFx: &HandoverFx{Profile: p}}
			// V0.model-choice: the effort the owner picked for the target; absent keeps the thread's
			if _, ok := a["effort"]; ok {
				eff := a.Str("effort")
				t.Handover.Effort, e.ModelFx.Effort = &eff, &eff
			}
			return Result{Effects: []Effect{e}}, nil
		}})
}

// reduceThreadHandedOver marks the source thread handed over to another host
// and settles it (decision 0039, V0.trans-host-handover).
func reduceThreadHandedOver(r Rec, in Input, now time.Time) (Result, error) {
	a := mapArgs(in)
	toHostID := a.Str("toHostId")
	toThreadID := a.Str("toThreadId")
	if toHostID == "" || toThreadID == "" {
		return Result{}, reject(RejectBadArgs, "toHostId and toThreadId are required")
	}
	t := r.T
	t.HandedOverTo = &HandoverLink{
		HostID:   toHostID,
		HostName: a.Str("toHostName"),
		ThreadID: toThreadID,
	}
	t.Handover = nil
	t.Failure = nil
	resetAutoResumes(t)
	settleNow(t, now)
	r.V.SeenAt = now
	Unsnooze(r.V)
	data := map[string]any{
		"from":       t.Profile,
		"to":         a.Str("toProfile"),
		"fromHost":   a.Str("fromHostName"),
		"fromHostId": a.Str("fromHostId"),
		"toHost":     a.Str("toHostName"),
		"toHostId":   toHostID,
		"toThread":   toThreadID,
		"rung":       a.Str("rung"),
	}
	if m := a.Str("toModel"); m != "" {
		data["model"] = m
	}
	if c := a.Str("toCwd"); c != "" {
		data["toCwd"] = c
	}
	if n := a.Str("note"); n != "" {
		data["note"] = n
	}
	return Result{Events: []Event{{"handover", data}}, Effects: []Effect{{Kind: EffectStop}}}, nil
}

const (
	KindHandoverFailed   = "handover.failed"
	KindHandoverDone     = "handover.done"
	KindThreadHandedOver = "thread.handedOver" // decision 0039, V0.trans-host-handover
)

type HandoverDoneArgs struct {
	Profile, Model, SessionID string
	// Effort is the thread's effort from now on (V0.model-choice); nil keeps it.
	Effort *string
	Data   map[string]any
	// HostNotice, when non-empty, is queued into Feed with urgency Next
	// so a resumed session learns about a cross-host move on its next
	// turn (decision 0039, V0.trans-host-handover).
	HostNotice string
	// FirstText, when non-empty, is Fyr's first message to the new session
	// (decision 0046 §5, V0.auto-quota-fallback; replaces FirstMessage bool).
	// KindHandoverDone emits ONE ordered [FirstText, ...releaseHeld] Effects
	// slice and marks the thread Starting before afterSteps runs, eliminating
	// races between FirstText and releaseHeld while preserving SnoozeWhenDone
	// and SettleWhenDone.
	FirstText string
}

func init() {
	RegisterKind(&InputKind{Name: KindHandoverFailed, From: observed, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
		msg, _ := in.Args.(string)
		r.T.Handover = nil
		return Result{Events: []Event{{"effect.error", map[string]any{"kind": "handover", "error": msg}}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindHandoverDone, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, err := argsOf[HandoverDoneArgs](in)
		if err != nil {
			return Result{}, err
		}
		t := r.T
		t.Profile, t.Model, t.SessionID, t.Handover = a.Profile, a.Model, a.SessionID, nil
		if a.Effort != nil {
			t.Effort = *a.Effort
		}
		t.Failure = nil
		resetAutoResumes(t)
		var evs []Event
		// Decision 0046 §5: clear old unread outbox entries cleanly so the
		// new session has no orphaned ClaimDelivering / WorkGoingAt state
		// and no duplicate user timeline bubbles.
		for _, m := range t.Outbox {
			evs = append(evs, Event{"message.state", map[string]any{"id": m.ID, "state": "read"}})
		}
		t.Outbox = nil
		if a.HostNotice != "" {
			t.Feed.Enqueue(Notice{About: "thread", Key: "handover.host", Urgency: Next, What: a.HostNotice, At: now})
		}
		var fx []Effect
		if !t.Asleep() {
			if a.FirstText != "" {
				fx = append(fx, Effect{Kind: EffectSend, SendFx: &SendFx{Text: a.FirstText, From: FromHandover}})
			}
			// V0.quota-account-out: the thread left the out account; what the
			// owner wrote meanwhile goes to the new agent, strictly after FirstText.
			fx = append(fx, releaseHeld(t, now)...)
			if len(fx) > 0 {
				markStarting(t, now)
			}
		} else {
			t.Held, t.QuotaOut = nil, nil
		}
		evs = append(evs, Event{"handover", a.Data})
		return Result{Events: evs, Effects: fx}, nil
	}})
	RegisterKind(&InputKind{Name: KindThreadHandedOver, From: ownerOnly, Touch: true, Reduce: reduceThreadHandedOver})
}
