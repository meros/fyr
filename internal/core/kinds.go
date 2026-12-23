package core

import (
	"fmt"
	"maps"
	"strings"
	"time"
)

// The Input kinds of the agent's process and run: what the agent manager
// observes of the CLI (decision 0020), and the record kind any source may
// append to. Each is a guard and a reducer; the engine's one path stores and
// broadcasts the result. The kinds of every other feature (messages,
// changes, asks, views, slots, handovers, the owner's commands) are
// registered in that feature's file.

// The kinds' names.
const (
	KindRecord        = "record"
	KindHostRestarted = "host.restarted"
	KindRunStarted    = "run.started"
	KindRunEnded      = "run.ended"
	KindProcessLost   = "process.lost"
	// V0.143: the agent process stops or starts taking what Fyr writes,
	// and Fyr restarts it.
	KindUnresponsive = "agent.unresponsive"
	KindResponsive   = "agent.responsive"
	KindRestarted    = "agent.restarted"
	// V0.153: Fyr waits for a thrashing host ("" Why: it no longer waits).
	KindMachineWait = "agent.machineWait"
	// V0.session-gone: the CLI no longer has the thread's session (its
	// transcript was cleaned up); Fyr started a fresh one.
	KindSessionGone = "agent.sessionGone"
	KindGateHold    = "agent.gateHold" // V0.gate-hold-visible
	KindFrozen      = "agent.frozen"   // V0.freeze-visible
	KindTask        = "task"
	KindTaskQuiet   = "task.quiet" // V0.195: a background command waits while the thread uses no CPU
	KindSession     = "session"
	KindPlan        = "agent.plan" // V0.agent-plan: the agent's list of steps
	KindDigest      = "digest"
)

// The typed args of the kinds that are not a map.
type (
	// UnresponsiveArgs: since the process's last output, and why (V0.143).
	UnresponsiveArgs struct {
		Since  time.Time
		Reason string
	}
	// MachineWaitArgs: why Fyr waits for the machine; "" ends the wait.
	MachineWaitArgs struct{ Why string }
	// SessionGoneArgs: the session Old the CLI no longer has, the fresh
	// session New, the conversation Fyr wrote for it (Path, "" when it could
	// not), and the CLI's words (Note).
	SessionGoneArgs struct{ Old, New, Path, Note string }
	// GateHoldArgs: why the gate holds a heavy command back; "" ends the hold.
	GateHoldArgs struct{ Why string }
	// FrozenArgs: a freeze of the thread's work (Key "job" or "work") and
	// why; "" ends that freeze.
	FrozenArgs struct{ Key, Why string }
	// RestartedArgs: why Fyr restarted the process and the background
	// tasks that ended with it (V0.143).
	RestartedArgs struct {
		Why   string
		Tasks []string
	}
	// RunStartedArgs is run.started's optional payload (V0.agy-reattach-settle).
	// Prompted marks a queued prompt that started executing (session/prompt in
	// flight), distinguishing it from a CLI-initiated reactive wakeup.
	RunStartedArgs struct {
		Prompted bool
	}
	RunEndedArgs struct {
		Failure *Failure
		Git     GitFacts
		// Summary, when set, is kept as the thread's summary (V0.37).
		Summary *string
		Data    map[string]any
	}
	TaskArgs struct {
		Task Task
		Log  []Event
		// ByStop: the task ended as stopped right after the owner's Stop,
		// whose interrupt the CLI applies to every background task too
		// (V0.stop-ends-background).
		ByStop bool `json:",omitempty"`
	}
	// TaskQuietArgs is task.quiet's (V0.195): the tasks that sit quiet and
	// since when. No Since: the thread uses CPU again.
	TaskQuietArgs struct {
		IDs   []string
		Since *time.Time
	}
	SessionArgs struct{ SessionID, Model, Reads string }
	// PlanArgs is agent.plan's: the agent's whole list of steps now.
	PlanArgs struct{ Steps []PlanStep }
	// DigestArgs is one stream message's digest (agent/digest.go).
	DigestArgs struct {
		Activity, Summary string
		// ActivityKind is Activity's code (V0.state-glyphs).
		ActivityKind string
		Subagents    int
		PR           *PR
		PRs          []PR
		// Issues are the issue URLs gh issue create printed (V0.thread-issues).
		Issues []string
		Log    []Event
		// OpenBash is how many Bash calls run now, any agent's; nil: the
		// message says nothing of it (V0.no-progress).
		OpenBash *int
	}
)

