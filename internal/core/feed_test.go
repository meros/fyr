package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const fprURL = "https://github.com/o/r/pull/7"

// feedThread is an idle thread with an open PR change, its feed empty.
func feedThread() *Thread {
	th := &Thread{ID: "t", Title: "x"}
	ChangePRObserved(th, PR{URL: fprURL, Repo: "o/r", Number: 7, State: "OPEN", Checks: ChecksPending}, ct0)
	return th
}

// step reduces one Input and returns the new thread and the result.
func fstep(t *testing.T, th *Thread, in Input, now time.Time) (*Thread, Result) {
	t.Helper()
	in.Thread = th.ID
	nt, _, res, err := Reduce(th, nil, in, now)
	if err != nil {
		t.Fatalf("%s: %v", in.Kind, err)
	}
	return nt, res
}

func observePR(t *testing.T, th *Thread, p PR, now time.Time) (*Thread, Result) {
	t.Helper()
	p.URL, p.Repo, p.Number = fprURL, "o/r", 7
	return fstep(t, th, Input{Source: Observer(ObsGitHub), Kind: KindPRObserved, Args: p}, now)
}

func take(t *testing.T, th *Thread, a FeedTake, now time.Time) (*Thread, []Notice) {
	t.Helper()
	nt, res := fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindFeedTake, Args: a}, now)
	ns, _ := res.Reply.([]Notice)
	return nt, ns
}

func wakes(res Result) bool {
	return slices.ContainsFunc(res.Effects, func(e Effect) bool { return e.Kind == EffectFeed })
}

func whats(ns []Notice) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.What
	}
	return out
}

// queued is the one pending notice with the key, or fails.
func queued(t *testing.T, th *Thread, key string) Notice {
	t.Helper()
	for _, n := range th.Feed.Queue {
		if n.Key == key {
			return n
		}
	}
	t.Fatalf("no notice %s in %+v", key, th.Feed.Queue)
	return Notice{}
}

