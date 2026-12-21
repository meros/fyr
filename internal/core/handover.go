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
			e := Effect{Kind: EffectHandover, Profile: p, Model: a.Str("model")}
			// V0.model-choice: the effort the owner picked for the target; absent keeps the thread's
			if _, ok := a["effort"]; ok {
				eff := a.Str("effort")
				t.Handover.Effort, e.Effort = &eff, &eff
			}
			return Result{Effects: []Effect{e}}, nil
		}})
}