func init() {
	for _, k := range []*InputKind{
		{Name: KindRecord, From: anyone, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
			evs, err := argsOf[[]Event](in)
			return Result{Events: evs}, err
		}},
		{Name: KindHostRestarted, From: observed, Untouched: true, Reduce: reduceRestarted},
		{Name: KindRunStarted, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			// V0.settled-self-turn: the CLI of a settled thread lives on for
			// its background work and can start a turn by itself; that run
			// is work again, so the thread is not settled any more.
			if r.T.Settle.At != nil {
				r.T.Settle = Settle{}
				dropSettleDone(r.T)
			}
			a, _ := in.Args.(RunStartedArgs)
			RunStarted(r.T, now)
			r.T.RunUnsolicited = !a.Prompted
			return Result{Events: []Event{{"run.started", map[string]any{"by": "agent"}}}}, nil
		}},
		{Name: KindRunEnded, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[RunEndedArgs](in)
			if err != nil {
				return Result{}, err
			}
			data := a.Data
			if a.Failure != nil {
				f := *a.Failure
				f.At = now
				a.Failure = &f
				if _, ok := data["failure"]; ok {
					data = maps.Clone(data)
					data["failure"] = a.Failure
				}
			}
			RunEnded(r.T, a.Failure, now)
			if stopped, _ := data["interrupted"].(bool); stopped && a.Failure == nil && r.V != nil {
				// V0.thread-claims: the owner stopped the run (Stop, or a
				// settle), so its end is not news to them: Finished, seen.
				r.V.SeenAt = now
			}
			r.T.Branch = a.Git.Branch
			if a.Summary != nil {
				r.T.Summary = *a.Summary
			}
			// V0.59 (3), #35: the git observer reads the folder and each
			// change's workspace into host records.
			git := a.Git
			return Result{Events: []Event{{"run.ended", data}}, Effects: []Effect{{Kind: EffectGit, GitFx: &GitFx{Git: &git}}}}, nil
		}},
		{Name: KindProcessLost, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			msg, _ := in.Args.(string)
			if a, ok := in.Args.(ProcessLostArgs); ok {
				msg = a.Message
			}
			wasFail := r.T.Failure
			var ran []Task
			for _, k := range r.T.Tasks {
				if k.Status == TaskRunning {
					ran = append(ran, k)
				}
			}
			ProcessLost(r.T, "process", msg, now)
			// V0.idle-exit-ends-tasks: the timeline says which tasks ended
			// with the process, also when no run did (an idle process killed
			// while it held background work), so the stop is never silent.
			var evs []Event
			for _, k := range ran {
				if foregroundCommand(k) { // V0.foreground-command-quiet
					continue
				}
				if cur := findTask(r.T, k.ID); cur != nil {
					cur.EndLogged = true // V0.task-end-once
				}
				evs = append(evs, Event{"task", map[string]any{"kind": "ended", "id": k.ID, "type": k.Type, "description": k.Description, "status": TaskStopped, "summary": "ended with the agent process"}})
			}
			if r.T.Failure != nil && r.T.Failure != wasFail {
				evs = append(evs, Event{"run.ended", map[string]any{"failure": map[string]any{"class": "process", "message": msg}}})
			}
			return Result{Events: evs}, nil
		}},
		{Name: KindUnresponsive, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[UnresponsiveArgs](in)
			if err != nil {
				return Result{}, err
			}
			r.T.Unresponsive = &Unresponsive{Since: a.Since, At: now, Reason: a.Reason}
			r.T.ActivityAt = now
			return Result{Events: []Event{{"agent.unresponsive", map[string]any{"since": a.Since, "reason": a.Reason}}}}, nil
		}},
		{Name: KindResponsive, From: observed, Reduce: func(r Rec, _ Input, _ time.Time) (Result, error) {
			if r.T.Unresponsive == nil {
				return Result{}, nil
			}
			r.T.Unresponsive = nil
			return Result{Events: []Event{{"agent.responsive", map[string]any{}}}}, nil
		}},
		{Name: KindMachineWait, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[MachineWaitArgs](in)
			if err != nil {
				return Result{}, err
			}
			if a.Why == "" {
				if r.T.MachineWait == nil {
					return Result{}, nil
				}
				r.T.MachineWait = nil
				return Result{Events: []Event{{"agent.machineWait", map[string]any{"done": true}}}}, nil
			}
			if r.T.Asleep() {
				return Result{}, nil
			}
			if r.T.MachineWait != nil && r.T.MachineWait.Why == a.Why {
				return Result{}, nil
			}
			r.T.MachineWait = &MachineWait{Since: now, Why: a.Why}
			return Result{Events: []Event{{"agent.machineWait", map[string]any{"why": a.Why}}}}, nil
		}},
		{Name: KindSessionGone, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[SessionGoneArgs](in)
			if err != nil {
				return Result{}, err
			}
			t := r.T
			t.SessionID = a.New
			what := "Your earlier session of this thread is gone (the CLI no longer has its transcript), so this is a new session"
			if t.Title != "" {
				what += fmt.Sprintf(" of the thread %q", t.Title)
			}
			if a.Path != "" {
				what += ". The conversation so far is in " + a.Path + " (Fyr wrote it from the thread's log): read it first, then go on from where it stopped."
			} else {
				what += ", and Fyr could not write the conversation so far: ask the owner where things stand if the rest of this message does not say."
			}
			t.Feed.Enqueue(Notice{About: "thread", Key: "session.gone", Urgency: Next, What: what, At: now})
			return Result{Events: []Event{{"session.gone", map[string]any{"old": a.Old, "new": a.New, "path": a.Path, "note": a.Note}}}}, nil
		}},
		{Name: KindGateHold, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[GateHoldArgs](in)
			if err != nil {
				return Result{}, err
			}
			if a.Why == "" {
				if r.T.GateHold == nil {
					return Result{}, nil
				}
				r.T.GateHold = nil
				return Result{Events: []Event{{"agent.gateHold", map[string]any{"done": true}}}}, nil
			}
			if r.T.Asleep() || (r.T.GateHold != nil && r.T.GateHold.Why == a.Why) {
				return Result{}, nil
			}
			r.T.GateHold = &GateHold{Since: now, Why: a.Why}
			return Result{Events: []Event{{"agent.gateHold", map[string]any{"why": a.Why}}}}, nil
		}},
		{Name: KindFrozen, From: observed, Reduce: reduceFrozen},
		{Name: KindRestarted, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[RestartedArgs](in)
			if err != nil {
				return Result{}, err
			}
			Restarted(r.T, now)
			d := map[string]any{"why": a.Why}
			if len(a.Tasks) > 0 {
				d["tasks"] = a.Tasks
			}
			return Result{Events: []Event{{"agent.restarted", d}}}, nil
		}},
		{Name: KindTask, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[TaskArgs](in)
			if err != nil {
				return Result{}, err
			}
			prevSummary := ""
			if prev := findTask(r.T, a.Task.ID); prev != nil {
				prevSummary = prev.Summary
			}
			TaskObserved(r.T, a.Task, now)
			reportObserved(r.T, a, now) // V0.stall-on-row (2)
			return Result{Events: taskLog(r.T, a.Task.ID, prevSummary, a.Log)}, nil
		}},
		{Name: KindTaskQuiet, From: observed, Untouched: true, Reduce: reduceTaskQuiet},
		{Name: KindSession, From: observed, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
			a, err := argsOf[SessionArgs](in)
			if err != nil {
				return Result{}, err
			}
			if a.SessionID != "" {
				r.T.SessionID = a.SessionID
			}
			if a.Model != "" && r.T.Model == "" {
				r.T.Model = a.Model
			}
			if a.Reads != "" { // decision 0048: the session now running says
				r.T.Conduct.Reads = a.Reads
			}
			return Result{}, nil
		}},
		{Name: KindPlan, From: observed, Reduce: reducePlan},
		{Name: KindDigest, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[DigestArgs](in)
			if err != nil {
				return Result{}, err
			}
			t := r.T
			if a.Activity != "" && t.Running {
				t.Activity = a.Activity
				t.ActivityKind = a.ActivityKind
			}
			if a.Summary != "" {
				t.Summary = a.Summary
				if t.Running {
					t.Said = a.Summary
				}
			}
			t.Subagents += a.Subagents
			forgeDigest(t, a, now)
			for _, u := range a.Issues { // V0.thread-issues
				LinkIssue(t, Issue{URL: u, State: "OPEN", Via: IssueViaCreated}, now)
			}
			return Result{Events: a.Log}, nil
		}},
	} {
		RegisterKind(k)
	}
}