// #47: the default notice rules of decision 0020 are a table; every row
// has its test here.
func TestNoticeRules(t *testing.T) {
	t.Parallel()
	rows := map[string]func(t *testing.T){
		// reaching quota reset + buffer wakes the agent.
		"quota.continue": func(t *testing.T) {
			th := feedThread()
			th.Failure = &Failure{Class: ClassQuota, Message: "Individual quota reached. Resets in 30m.", At: ct0}
			at := ct0.Add(30*time.Minute + QuotaResumeBuffer)
			th, res := fstep(t, th, Input{Source: Observer(ObsClock), Kind: KindClock}, at)
			n := queued(t, th, "quota.continue")
			if n.Urgency != Wake || n.Budget || !wakes(res) || !strings.Contains(n.What, "provider quota has reset") {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
		},
		// a passing provider failure is retried by the clock.
		"overload.retry": func(t *testing.T) {
			th := feedThread()
			th.Failure = &Failure{Class: ClassOverloaded, Message: "API Error: 529 Overloaded.", At: ct0}
			th, res := fstep(t, th, Input{Source: Observer(ObsClock), Kind: KindClock}, ct0.Add(overloadBackoff[0]))
			n := queued(t, th, "overload.retry")
			if n.Urgency != Wake || n.Budget || !wakes(res) || !strings.Contains(n.What, "automatic retry") {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
		},
		// a background command sits quiet: an observer's wake, once.
		"task.quiet": func(t *testing.T) {
			th := feedThread()
			at := ct0.Add(-6 * time.Minute)
			th.Tasks = []Task{{ID: "b1", Description: "Wait for it", Type: "local_bash", Status: TaskRunning, Background: true, StartedAt: &at}}
			in := Input{Source: Observer(ObsHost), Kind: KindTaskQuiet, Args: TaskQuietArgs{IDs: []string{"b1"}, Since: &at}}
			th, res := fstep(t, th, in, ct0)
			n := queued(t, th, "task.quiet")
			if n.Urgency != Wake || !n.Budget || !wakes(res) || !strings.Contains(n.What, "`Wait for it`") || !strings.Contains(n.What, "6 min") {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
			th.Feed.Queue = nil
			th, res = fstep(t, th, in, ct0)
			if len(th.Feed.Queue) != 0 || wakes(res) {
				t.Fatalf("told twice: %+v", th.Feed.Queue)
			}
		},
		// a subagent's report that will not come: a
		// budgeted wake in place of the hand-back's, once.
		"task.report": func(t *testing.T) {
			th := reportLater(t, agentThread(), "a1", ct0)
			th, res := fstep(t, th, Input{Source: Observer(ObsClock), Kind: KindClock}, ct0.Add(ReportLostAfter))
			if n := queued(t, th, "task.report:a1"); n.Urgency != Wake || !n.Budget || !wakes(res) {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
		},
		// the agent process died (killed while
		// idle, or with a run) and took its background work with it. One
		// wake per loss names every task it ended; a task already stopped
		// (the owner's Stop told it) or a foreground one says nothing, and a
		// settled or archived thread is not told.
		"task.lost": func(t *testing.T) {
			lost := Input{Source: Observer(ObsProcess), Kind: KindProcessLost, Args: "signal: killed"}
			tasks := func() []Task {
				return []Task{
					{ID: "b1", Description: "make test", Type: "local_bash", Status: TaskRunning, Background: true},
					{ID: "a1", Description: "Audit sources", Type: "local_agent", Status: TaskRunning, Background: true},
					{ID: "s1", Description: "Stopped earlier", Type: "local_bash", Status: TaskStopped, Background: true},
					{ID: "f1", Description: "foreground", Type: "local_bash", Status: TaskRunning},
				}
			}
			th := feedThread()
			th.Tasks = tasks()
			th, res := fstep(t, th, lost, ct0)
			var got []Notice
			for _, n := range th.Feed.Queue {
				if strings.HasPrefix(n.Key, "task.lost") {
					got = append(got, n)
				}
			}
			if len(got) != 1 || !wakes(res) {
				t.Fatalf("want one waking task.lost notice, got %+v wakes=%v", got, wakes(res))
			}
			n := got[0]
			if n.Urgency != Wake || !n.Budget ||
				!strings.Contains(n.What, `background command "make test" (task b1)`) ||
				!strings.Contains(n.What, `background agent "Audit sources" (task a1)`) ||
				strings.Contains(n.What, "s1") || strings.Contains(n.What, "f1") ||
				!strings.Contains(n.What, "ended with the agent process") || !strings.Contains(n.What, "tell the owner") {
				t.Fatalf("notice %+v", n)
			}
			// The same loss seen again (nothing runs now) says nothing more.
			th.Feed.Queue = nil
			th, _ = fstep(t, th, lost, ct0)
			if len(th.Feed.Queue) != 0 {
				t.Fatalf("told twice: %+v", th.Feed.Queue)
			}
			for name, sleep := range map[string]func(*Thread){
				"settled":  func(th *Thread) { th.Settle.At = &ct0 },
				"archived": func(th *Thread) { th.ArchivedAt = &ct0 },
			} {
				th := feedThread()
				th.Tasks = tasks()
				sleep(th)
				th, res := fstep(t, th, lost, ct0)
				if len(th.Feed.Queue) != 0 || wakes(res) {
					t.Fatalf("%s thread told: %+v", name, th.Feed.Queue)
				}
			}
		},
		// the owner's Stop also killed a background
		// agent. Told with the next message (Next, never a wake: the owner
		// just stopped the agent), once; a task the agent stopped itself
		// (no ByStop) or that finished says nothing.
		"task.stopped": func(t *testing.T) {
			th := feedThread()
			th.Tasks = []Task{
				{ID: "a1", Description: "Audit sources A–G", Type: "local_agent", Status: TaskRunning, Background: true},
				{ID: "a2", Description: "Own stop", Type: "local_agent", Status: TaskRunning, Background: true},
			}
			stop := func(id string, by bool) Input {
				return Input{Source: Observer(ObsProcess), Kind: KindTask, Args: TaskArgs{Task: Task{ID: id, Status: TaskStopped}, ByStop: by}}
			}
			th, res := fstep(t, th, stop("a1", true), ct0)
			n := queued(t, th, "task.stopped:a1")
			if n.Urgency != Next || wakes(res) || !strings.Contains(n.What, `background agent "Audit sources A–G" (task a1)`) || !strings.Contains(n.What, "Start it again") {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
			th.Feed.Queue = nil
			th, _ = fstep(t, th, stop("a1", true), ct0) // the CLI's task_notification after task_updated
			th, _ = fstep(t, th, stop("a2", false), ct0)
			if len(th.Feed.Queue) != 0 {
				t.Fatalf("told for a repeat or the agent's own stop: %+v", th.Feed.Queue)
			}
		},
		// The result of an effect the agent asked for, or of an action
		// anyone pressed on its records: wake.
		"result": func(t *testing.T) {
			th := feedThread()
			req := &EffectReq{Action: FyrMerge, Args: map[string]any{"pr": fprURL}}
			th, res := fstep(t, th, Input{Source: FromEffect("fx_1"), Kind: KindEffectResult, Args: EffectResult{Effect: Effect{ID: "fx_1", Kind: EffectRun, Allow: true, RunFx: &RunFx{Request: req}}, OK: true, Text: "Merged."}}, ct0)
			n := queued(t, th, "result:pr.merge:PR #7")
			if n.Urgency != Wake || n.What != "Your change_request pr.merge on PR #7 succeeded: Merged." || !wakes(res) {
				t.Fatalf("agent's request: %+v wakes=%v", n, wakes(res))
			}
			c := &th.Changes[0]
			spec := ActionSpec{ID: "e2e", Label: "Run e2e", Run: RunScript, Argv: []string{"make", "e2e"}}
			press := &Press{On: c.ID, Title: `the change "x"`, Action: spec}
			th, _ = fstep(t, th, Input{Source: FromEffect("fx_2"), Kind: KindEffectResult, Args: EffectResult{Effect: Effect{ID: "fx_2", Kind: EffectScript, Press: press}, OK: false, Exit: 2, Text: "ok 1\nFAIL login"}}, ct0)
			n = queued(t, th, "result:"+c.ID+":e2e")
			if n.Urgency != Wake || n.About != "change:"+c.ID || !strings.HasPrefix(n.What, `The owner ran "Run e2e" on the change "x": it failed (exit 2): ok 1`) {
				t.Fatalf("owner's press: %+v", n)
			}
			// The owner declining the agent's request is its result too.
			th2, _ := fstep(t, feedThread(), Input{Source: FromEffect("fx_3"), Kind: KindEffectResult, Args: EffectResult{Effect: Effect{ID: "fx_3", Kind: EffectRun, RunFx: &RunFx{Request: req}}, OK: false}}, ct0)
			if n := queued(t, th2, "result:pr.merge:PR #7"); !strings.Contains(n.What, "was declined by the owner") {
				t.Fatalf("declined: %+v", n)
			}
		},
		// a long run's start notice waits for the next delivery.
		// The queue path (idle, tool call, the result replacing it) is
		// TestRunRequestLongNoticeWaitsForNext.
		"result.long": func(t *testing.T) {
			ns := longRunNotices(Reduced{Events: []Event{{Type: EventActionLong, Data: map[string]any{"action": "run-1", "why": "Build"}}}})
			if len(ns) != 1 || ns[0].Key != "result:thread:run-1" || !strings.Contains(ns[0].What, "still runs") {
				t.Fatalf("notice %+v", ns)
			}
		},
		// a slot the agent queued for is its own: wake.
		"quiet": func(t *testing.T) {
			th := feedThread()
			th.Quiet = &QuietTurn{Rule: "w_1", From: ct0, Until: ct0.Add(time.Minute)}
			th, res := fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindQuietEnd, Args: QuietEndArgs{Report: "The computer stayed calm.", Tell: true}}, ct0)
			if n := queued(t, th, "quiet"); !wakes(res) || !strings.Contains(n.What, "stayed calm") {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
		},
		"slot": func(t *testing.T) {
			th, res := fstep(t, feedThread(), Input{Source: Observer(ObsHost), Kind: KindSlotGranted, Args: "test"}, ct0)
			n := queued(t, th, "slot")
			if n.Urgency != Wake || n.What != "Your test job is admitted now: run the command again." || !wakes(res) {
				t.Fatalf("slot: %+v wakes=%v", n, wakes(res))
			}
		},
		// The agent's own watch fired: what it asked for, so wake.
		"watch": func(t *testing.T) {
			th := feedThread()
			at := ct0.Add(time.Hour)
			th, _ = fstep(t, th, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_1", When: When{Kind: WhenAt, At: &at}, Then: "notify", Note: "check the deploy"}}, ct0)
			if len(th.Feed.Queue) != 0 {
				t.Fatalf("arming queued %+v", th.Feed.Queue)
			}
			th, res := fstep(t, th, Input{Source: Observer(ObsClock), Kind: KindClock}, at)
			n := queued(t, th, "rule:w_1")
			if n.Urgency != Wake || n.Self || n.What != "Your watch w_1 fired: check the deploy." || !wakes(res) {
				t.Fatalf("watch: %+v", n)
			}
		},
		// A fact that makes the change fail or block: wake. A closed PR is
		// done, not a failure: next.
		"fact.blocks": func(t *testing.T) {
			th, res := observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksFail, Conflict: true, Review: "CHANGES_REQUESTED"}, ct0)
			ci := queued(t, th, "cond:"+th.Changes[0].ID+":checks")
			if ci.Urgency != Wake || ci.What != "CI on PR #7: failed." || !wakes(res) {
				t.Fatalf("CI: %+v", ci)
			}
			if n := queued(t, th, "cond:"+th.Changes[0].ID+":conflict"); n.What != "Merge conflicts on PR #7: conflicting." {
				t.Fatalf("conflict: %+v", n)
			}
			th, _ = observePR(t, feedThread(), PR{State: "CLOSED", Checks: ChecksPending}, ct0)
			if n := queued(t, th, "phase:"+th.Changes[0].ID); n.Urgency != Next || n.What != "PR #7: closed." {
				t.Fatalf("closed: %+v", n)
			}
		},
		// A fact that moves the change forward: next. Coalesced with what is
		// pending on the same key; the last state decides.
		"fact.moves": func(t *testing.T) {
			th, _ := observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksFail}, ct0)
			th, _ = observePR(t, th, PR{State: "OPEN", Checks: ChecksPass}, ct0.Add(time.Minute))
			ci := queued(t, th, "cond:"+th.Changes[0].ID+":checks")
			if ci.What != "CI on PR #7: failed → passed." || ci.Urgency != Next || len(th.Feed.Queue) != 1 {
				t.Fatalf("coalesced: %+v", th.Feed.Queue)
			}
			th, _ = observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksPass}, ct0)
			th, _ = observePR(t, th, PR{State: "MERGED", Checks: ChecksPass, MergeSHA: "m1"}, ct0.Add(time.Minute))
			if n := queued(t, th, "cond:"+th.Changes[0].ID+":checks"); n.Urgency != Next || n.What != "CI on PR #7: passed." {
				t.Fatalf("passed: %+v", n)
			}
			if n := queued(t, th, "phase:"+th.Changes[0].ID); n.Urgency != Next || n.What != "PR #7: merged." {
				t.Fatalf("merged: %+v", n)
			}
		},
		// the Stop hook still delivers the view upkeep and no
		// longer asks for the changes; an open agent change is no upkeep.
		"upkeep.stop": func(t *testing.T) {
			th := feedThread()
			th.Live = &LiveView{Enabled: true}
			OpenChange(th, ChangeOpen{Key: "k8s:x", Kind: KindInfra, Title: "x"}, ByAgent, ct0)
			RunStarted(th, ct0.Add(time.Minute))
			_, ns := take(t, th, FeedTake{At: AtStop, View: true, Changes: true}, ct0.Add(2*time.Minute))
			if got := whats(ns); !slices.Equal(got, []string{ViewStopText}) || ns[0].Urgency != Stop {
				t.Fatalf("stop: %q", got)
			}
			if _, ns := take(t, th, FeedTake{At: AtStop}, ct0.Add(2*time.Minute)); len(ns) != 0 {
				t.Fatalf("a process without the tools was asked: %q", whats(ns))
			}
			if _, ns := take(t, th, FeedTake{At: AtTool, View: true, Changes: true}, ct0.Add(2*time.Minute)); len(ns) != 0 {
				t.Fatalf("stop notices at a tool call: %q", whats(ns))
			}
			ViewChecked(th, ct0.Add(90*time.Second))
			if _, ns := take(t, th, FeedTake{At: AtStop, View: true, Changes: true}, ct0.Add(2*time.Minute)); len(ns) != 0 {
				t.Fatalf("touched this run: %q", whats(ns))
			}
		},
		// A long turn without touching the view or the changes: a reminder
		// at a tool call, at most one per ReminderAfter.
		"upkeep.reminder": func(t *testing.T) {
			th := feedThread()
			th.Live = &LiveView{Enabled: true}
			RunStarted(th, ct0)
			a := FeedTake{At: AtTool, View: true}
			if _, ns := take(t, th, a, ct0.Add(ReminderAfter-time.Second)); len(ns) != 0 {
				t.Fatal("due before the interval")
			}
			th, ns := take(t, th, a, ct0.Add(ReminderAfter))
			if !slices.Equal(whats(ns), []string{ViewReminderText}) {
				t.Fatalf("not due after the interval: %q", whats(ns))
			}
			if _, ns := take(t, th, a, ct0.Add(ReminderAfter+time.Minute)); len(ns) != 0 {
				t.Fatal("a second reminder within the interval")
			}
			ViewChecked(th, ct0.Add(ReminderAfter+3*time.Minute))
			if _, ns := take(t, th, a, ct0.Add(2*ReminderAfter+time.Minute)); len(ns) != 0 {
				t.Fatal("due although the view changed 2 minutes ago")
			}
			if _, ns := take(t, th, FeedTake{At: AtTool}, ct0.Add(time.Hour)); len(ns) != 0 {
				t.Fatal("due without the view's tools")
			}
			RunEnded(th, nil, ct0.Add(time.Hour))
			if _, ns := take(t, th, a, ct0.Add(2*time.Hour)); len(ns) != 0 {
				t.Fatal("due outside a run")
			}
		},
		// A change by the owner to the thread's settings, project or settle
		// #35: a host record the thread shows merged or went: next. A change
		// of the thread that follows the record speaks for it instead.
		"record": func(t *testing.T) {
			was := Change{ID: "c_rec", Key: "git:github.com/o/r#feat", Kind: KindCode, Branch: "feat", Phase: PhaseWorking, PhaseBy: ByObserved, Targets: []string{"repo:github.com/o/r"}}
			merged := was
			merged.Phase = PhaseLanded
			gone := was
			gone.Phase = PhaseAbandoned
			src := Observer(ObsGit)
			th := &Thread{ID: "t"}
			th, _ = fstep(t, th, Input{Source: src, Kind: KindChangeObserved, Args: ChangeObservedArgs{After: was}}, ct0)
			if len(th.Refs) != 1 || len(th.Feed.Queue) != 0 {
				t.Fatalf("a new record: refs %+v, queue %+v", th.Refs, th.Feed.Queue)
			}
			th, res := fstep(t, th, Input{Source: src, Kind: KindChangeObserved, Args: ChangeObservedArgs{Before: &was, After: merged}}, ct0)
			if n := queued(t, th, "phase:c_rec"); n.Urgency != Next || n.What != "Branch feat: merged." || wakes(res) || !th.Refs[0].Ended {
				t.Fatalf("merged: %+v, refs %+v", n, th.Refs)
			}
			th = &Thread{ID: "t2"}
			th, _ = fstep(t, th, Input{Source: src, Kind: KindChangeObserved, Args: ChangeObservedArgs{After: was}}, ct0)
			th, _ = fstep(t, th, Input{Source: FromAgent, Kind: KindChangeOpen, Args: ChangeOpenArgs{Open: ChangeOpen{Key: "fix", Kind: KindCode, Title: "Fix", Branch: "feat"}}}, ct0)
			th, _ = fstep(t, th, Input{Source: src, Kind: KindChangeObserved, Args: ChangeObservedArgs{Before: &was, After: gone}}, ct0)
			c := FindChange(th, "fix")
			if c.Observed != "c_rec" || c.Phase != PhaseAbandoned || len(th.Feed.Queue) != 1 || th.Feed.Queue[0].Key != "phase:"+c.ID || th.Feed.Queue[0].Urgency != Next {
				t.Fatalf("follower: %+v, queue %+v", c, th.Feed.Queue)
			}
		},
		// state: next, which wakes nobody; unsettle too.
		// an agent message that asks the owner to run a
		// command in prose: the tool's name at the next step.
		"runrequest": func(t *testing.T) {
			msg := map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "```\n! ls\n```"}}}}
			th, res := fstep(t, feedThread(), Input{Source: Observer(ObsProcess), Kind: KindDigest, Args: DigestArgs{Log: []Event{{"msg", msg}}}}, ct0)
			if n := queued(t, th, "prose-command"); n.Urgency != Next || n.What != ProseCommandText || wakes(res) {
				t.Fatalf("prose command: %+v", n)
			}
		},
		"owner": func(t *testing.T) {
			th, res := fstep(t, feedThread(), Input{Source: FromOwner, Kind: "thread.rename", Args: Args{"title": "Login fix"}}, ct0)
			if n := queued(t, th, "owner:title"); n.Urgency != Next || n.What != `The owner renamed this thread to "Login fix".` || wakes(res) {
				t.Fatalf("rename: %+v", n)
			}
			th, _ = take(t, th, FeedTake{At: AtIdle}, ct0)
			th, res = fstep(t, th, Input{Source: FromOwner, Kind: "thread.settle", Args: Args{"now": true}}, ct0)
			if n := queued(t, th, "owner:settle"); n.What != "The owner set this thread: settled." || wakes(res) {
				t.Fatalf("settle: %+v wakes=%v", n, wakes(res))
			}
			if _, ns := take(t, th, FeedTake{At: AtIdle}, ct0); len(ns) != 0 {
				t.Fatalf("a settled thread was woken: %q", whats(ns))
			}
			th, res = fstep(t, th, Input{Source: FromOwner, Kind: "thread.unsettle"}, ct0)
			if n := queued(t, th, "owner:settle"); n.What != "The owner set this thread: settled → not settled." || wakes(res) {
				t.Fatalf("revived: %+v wakes=%v", n, wakes(res))
			}
			// Settle on an idle thread with an open PR is "settle when
			// merged", which leaves the thread awake; its notice never wakes it.
			th = feedThread()
			th.MainChange = th.Changes[0].ID
			th, res = fstep(t, th, Input{Source: FromOwner, Kind: "thread.settleWhenMerged"}, ct0)
			if n := queued(t, th, "owner:settle"); n.What != "The owner set this thread: settles when its PR merges." || !n.Self || wakes(res) {
				t.Fatalf("settle when merged: %+v wakes=%v", n, wakes(res))
			}
			if _, ns := take(t, th, FeedTake{At: AtIdle}, ct0); len(ns) != 0 {
				t.Fatalf("the owner's settle woke the agent: %q", whats(ns))
			}
			th, res = fstep(t, th, Input{Source: FromOwner, Kind: "thread.unsettle"}, ct0)
			if n := queued(t, th, "owner:settle"); n.Self || wakes(res) {
				t.Fatalf("unsettle after settle when merged: %+v wakes=%v", n, wakes(res))
			}
		},
		// "merge" in the agent's text, no ask:
		// it wakes the agent with the call to make.
		"mergetext": func(t *testing.T) {
			th := feedThread()
			th.RunEnds = 1
			th, res := fstep(t, th, Input{Source: Observer(ObsMergeText), Kind: KindMergeText, Args: MergeTextArgs{Run: 1}}, ct0)
			if n := queued(t, th, "merge-text"); n.Urgency != Wake || !strings.Contains(n.What, "mcp__fyr__change_request") || !wakes(res) {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
		},
		// gh is not signed in: one line at the next
		// tool call, not again while it stays the same.
		"setup": func(t *testing.T) {
			th := feedThread()
			in := Input{Source: Observer(ObsProcess), Kind: KindSetup, Args: "gh is not signed in on this host"}
			th, res := fstep(t, th, in, ct0)
			if n := queued(t, th, "setup"); n.Urgency != Next || n.What != "gh is not signed in on this host" || wakes(res) {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
			th.Feed.Queue = nil
			th, _ = fstep(t, th, in, ct0)
			if len(th.Feed.Queue) != 0 {
				t.Fatalf("told twice: %+v", th.Feed.Queue)
			}
		},
		// a live run silent for NoProgressAfter: one line at
		// its next tool call, the stuck one's end.
		"noprogress": func(t *testing.T) {
			th := feedThread()
			th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunStarted}, ct0)
			th, res := fstep(t, th, Input{Source: Observer(ObsClock), Kind: KindClock}, ct0.Add(NoProgressAfter))
			if n := queued(t, th, "no-progress"); n.Urgency != Next || !strings.Contains(n.What, "no progress for 20 min") || wakes(res) {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
		},
		// a third separate piece of work: one line at the
		// next tool call (split_test.go has the cases).
		"split": func(t *testing.T) {
			th := feedThread()
			var res Result
			for _, k := range []string{"a", "b", "c"} {
				th, res = fstep(t, th, Input{Source: FromAgent, Kind: KindChangeOpen, Args: ChangeOpenArgs{Open: ChangeOpen{Key: k, Kind: KindCode, Title: k, Branch: k}}}, ct0)
			}
			if n := queued(t, th, "split"); n.Urgency != Next || !strings.Contains(n.What, "mcp__fyr__thread_new") || wakes(res) {
				t.Fatalf("notice %+v wakes=%v", n, wakes(res))
			}
		},
	}
	// joining and passing a train is next; breaking it,
	// or being left out for a conflict, wakes the agent. A push takes the
	// change out of the train, and an old train's word is then not applied.
	trainStep := func(t *testing.T, th *Thread, head string, st CondStatus, why string) (*Thread, Result) {
		t.Helper()
		return fstep(t, th, Input{Source: Observer(ObsHost), Kind: KindTrainObserved, Args: TrainObservedArgs{PR: fprURL, Head: head, Status: st, Reason: why}}, ct0)
	}
	rows["train.moves"] = func(t *testing.T) {
		th, _ := observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksPending, Head: "aaa1111"}, ct0)
		th.Feed.Queue = nil
		th, res := trainStep(t, th, "aaa1111", CondPending, "in merge train train-7 (#7 #8 #9): do not push to catch up with main")
		n := queued(t, th, "train:"+th.Changes[0].ID)
		if n.Urgency != Next || wakes(res) || !strings.Contains(n.What, "do not push to catch up") {
			t.Fatalf("joined: %+v wakes=%v", n, wakes(res))
		}
		th.Feed.Queue = nil
		th, _ = trainStep(t, th, "aaa1111", CondPending, "in merge train train-7 (#7 #8 #9): do not push to catch up with main")
		if len(th.Feed.Queue) != 0 {
			t.Fatalf("told twice: %+v", th.Feed.Queue)
		}
		th, _ = observePR(t, th, PR{State: "OPEN", Checks: ChecksPending, Head: "bbb2222"}, ct0)
		if condition(&th.Changes[0], CondTrain) != nil {
			t.Fatalf("a push left the train condition: %+v", th.Changes[0].Conditions)
		}
		th.Feed.Queue = nil
		th, _ = trainStep(t, th, "aaa1111", CondOK, "passed in train-7")
		if condition(&th.Changes[0], CondTrain) != nil || len(th.Feed.Queue) != 0 {
			t.Fatalf("an old head's train was applied: %+v", th.Changes[0].Conditions)
		}
	}
	rows["train.blocks"] = func(t *testing.T) {
		th, _ := observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksPending, Head: "aaa1111"}, ct0)
		th.Feed.Queue = nil
		th, res := trainStep(t, th, "aaa1111", CondFail, "breaks merge train train-7: main + #5 #7 fails the gate")
		n := queued(t, th, "train:"+th.Changes[0].ID)
		if n.Urgency != Wake || !wakes(res) || !strings.Contains(n.What, "breaks merge train") {
			t.Fatalf("broke: %+v wakes=%v", n, wakes(res))
		}
		if b := th.Changes[0].Blocking(); b == "" {
			t.Fatal("a member that broke the train does not block its thread")
		}
	}
	// a wake dropped on a settled thread is told at
	// the next run; it never wakes the agent.
	rows["watch.dropped"] = func(t *testing.T) {
		th := feedThread()
		at := ct0.Add(-3 * time.Hour)
		th.Settle = Settle{At: &at}
		th.Rules = []Rule{{ID: "w_9", Purpose: PurposeWatch, CreatedBy: ByAgent, After: AfterDisarm, Status: RuleArmed,
			When: When{Kind: WhenAt, At: &at}, Then: Then{Kind: KindRuleNotify, Args: map[string]any{"note": "ping"}}}}
		th, res := fstep(t, th, Input{Source: Observer(ObsClock), Kind: KindClock}, ct0)
		n := queued(t, th, "rule:w_9")
		if n.Urgency != Next || wakes(res) || !strings.Contains(n.What, "dropped") {
			t.Fatalf("dropped: %+v wakes=%v", n, wakes(res))
		}
	}
	// a member hears about its goal at its next turn; only
	// the lead of a goal without points is woken.
	rows["goal"] = func(t *testing.T) {
		for _, wake := range []bool{true, false} {
			th, res := fstep(t, feedThread(), Input{Source: Observer(ObsHost), Kind: KindGoalTold, Args: GoalToldArgs{What: "A line.", Wake: wake}}, ct0)
			if n := queued(t, th, "goal"); n.What != "A line." || wakes(res) != wake {
				t.Fatalf("wake %v: notice %+v wakes=%v", wake, n, wakes(res))
			}
		}
	}
	// the agent a goal's rule starts again is told why.
	rows["goal.restart"] = func(t *testing.T) {
		th := &Thread{ID: "t1", SessionID: "s", Conversation: Conversation{Running: true, RunStartedAt: &ruleOn}}
		th, res := reduceIn(t, ruledGoal(nil), th, Input{Source: Observer(ObsProcess), Kind: KindProcessLost, Args: ProcessLostArgs{Message: "signal: killed"}}, goalNow)
		if n := queued(t, th, "goal.restart"); !wakes(res) || !strings.Contains(n.What, "signal: killed") {
			t.Fatalf("notice %+v wakes=%v", n, wakes(res))
		}
	}
	// another thread's hold tells a working agent at its
	// next tool call and never wakes an idle one; the end wakes it.
	rows["hold"] = func(t *testing.T) {
		from := func(kind string, th *Thread) (*Thread, Result) {
			return fstep(t, th, Input{Source: FromAgent, From: "t_lead", Kind: kind, Args: Args{"why": "the host is busy", "fromTitle": "Lead"}}, ct0)
		}
		th, res := from(KindHold, feedThread())
		if n := queued(t, th, "hold"); n.Urgency != Next || wakes(res) || !strings.Contains(n.What, "On hold by Lead: the host is busy") {
			t.Fatalf("held: %+v wakes=%v", n, wakes(res))
		}
		th, res = from(KindResume, th)
		if n := queued(t, th, "hold"); n.Urgency != Wake || !wakes(res) || !strings.Contains(n.What, "is over") || len(th.Feed.Queue) != 1 {
			t.Fatalf("resumed: %+v wakes=%v", th.Feed.Queue, wakes(res))
		}
		busy := feedThread()
		busy.Tasks = []Task{{ID: "b1", Status: TaskRunning}}
		if _, res = from(KindHold, busy); !wakes(res) {
			t.Fatal("an idle agent with a build running was not told to stop it")
		}
	}
	rows["stop.ask"] = func(t *testing.T) {
		th := feedThread()
		th.Running, th.AskedByAgent = true, true
		th, res := fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, ct0)
		if n := queued(t, th, "stop.ask"); !wakes(res) || !strings.Contains(n.What, "settle_request") || len(n.What) > 200 {
			t.Fatalf("notice %+v (%d) wakes=%v", n, len(n.What), wakes(res))
		}
	}
	for _, r := range NoticeRules {
		f := rows[r.Name]
		if f == nil {
			t.Errorf("notice rule %s has no test", r.Name)
			continue
		}
		t.Run(r.Name, f)
	}
}

// #47: what the agent's own tool call causes never wakes it (no loop): its
// watch that its own change_update makes true is taken at the next tool
// call, not as a turn of its own; a failure that arrives wakes it, and
// the idle message carries both, the most urgent first.
func TestFeedLoopGuard(t *testing.T) {
	t.Parallel()
	th := feedThread()
	th, _ = fstep(t, th, Input{Source: FromAgent, Kind: KindChangeOpen, Args: ChangeOpenArgs{Open: ChangeOpen{Key: "doc:x", Kind: KindCode, Title: "Doc", Branch: "docs"}}}, ct0)
	c := FindChange(th, "doc:x")
	th, _ = fstep(t, th, Input{Source: FromAgent, Kind: KindRuleArm, Args: RuleArmArgs{ID: "w_1", When: When{Kind: WhenReached, Change: c.ID, Phase: PhaseReview}, Then: "notify", Note: "ask for review"}}, ct0)
	th, res := fstep(t, th, Input{Source: FromAgent, Kind: KindChangeUpdate, Args: ChangeUpdateArgs{Change: c.ID, Update: ChangeUpdate{Phase: PhaseReview}}}, ct0)
	if n := queued(t, th, "rule:w_1"); !n.Self || wakes(res) {
		t.Fatalf("own watch: %+v wakes=%v", n, wakes(res))
	}
	if _, ns := take(t, th, FeedTake{At: AtIdle}, ct0); len(ns) != 0 {
		t.Fatalf("the agent's own call woke it: %q", whats(ns))
	}
	if _, ns := take(t, th, FeedTake{At: AtTool}, ct0); len(ns) != 1 {
		t.Fatalf("not taken at the next tool call: %q", whats(ns))
	}
	th, res = observePR(t, th, PR{State: "OPEN", Checks: ChecksFail}, ct0)
	if !wakes(res) {
		t.Fatal("a fact did not wake the agent")
	}
	th, ns := take(t, th, FeedTake{At: AtIdle}, ct0)
	if got := whats(ns); len(got) != 2 || ns[0].Key != "rule:w_1" || got[1] != "CI on PR #7: failed." {
		t.Fatalf("idle delivery: %q", got)
	}
	if len(th.Feed.Queue) != 0 {
		t.Fatalf("left in the queue: %+v", th.Feed.Queue)
	}
	if NoticeText(ns) != "[Fyr] Your watch w_1 fired: ask for review.\n[Fyr] CI on PR #7: failed." {
		t.Fatalf("text %q", NoticeText(ns))
	}
	// The most urgent first, whatever the order they came in.
	th, _ = observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksPass}, ct0)
	req := &EffectReq{Action: FyrMerge, Args: map[string]any{"pr": fprURL}}
	th, _ = fstep(t, th, Input{Source: FromEffect("fx_1"), Kind: KindEffectResult, Args: EffectResult{Effect: Effect{ID: "fx_1", Kind: EffectRun, Allow: true, RunFx: &RunFx{Request: req}}, OK: true}}, ct0)
	if _, ns := take(t, th, FeedTake{At: AtIdle}, ct0); len(ns) != 2 || ns[0].Urgency != Wake || ns[1].Urgency != Next {
		t.Fatalf("order: %+v", ns)
	}
}