// The bounds of a kept plan: an agent's list is short, and the record is
// sent on every change of the thread.
const (
	planMaxSteps = 50
	planMaxText  = 200
)

// reducePlan keeps the agent's list of steps (V0.agent-plan): the whole list
// replaces the one before; an empty list clears it.
func reducePlan(r Rec, in Input, _ time.Time) (Result, error) {
	a, err := argsOf[PlanArgs](in)
	if err != nil {
		return Result{}, err
	}
	var steps []PlanStep
	for _, s := range a.Steps {
		text := strings.TrimSpace(s.Text)
		if text == "" {
			continue
		}
		if len(steps) == planMaxSteps {
			break
		}
		st := s.Status
		if st != StepActive && st != StepDone {
			st = StepPending
		}
		steps = append(steps, PlanStep{Text: TruncHead(text, planMaxText), Status: st})
	}
	r.T.Plan = steps
	return Result{}, nil
}

// ProcessLostArgs are process.lost's when Fyr knows more than the message:
// the host is stopping, or the owner had pressed Stop (V0.goal-rules).
type ProcessLostArgs struct {
	Message      string
	HostStopping bool
	ByOwner      bool
}

// RestartArgs are the args of host.restarted.
type RestartArgs struct {
	// Kept: the launcher's runner still holds the thread's process (V0.90),
	// so its run, its queue and its questions go on.
	Kept bool
}