// #47: the agent's own reports, git facts of its checkout, pending checks
// and records it touched are silent: nothing is queued.
func TestFeedSilent(t *testing.T) {
	t.Parallel()
	th := feedThread()
	th, _ = fstep(t, th, Input{Source: FromAgent, Kind: KindChangeOpen, Args: ChangeOpenArgs{Open: ChangeOpen{Key: "doc:x", Kind: KindCode, Title: "Doc", Branch: "docs"}}}, ct0)
	th, _ = fstep(t, th, Input{Source: FromAgent, Kind: KindChangeUpdate, Args: ChangeUpdateArgs{Change: "doc:x", Update: ChangeUpdate{Phase: PhaseLanded, Conditions: []Condition{{Type: "lint", Status: CondFail}}}}}, ct0)
	RunStarted(th, ct0)
	th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{Git: GitFacts{Branch: "feat", Ahead: 2, Unpushed: 2, Dirty: 1, Head: "abc"}}}, ct0)
	th, _ = observePR(t, th, PR{State: "OPEN", Checks: ChecksPending}, ct0)
	if len(th.Feed.Queue) != 0 {
		t.Fatalf("queued %+v", th.Feed.Queue)
	}
}

// #47: a thread saved before the feed loads with an empty queue, and the
// queue survives a store round trip.
func TestFeedStored(t *testing.T) {
	t.Parallel()
	th, _ := observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksFail}, ct0)
	c := CloneThread(th)
	if len(c.Feed.Queue) != 1 || c.Feed.Queue[0].What != "CI on PR #7: failed." {
		t.Fatalf("round trip: %+v", c.Feed)
	}
	old := CloneThread(feedThread())
	if len(old.Feed.Queue) != 0 {
		t.Fatalf("old shape: %+v", old.Feed)
	}
}