// reduceRestarted repairs what the last run of the host left behind (SPEC
// 0.5 V0.6): the agent's queue (V0.33), a handover (V0.45) and live work,
// which becomes failed with class restart. A thread whose process the
// runner kept loses only its handover (V0.90). A wait for the machine ends
// either way: the start that waited lived in the last host
// (V0.machine-wait-restart).
func reduceRestarted(r Rec, in Input, now time.Time) (Result, error) {
	t := r.T
	var res Result
	a, _ := in.Args.(RestartArgs)
	// A record saved by an older build may hold PR conditions on a PR that
	// is no longer open (decision 0018); drop them so the load check is clean.
	forgeRestartRepair(t)
	// V0.gate-hold-restart: the hold lived in the last host, and so did the
	// release that was to wake the agent. An agent that ended its turn on
	// "Fyr tells you when it is its turn" would wait for a wake that no
	// longer exists, its row "Finished". Wake it now: if memory is still
	// short, the gate holds its command again and its release wakes it.
	// A thread whose run dies with this restart fails instead (below).
	if t.GateHold != nil {
		if a.Kept || (!t.Running && t.Starting == nil) {
			res.Events = append(res.Events, Event{EventSlot, map[string]any{"retry": true, "restarted": t.GateHold.Why}})
		}
		t.GateHold = nil
	}
	// V0.freeze-visible: so did the freeze. The frozen work itself is thawed
	// at the start (V0.thaw-at-start) and runs on, so no wake is owed.
	t.Frozen = nil
	if t.MachineWait != nil {
		t.MachineWait = nil
		res.Events = append(res.Events, Event{"agent.machineWait", map[string]any{"done": true}})
	}
	// V0.first-message-restart: a message the last host recorded but had not
	// yet handed to a process (it waited for the start) is delivered again,
	// to the kept process or a new one; the conversation already shows it.
	var pending []OutMsg
	for _, m := range t.Outbox {
		if m.Pending {
			pending = append(pending, m)
			res.Effects = append(res.Effects, Effect{Kind: EffectSend, SendFx: &SendFx{MessageID: m.ID, Text: m.Text, From: m.From, Attachments: m.Attachments, Resend: true}})
		}
	}
	// V0.starting-moves: the start lived in the last host. Without the
	// process the message it was to deliver is lost, so the thread fails
	// (ProcessLost below ends the start). A start whose messages are all
	// pending is not lost: the resend starts it again.
	starting := t.Starting != nil && (len(pending) == 0 || len(pending) < len(t.Outbox))
	if a.Kept {
		t.Starting = nil
		if len(pending) > 0 {
			markStarting(t, now) // the row reads Starting until the resend starts the run
		}
		if t.Handover != nil {
			t.Handover = nil
			res.Events = append(res.Events, Event{"effect.error", map[string]any{"kind": "handover", "error": "Fyr restarted during the handover"}})
		}
		return res, nil
	}
	for _, m := range t.Outbox {
		if !m.Pending {
			res.Events = append(res.Events, Event{"message.state", map[string]any{"id": m.ID, "state": "lost"}})
		}
	}
	t.Outbox = pending
	if len(pending) > 0 {
		t.Starting = nil
		markStarting(t, now)
	}
	if t.Handover != nil {
		t.Handover = nil
		res.Events = append(res.Events, Event{"effect.error", map[string]any{"kind": "handover", "error": "Fyr restarted during the handover"}})
	}
	var keep []Decision
	live := t.Running || starting
	for _, d := range t.Decisions {
		if !d.NeedsProcess() {
			keep = append(keep, d) // effect Decisions and Fyr's own questions do not need the process (5.10, V0.ask-tool)
		} else {
			live = true
		}
	}
	if !live && t.RunningTasks() == 0 {
		return res, nil
	}
	msg := "Fyr restarted during the run"
	if len(keep) != len(t.Decisions) {
		msg = "Fyr restarted while a question was open; Retry asks again"
	}
	ProcessLost(t, "restart", msg, now)
	t.Decisions = keep
	if live { // only background tasks: they stop, there was no run
		res.Events = append(res.Events, Event{"run.ended", map[string]any{"failure": t.Failure}})
	}
	return res, nil
}