// #47 for #17: what the feed costs the agent in a typical run of a PR:
// opened, CI fails, a fix, CI passes, the owner merges, it deploys. It
// reports characters per notice and notices per run, and keeps each notice
// one short sentence.
func TestFeedCost(t *testing.T) {
	t.Parallel()
	th := feedThread()
	var delivered []Notice
	deliver := func(at Point) {
		var ns []Notice
		th, ns = take(t, th, FeedTake{At: at, View: true, Changes: true}, ct0)
		delivered = append(delivered, ns...)
	}
	RunStarted(th, ct0)
	th, _ = observePR(t, th, PR{State: "OPEN", Checks: ChecksFail}, ct0)
	deliver(AtTool) // the agent is working: context at its next tool call
	th, _ = observePR(t, th, PR{State: "OPEN", Checks: ChecksPending, Head: "h2"}, ct0)
	th, _ = observePR(t, th, PR{State: "OPEN", Checks: ChecksPass, Head: "h2", Review: "APPROVED"}, ct0)
	th, _ = fstep(t, th, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, ct0)
	deliver(AtIdle) // passed and approved: one turn
	req := &EffectReq{Action: FyrMerge, Args: map[string]any{"pr": fprURL, "method": "squash"}}
	th, _ = fstep(t, th, Input{Source: FromEffect("fx_1"), Kind: KindEffectResult, Args: EffectResult{Effect: Effect{ID: "fx_1", Kind: EffectRun, Allow: true, ByOwner: true, RunFx: &RunFx{Request: req}}, OK: true, Text: "Merged #7."}}, ct0)
	th, _ = observePR(t, th, PR{State: "MERGED", Checks: ChecksPass, MergeSHA: "m1"}, ct0)
	deliver(AtIdle) // the merge and its result: one turn
	c := th.Changes[0]
	th, _ = fstep(t, th, Input{Source: Observer(ObsDeploy), Kind: KindDeployObserved, Args: DeployObservedArgs{Change: c.ID, Obs: DeployObs{Deployments: []Deployment{{Env: "production", State: "success", Production: true}}}}}, ct0)
	deliver(AtIdle)
	chars := 0
	for _, n := range delivered {
		chars += len(NoticeText([]Notice{n}))
		if len(n.What) > 200 {
			t.Errorf("a notice longer than 200 characters: %q", n.What)
		}
	}
	t.Logf("feed cost: %d notices, %d characters, %d per notice on average", len(delivered), chars, chars/max(len(delivered), 1))
	for _, n := range delivered {
		t.Logf("  %-6s %s", n.Urgency, n.What)
	}
	if len(delivered) > 8 {
		t.Errorf("%d notices for one PR's life; coalescing failed", len(delivered))
	}
}

// the owner turns the view on during a run; the notice asks the
// running agent to publish it now, because its process has the view tools.
func TestViewOnNoticeAsksForPublish(t *testing.T) {
	t.Parallel()
	b := &Thread{}
	a := &Thread{Live: &LiveView{Enabled: true}}
	ns := ownerNotices(Reduced{Before: b, After: a, In: Input{Source: FromOwner, Kind: "thread.setView"}})
	if len(ns) != 1 || ns[0].What != ViewOnText || !strings.Contains(ns[0].What, "view_publish") || strings.Contains(ns[0].What, "next process") {
		t.Fatalf("notices %+v", ns)
	}
}

// GitHub answers UNKNOWN while it recomputes
// mergeable; CONFLICTING, UNKNOWN, CONFLICTING is one conflict, told once,
// and UNKNOWN after a resolved read does not bring the conflict back.
func TestConflictUnknownKeepsLastKnown(t *testing.T) {
	t.Parallel()
	th, _ := observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksPending, Conflict: true}, ct0)
	key := "cond:" + th.Changes[0].ID + ":conflict"
	if n := queued(t, th, key); n.What != "Merge conflicts on PR #7: conflicting." {
		t.Fatalf("first: %+v", n)
	}
	th.Feed.Queue = nil // the agent took it
	for i, p := range []PR{
		{State: "OPEN", Checks: ChecksPending, MergeUnknown: true},
		{State: "OPEN", Checks: ChecksPending, Conflict: true},
		{State: "OPEN", Checks: ChecksPending, MergeUnknown: true},
		{State: "OPEN", Checks: ChecksPending, Conflict: true},
	} {
		th, _ = observePR(t, th, p, ct0.Add(time.Duration(i+1)*time.Minute))
		if len(th.Feed.Queue) != 0 {
			t.Fatalf("read %d: notices %v", i, whats(th.Feed.Queue))
		}
		if !th.Changes[0].PR.Conflict || th.Changes[0].Blocking() == "" {
			t.Fatalf("read %d: the conflict must stay known: %+v", i, th.Changes[0].PR)
		}
	}
	// Resolved, then UNKNOWN: still resolved, nothing new.
	th, _ = observePR(t, th, PR{State: "OPEN", Checks: ChecksPending}, ct0.Add(10*time.Minute))
	if n := queued(t, th, key); n.What != "Merge conflicts on PR #7: resolved." {
		t.Fatalf("resolved: %+v", n)
	}
	th.Feed.Queue = nil
	th, _ = observePR(t, th, PR{State: "OPEN", Checks: ChecksPending, MergeUnknown: true}, ct0.Add(11*time.Minute))
	if len(th.Feed.Queue) != 0 || th.Changes[0].PR.Conflict {
		t.Fatalf("unknown after resolved: %v %+v", whats(th.Feed.Queue), th.Changes[0].PR)
	}
}

// UNKNOWN keeps the last known conflict only on the
// same head. Pushing a new head clears stale Conflict=true and failing
// CondConflict while GitHub recomputes, without emitting a premature notice,
// then settles cleanly once GitHub answers MERGEABLE or CONFLICTING.
func TestConflictUnknownOnNewHeadClearsStaleConflict(t *testing.T) {
	t.Parallel()
	const headA = "aaaaaaa1111111"
	const headB = "bbbbbbb2222222"

	th, _ := observePR(t, feedThread(), PR{State: "OPEN", Head: headA, Checks: ChecksPass, Conflict: true, MergeState: "DIRTY"}, ct0)
	key := "cond:" + th.Changes[0].ID + ":conflict"
	if n := queued(t, th, key); n.What != "Merge conflicts on PR #7: conflicting." {
		t.Fatalf("headA conflict: %+v", n)
	}
	th.Feed.Queue = nil

	// Same head + UNKNOWN still keeps Conflict=true and Blocking() with no notice.
	th, _ = observePR(t, th, PR{State: "OPEN", Head: headA, Checks: ChecksPass, MergeUnknown: true, MergeState: "UNKNOWN"}, ct0.Add(time.Minute))
	if len(th.Feed.Queue) != 0 || !th.Changes[0].PR.Conflict || th.Changes[0].Blocking() == "" {
		t.Fatalf("same head unknown: notices=%v pr=%+v blocking=%q", whats(th.Feed.Queue), th.Changes[0].PR, th.Changes[0].Blocking())
	}

	// New head + UNKNOWN clears stale Conflict and failing CondConflict, no notice yet.
	th, _ = observePR(t, th, PR{State: "OPEN", Head: headB, Checks: ChecksPass, MergeUnknown: true, MergeState: "UNKNOWN"}, ct0.Add(2*time.Minute))
	if len(th.Feed.Queue) != 0 {
		t.Fatalf("new head unknown emitted notice: %v", whats(th.Feed.Queue))
	}
	if th.Changes[0].PR.Conflict {
		t.Fatalf("new head unknown copied stale Conflict=true: %+v", th.Changes[0].PR)
	}
	if th.Changes[0].Blocking() != "" {
		t.Fatalf("new head unknown left CondConflict blocking: %q", th.Changes[0].Blocking())
	}

	// A second UNKNOWN poll on headB stays clear with no notice.
	th, _ = observePR(t, th, PR{State: "OPEN", Head: headB, Checks: ChecksPass, MergeUnknown: true, MergeState: "UNKNOWN"}, ct0.Add(3*time.Minute))
	if len(th.Feed.Queue) != 0 || th.Changes[0].PR.Conflict || th.Changes[0].Blocking() != "" {
		t.Fatalf("second unknown on headB: notices=%v pr=%+v blocking=%q", whats(th.Feed.Queue), th.Changes[0].PR, th.Changes[0].Blocking())
	}

	t.Run("resolves when GitHub answers MERGEABLE", func(t *testing.T) {
		t.Parallel()
		resolved, _ := observePR(t, CloneThread(th), PR{State: "OPEN", Head: headB, Checks: ChecksPass, MergeState: "CLEAN"}, ct0.Add(4*time.Minute))
		if n := queued(t, resolved, key); n.What != "Merge conflicts on PR #7: resolved." {
			t.Fatalf("resolved on headB: %+v", n)
		}
		if resolved.Changes[0].PR.Conflict || resolved.Changes[0].Blocking() != "" {
			t.Fatalf("resolved state: pr=%+v blocking=%q", resolved.Changes[0].PR, resolved.Changes[0].Blocking())
		}
	})

	t.Run("wakes again if GitHub answers CONFLICTING", func(t *testing.T) {
		t.Parallel()
		still, _ := observePR(t, CloneThread(th), PR{State: "OPEN", Head: headB, Checks: ChecksPass, Conflict: true, MergeState: "DIRTY"}, ct0.Add(4*time.Minute))
		if n := queued(t, still, key); n.What != "Merge conflicts on PR #7: conflicting." {
			t.Fatalf("conflicting on headB: %+v", n)
		}
		if !still.Changes[0].PR.Conflict || still.Changes[0].Blocking() == "" {
			t.Fatalf("conflicting state: pr=%+v blocking=%q", still.Changes[0].PR, still.Changes[0].Blocking())
		}
	})
}

// each fact told to the agent is also a milestone
// event in the thread's log, once: the owner sees what the agent heard.
func TestFactMilestones(t *testing.T) {
	t.Parallel()
	milestones := func(res Result) []map[string]any {
		var out []map[string]any
		for _, ev := range res.Events {
			if ev.Type == "milestone" {
				out = append(out, ev.Data.(map[string]any))
			}
		}
		return out
	}
	th, res := observePR(t, feedThread(), PR{State: "OPEN", Checks: ChecksFail}, ct0)
	id := th.Changes[0].ID
	if ms := milestones(res); len(ms) != 1 || ms[0]["text"] != "CI on PR #7: failed" || ms[0]["ok"] != false || ms[0]["change"] != id {
		t.Fatalf("CI failed: %+v", ms)
	}
	th, res = observePR(t, th, PR{State: "OPEN", Checks: ChecksFail}, ct0.Add(time.Minute))
	if ms := milestones(res); len(ms) != 0 {
		t.Fatalf("said again with nothing new: %+v", ms)
	}
	th, res = observePR(t, th, PR{State: "OPEN", Checks: ChecksPass}, ct0.Add(2*time.Minute))
	if ms := milestones(res); len(ms) != 1 || ms[0]["text"] != "CI on PR #7: passed" || ms[0]["ok"] != true {
		t.Fatalf("CI passed: %+v", ms)
	}
	_, res = observePR(t, th, PR{State: "MERGED", Checks: ChecksPass, MergeSHA: "m1"}, ct0.Add(3*time.Minute))
	if ms := milestones(res); len(ms) != 1 || ms[0]["text"] != "PR #7: merged" || ms[0]["phase"] != "merged" {
		t.Fatalf("merged: %+v", ms)
	}
}

// V0.shutdown-feed: at a restart a wake the last host left queued is fed;
// not one on a settled thread, one that may not wake, or on a thread whose
// run died with the restart (the owner's Retry goes on).
func TestARestartFeedsTheWakeLeftInTheQueue(t *testing.T) {
	t.Parallel()
	wake := Notice{About: "thread", Key: "k", What: "The owner ran it.", Urgency: Wake, At: ct0}
	next := wake
	next.Urgency = Next
	for _, c := range []struct {
		name string
		n    Notice
		set  func(*Thread)
		kept bool
		want bool
	}{
		{name: "idle", n: wake, want: true},
		{name: "idle, process kept", n: wake, kept: true, want: true},
		{name: "nothing that wakes", n: next},
		{name: "settled", n: wake, set: func(th *Thread) { at := ct0; th.Settle.At = &at }},
		{name: "run died with the restart", n: wake, set: func(th *Thread) { th.Running = true }},
		{name: "run died as the host stopped", n: wake, set: func(th *Thread) { th.Failure = &Failure{Class: "process", At: ct0.Add(time.Second)} }},
		{name: "queued after the run died", n: wake, set: func(th *Thread) { th.Failure = &Failure{Class: "process", At: ct0.Add(-time.Second)} }, want: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			th := &Thread{ID: "t1", SessionID: "s"}
			th.Feed.Queue = []Notice{c.n}
			if c.set != nil {
				c.set(th)
			}
			_, _, res, err := Reduce(th, &View{SeenAt: ct0}, Input{Source: Observer(ObsHost), Kind: KindHostRestarted, Thread: th.ID, Args: RestartArgs{Kept: c.kept}}, ct0.Add(time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			if got := hasEffectKind(res, EffectFeed); got != c.want {
				t.Fatalf("fed %t, want %t: %+v", got, c.want, res.Effects)
			}
		})
	}
}
