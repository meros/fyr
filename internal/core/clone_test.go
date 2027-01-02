package core

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func testTimePtr(min int) *time.Time {
	t := time.Date(2026, 12, 1, 10, min, 0, 123456789, time.UTC)
	return &t
}

func fullTestThread() *Thread {
	effort := "high"
	inDef := true
	return &Thread{
		ID:            "t_1",
		Title:         "Title",
		TitleBy:       ByOwner,
		TitleAuto:     TitleAutoDone,
		LastAsker:     "local:owner",
		Cwd:           "/src/acme",
		ProjectID:     "p_1",
		ProjectManual: true,
		Owner:         Owner,
		Visibility:    "private",
		Profile:       "claude",
		Model:         "sonnet",
		Effort:        "medium",
		SessionID:     "sess_1",
		Branch:        "feat/x",
		CreatedAt:     *testTimePtr(1),
		UpdatedAt:     *testTimePtr(2),
		Conversation: Conversation{
			Running:        true,
			RunUnsolicited: true,
			Starting:       testTimePtr(3),
			RunStartedAt:   testTimePtr(4),
			Activity:       "running tests",
			ActivityKind:   "command",
			Subagents:      2,
			Summary:        "summary",
			Said:           "Reading the failing test",
			Tasks: []Task{{
				ID:          "tk_1",
				Description: "bg",
				Type:        "local_bash",
				Status:      TaskRunning,
				Activity:    "testing",
				Summary:     "ok",
				ToolUses:    3,
				Tokens:      100,
				StartedAt:   testTimePtr(5),
				UpdatedAt:   *testTimePtr(6),
				Background:  true,
				Tool:        "Bash",
				ToolUseID:   "tu_1",
				QuietSince:  testTimePtr(7),
				QuietTold:   true,
				RemoteWait:  true,
				ReportDue:   testTimePtr(8),
				ReportLost:  true,
				EndLogged:   true,
			}},
			Plan:              []PlanStep{{Text: "step 1", Status: StepActive}},
			Failure:           &Failure{Class: "api", Message: "boom", At: *testTimePtr(9)},
			QuotaResumes:      1,
			QuotaResumedAt:    testTimePtr(10),
			QuotaOut:          &QuotaOut{Account: "acct", Profile: "claude", Until: *testTimePtr(11), From: "t_0"},
			Held:              []HeldMsg{{ID: "h_1", Text: "hi", Images: []Image{{MediaType: "image/png", Data: "abc"}}, Attachments: []string{"att_1"}, At: *testTimePtr(12)}},
			FallbackVisited:   []string{"acct-a"},
			OverloadRetries:   2,
			OverloadRetriedAt: testTimePtr(13),
			GoalRestarted:     true,
			MessageLostAt:     testTimePtr(14),
			RunEnds:           4,
			RunEndedAt:        testTimePtr(14),
			Stopped:           true,
			Outbox:            []OutMsg{{ID: "m_1", State: "sent", Text: "msg", Attachments: []string{"att_2"}, Pending: true, From: "t_2"}},
			Conduct:           Conduct{Reads: "step"},
			Unresponsive:      &Unresponsive{Since: *testTimePtr(15), At: *testTimePtr(16), Reason: "silent"},
			MachineWait:       &MachineWait{Since: *testTimePtr(17), Why: "load"},
			GateHold:          &GateHold{Since: *testTimePtr(18), Why: "short"},
			Frozen:            &Frozen{Since: *testTimePtr(19), Why: "mem", Keys: []string{"job"}},
			ThawedAt:          testTimePtr(19),
			Handover:          &Handover{To: "claude-b", Model: "opus", Effort: &effort, At: *testTimePtr(20), Auto: true},
			SlotQueued:        true,
			ProgressAt:        testTimePtr(21),
			NoProgress:        &NoProgress{Since: *testTimePtr(22), Last: "tool", At: *testTimePtr(23)},
			OpenBash:          1,
		},
		ActivityAt: *testTimePtr(24),
		Decisions: []Decision{{
			ID:        "d_1",
			Kind:      DecisionApproval,
			Assignee:  Owner,
			Questions: []Question{{Question: "q?", Header: "h", Options: []Option{{Label: "yes", Description: "do it", Recommended: true}}, MultiSelect: true}},
			Tool:      "Bash",
			Input:     map[string]any{"cmd": "make test", "nested": []any{"a", map[string]any{"k": "v"}}},
			Agent:     "sub",
			JudgeNote: "check",
			Shape:     &RuleShape{Key: "bash:make", Rule: "make *"},
			Effect: &EffectReq{
				ID:     "fx_1",
				Action: FyrMerge,
				Args:   map[string]any{"pr": "https://example.com/acme/app/pull/1", "nested": map[string]any{"a": "b"}},
				Reason: "ready",
				Ask:    "d_1",
				Brief: &MergeBrief{
					What:     "harden store",
					Risk:     RiskLow,
					RiskWhy:  "tested",
					LookAt:   []LookAt{{File: "a.go", Lines: "1-2", Why: "core", Hunk: "+x"}},
					Verified: []string{"go test"},
					Evidence: []BriefShot{{Attachment: "att_1", URL: "https://example.com", Label: "after", Pair: "desktop", Title: "shot", Source: "agent"}},
				},
				Facts: &MergeFacts{
					Head:      "abc123",
					Files:     2,
					Additions: 10,
					Deletions: 5,
					Kinds:     []string{FileCode},
					Sensitive: []string{"migrate.go"},
					More:      true,
				},
			},
			Async:     true,
			CreatedAt: *testTimePtr(25),
		}},
		HeldAsks:    []Decision{{ID: "d_2", Kind: DecisionEffect, Assignee: Owner, Input: []any{"x"}, CreatedAt: *testTimePtr(26)}},
		Kept:        []KeptMsg{{ID: "kept-1", From: "t_other", Text: "hi", At: *testTimePtr(27)}},
		QuietMerge:  "c_1",
		NotYet:      map[string]string{"https://example.com/acme/app/pull/1": "deadbeef"},
		SplitNudged: true,
		LeadNudged:  "goal_1",
		NoGoalOffer: true,
		GoalActs:    []GoalAct{{Goal: "goal_1", Rule: GoalRuleSettle, At: *testTimePtr(15)}},
		DepLanded:   map[string]DepLandedFact{"t_up/c_up": {Thread: "t_up", Change: "c_up", Project: "acme-wm", Repo: "acme/acme-wm", PRURL: "https://example.com/acme/acme-wm/pull/108", PRNumber: 108, MergeSHA: "deadbeef1234", At: *testTimePtr(16)}},
		CalmFirst:   testTimePtr(18),
		Quiet:       &QuietTurn{Rule: "w_1", From: *testTimePtr(17), Until: *testTimePtr(18), Ended: testTimePtr(18), Report: "calm", Disturbed: true, Since: *testTimePtr(16), Again: 1},
		HostCalm:    &HostCalmFact{At: *testTimePtr(17), For: 90_000, Kind: CalmStart, Starts: []time.Time{*testTimePtr(17)}, Until: testTimePtr(18)},
		Changes: []Change{{
			ID:         "c_1",
			Key:        "app:feat",
			Kind:       KindCode,
			Title:      "Feat",
			Targets:    []string{"repo:example.com/acme/app"},
			Branch:     "feat/x",
			Revisions:  []Revision{{ID: "rev1", Summary: "s", URL: "https://example.com/1", By: ByAgent, At: *testTimePtr(27)}},
			Phase:      PhaseWorking,
			Label:      "wip",
			Conditions: []Condition{{Type: CondChecks, Status: CondOK, Reason: "green", Source: "gh", At: *testTimePtr(28)}},
			Evidence:   []Evidence{{Kind: "pr", URL: "https://example.com/acme/app/pull/1", Attachment: "att_1", Title: "PR"}},
			Group:      "g_1",
			After:      []string{"c_0"},
			Sensitive:  "migration",
			TrainFresh: &TrainFresh{Head: "h1", Main: "m1"},
			TrainTold:  TrainTold{Passed: "h1", LeftOut: "h0"},
			PR: &PR{
				URL:               "https://example.com/acme/app/pull/1",
				Repo:              "acme/app",
				Number:            1,
				Title:             "PR 1",
				State:             PROpen,
				Checks:            ChecksPass,
				Review:            "APPROVED",
				Conflict:          true,
				MergeUnknown:      true,
				Branch:            "feat/x",
				CheckedAt:         testTimePtr(29),
				Head:              "h1",
				MergeSHA:          "m1",
				MergedAt:          testTimePtr(30),
				Draft:             true,
				MergeState:        "CLEAN",
				AutoMerge:         true,
				Base:              "main",
				Stacked:           true,
				InDefault:         &inDef,
				BaseOpen:          2,
				ChecksDone:        3,
				ChecksTotal:       3,
				FailedChecks:      []string{"lint"},
				Rules:             []string{"pull_request"},
				MissingChecks:     []string{"e2e"},
				Protected:         true,
				Approvals:         1,
				ThreadResolution:  true,
				UnresolvedThreads: 1,
				Sensitive:         true,
				MissingScope:      "workflow",
				Main:              "m0",
				MainAt:            testTimePtr(31),
				MainUnread:        true,
				CIBase:            "m0",
				CIAt:              testTimePtr(32),
				MergeParent:       "m0",
			},
			Dismissed: true,
			Actions: Actions{
				Offers: []ActionSpec{{
					ID: "a_1", On: "change", Label: "Run", Run: RunScript, Effect: "x",
					Argv: []string{"echo", "hi"}, Cwd: "/src/acme", TimeoutSec: 60,
					Prompt: "go", In: "this", Settle: true, SettleAuto: true,
					When: []Phase{PhaseWorking}, Revision: "rev1", OnOK: PhaseLanded,
					Primary: true, Request: true, Command: "echo hi", Why: "check",
					Root: true, Optional: true, By: ByAgent, Digest: "abc",
				}},
				Runs: []ActionRun{{
					On: "change", Action: "a_1", Label: "Run", By: ByOwner,
					At: *testTimePtr(33), Running: true, OK: true, Exit: 1, Output: "out", EndedAt: testTimePtr(34),
				}},
			},
			Annotations:  []Annotation{{Path: "a.go", Line: 1, EndLine: 2, Level: "failure", Message: "err", Title: "t", Check: "test"}},
			PhaseBy:      ByObserved,
			CreatedAt:    *testTimePtr(35),
			UpdatedAt:    *testTimePtr(36),
			LandedAt:     testTimePtr(37),
			Staged:       []string{"ask:dev"},
			Aliases:      []string{"alias_1"},
			Workspace:    &Workspace{Repo: "acme/app", Path: "/w/app", Branch: "feat/x", Base: "main", Head: "h1", MadeByFyr: true},
			Observed:     "rec_1",
			Parked:       &Park{At: *testTimePtr(38), Seen: "fp"},
			Done:         &DoneMark{At: *testTimePtr(39), By: ByOwner, Reason: "done"},
			TouchedAt:    testTimePtr(40),
			AutoApproved: &AutoApproval{Repo: "acme/app", Deploy: true, Head: "h1", At: *testTimePtr(41)},
			Merging:      &Merging{Head: "h1", At: *testTimePtr(42)},
			BranchUpdate: &BranchUpdate{From: "h0", Accepted: true, Head: "h1", Main: "m1", After: 2, Count: 1, At: *testTimePtr(42)},
			SettleOnLand: &SettleOnLand{At: *testTimePtr(43), Why: "done", Auto: true},
			ThenOnLand:   &ThenOnLand{At: *testTimePtr(44), Stage: "dev", Type: CondType("deploy:dev")},
			AfterOnLand:  "tag",
		}},
		Issues: []Issue{{
			URL: "https://example.com/acme/app/issues/9", Repo: "acme/app", Number: 9,
			Title: "Bug", State: "OPEN", Via: IssueViaPR, PR: "https://example.com/acme/app/pull/1",
			At: *testTimePtr(45), CheckedAt: testTimePtr(46),
		}},
		Refs:       []Ref{{ID: "rec_1", Repo: "acme/app", Branch: "feat/x", Ended: true}},
		MainChange: "c_1",
		Actions: Actions{
			Offers: []ActionSpec{{ID: "ta_1", On: "thread", Label: "Do", Run: RunAgent, Prompt: "p", Argv: []string{"x"}, When: []Phase{PhaseWorking}, By: ByAgent, Digest: "d"}},
			Runs:   []ActionRun{{On: "thread", Action: "ta_1", Label: "Do", By: ByOwner, At: *testTimePtr(47), EndedAt: testTimePtr(48)}},
		},
		Live: &LiveView{
			PageID:    "pg_1",
			State:     map[string]any{"headline": "ok", "items": []any{map[string]any{"n": float64(1)}}},
			UpdatedAt: *testTimePtr(49),
			CheckedAt: *testTimePtr(50),
			Headline:  "ok",
			Enabled:   true,
			Actions: Actions{
				Offers: []ActionSpec{{ID: "va_1", On: "view", Label: "Refresh", Run: RunAgent, Prompt: "r", By: ByAgent, Digest: "d2"}},
				Runs:   []ActionRun{{On: "view", Action: "va_1", Label: "Refresh", By: ByOwner, At: *testTimePtr(51), EndedAt: testTimePtr(52)}},
			},
		},
		Settle:    Settle{At: testTimePtr(53)},
		SettleAsk: &SettleAsk{At: *testTimePtr(54), Why: "finished"},
		Hold:      &Hold{At: *testTimePtr(60), By: ByAgent, From: "t_lead", FromTitle: "Lead", Why: "host busy"},
		StopAsked: true, AskedByAgent: true,
		PinnedAt: testTimePtr(55),
		Rules: []Rule{{
			ID:      "r_1",
			Purpose: PurposeWatch,
			About:   "c_1",
			When: When{
				Kind:     WhenCondition,
				Change:   "c_1",
				Phase:    PhaseLanded,
				Type:     CondChecks,
				Status:   CondOK,
				At:       testTimePtr(56),
				Ms:       1000,
				Provider: "claude",
				Window:   "5h",
				Rule:     "r_0",
				Any:      []When{{Kind: WhenAt, At: testTimePtr(57)}},
				All:      []When{{Kind: WhenIdle}},
				Not:      &When{Kind: WhenNothingOpen},
			},
			Then:        Then{Kind: KindRuleNotify, Args: map[string]any{"note": "hi", "nested": []any{"x"}}},
			After:       AfterKeep,
			CreatedBy:   ByAgent,
			Status:      RuleArmed,
			SuspendedBy: []string{SuspendPin},
			Armed:       map[string]string{"runEnded": "4"},
			ArmedAt:     *testTimePtr(58),
			LastValue:   true,
			Firings:     1,
			Rejections:  1,
			RetryAt:     testTimePtr(59),
			Observe:     &Observe{Observer: ObsDeploy, Repo: "acme/app", SHA: "abc", Since: *testTimePtr(1), Read: true, NoRemote: true},
		}},
		Feed: Feed{
			Queue: []Notice{{
				About: "change:c_1", What: "CI passed", Urgency: Wake, Key: "ci",
				Subject: "CI", States: []string{"pending", "pass"}, Self: true, Budget: true, Ephemeral: true, At: *testTimePtr(2),
			}},
			Told: map[string]time.Time{"ci": *testTimePtr(3)},
			Said: map[string]Said{"ci": {State: "pass", At: *testTimePtr(4)}},
			Woke: []time.Time{*testTimePtr(5)},
		},
		ArchivedAt:     testTimePtr(6),
		ShelvedAt:      testTimePtr(7),
		Parent:         "t_parent",
		HandedOverFrom: &HandoverLink{HostID: "h_a", HostName: "host-a", ThreadID: "t_a"},
		HandedOverTo:   &HandoverLink{HostID: "h_b", HostName: "host-b", ThreadID: "t_b"},
	}
}

func fullTestView() *View {
	return &View{
		User:   Owner,
		Entity: "t_1",
		SeenAt: *testTimePtr(10),
		Rules: []Rule{{
			ID:      "snooze",
			Purpose: PurposeSnooze,
			When:    When{Kind: WhenAt, At: testTimePtr(20), Not: &When{Kind: WhenIdle}},
			Then:    Then{Kind: KindRuleWake, Args: map[string]any{"k": "v"}},
			After:   AfterDisarm,
			Armed:   map[string]string{"a": "b"},
			RetryAt: testTimePtr(21),
		}},
		ChangesLook: &ChangesLook{
			Head:   "abc",
			At:     *testTimePtr(11),
			Files:  map[string]string{"a.go": "blob1"},
			Viewed: map[string]string{"a.go": "blob1"},
		},
	}
}

// assertAllExportedFieldsNonZero ensures the test fixture populates every
// exported JSON-serialized field of Thread/View so new fields added later
// don't silently escape clone testing.
func assertAllExportedFieldsNonZero(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			t.Errorf("%s is nil in fixture", path)
			return
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	rt := v.Type()
	for i := range rt.NumField() {
		f := rt.Field(i)
		if !f.IsExported() {
			continue
		}
		if f.Tag.Get("json") == "-" {
			continue
		}
		fv := v.Field(i)
		fp := path + "." + f.Name
		if fv.IsZero() {
			t.Errorf("%s is zero in test fixture (update fullTestThread/fullTestView and CloneThread/CloneView)", fp)
		}
	}
}

func TestCloneThreadDeepEqualAndIsolation(t *testing.T) {
	if got := CloneThread(nil); got == nil || !reflect.DeepEqual(got, &Thread{}) {
		t.Fatalf("CloneThread(nil) = %#v, want empty &Thread{}", got)
	}

	orig := fullTestThread()
	assertAllExportedFieldsNonZero(t, reflect.ValueOf(orig), "Thread")
	assertAllExportedFieldsNonZero(t, reflect.ValueOf(orig.Conversation), "Thread.Conversation")
	assertAllExportedFieldsNonZero(t, reflect.ValueOf(orig.Changes[0]), "Thread.Changes[0]")
	assertAllExportedFieldsNonZero(t, reflect.ValueOf(orig.Changes[0].PR), "Thread.Changes[0].PR")
	assertAllExportedFieldsNonZero(t, reflect.ValueOf(orig.Decisions[0]), "Thread.Decisions[0]")
	assertAllExportedFieldsNonZero(t, reflect.ValueOf(orig.Rules[0]), "Thread.Rules[0]")

	origJSON, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal orig: %v", err)
	}

	cp := CloneThread(orig)
	if !reflect.DeepEqual(orig, cp) {
		t.Fatalf("CloneThread not DeepEqual to original")
	}

	// Verify JSON round-trip equivalence.
	var roundTripped Thread
	if err := json.Unmarshal(origJSON, &roundTripped); err != nil {
		t.Fatal(err)
	}
	cpJSON, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	if string(origJSON) != string(cpJSON) {
		t.Fatalf("JSON mismatch:\norig: %s\nclone: %s", origJSON, cpJSON)
	}

	// Mutate nested pointers, slices, and maps in the clone and assert orig is unchanged.
	*cp.Starting = time.Now()
	cp.Tasks[0].ID = "mut"
	*cp.Tasks[0].StartedAt = time.Now()
	cp.Plan[0].Text = "mut"
	cp.Failure.Message = "mut"
	cp.QuotaOut.Account = "mut"
	cp.Held[0].Attachments[0] = "mut"
	cp.Held[0].Images[0].Data = "mut"
	cp.FallbackVisited[0] = "mut"
	cp.Outbox[0].Attachments[0] = "mut"
	cp.Frozen.Keys[0] = "mut"
	*cp.Handover.Effort = "mut"
	cp.Decisions[0].Questions[0].Options[0].Label = "mut"
	cp.Decisions[0].Input.(map[string]any)["cmd"] = "mut"
	cp.Decisions[0].Input.(map[string]any)["nested"].([]any)[1].(map[string]any)["k"] = "mut"
	cp.Decisions[0].Shape.Rule = "mut"
	cp.Decisions[0].Effect.Args["pr"] = "mut"
	cp.Decisions[0].Effect.Args["nested"].(map[string]any)["a"] = "mut"
	cp.Decisions[0].Effect.Brief.LookAt[0].File = "mut"
	cp.Decisions[0].Effect.Brief.Verified[0] = "mut"
	cp.Decisions[0].Effect.Brief.Evidence[0].Label = "mut"
	cp.Decisions[0].Effect.Facts.Kinds[0] = "mut"
	cp.HeldAsks[0].Input.([]any)[0] = "mut"
	cp.NotYet["https://example.com/acme/app/pull/1"] = "mut"
	cp.HostCalm.For = 1
	*cp.HostCalm.Until = time.Time{}
	*cp.Quiet.Ended = time.Time{}
	*cp.CalmFirst = time.Time{}
	cp.HostCalm.Starts[0] = time.Time{}
	cp.DepLanded["t_up/c_up"] = DepLandedFact{Thread: "mut", Change: "mut"}
	cp.Changes[0].Targets[0] = "mut"
	cp.Changes[0].PR.FailedChecks[0] = "mut"
	*cp.Changes[0].PR.InDefault = false
	cp.Changes[0].Actions.Offers[0].Argv[0] = "mut"
	*cp.Changes[0].Actions.Runs[0].EndedAt = time.Now()
	cp.Changes[0].Workspace.Head = "mut"
	cp.Changes[0].Merging.Head = "mut"
	cp.Changes[0].BranchUpdate.Head = "mut"
	cp.Issues[0].Title = "mut"
	*cp.Issues[0].CheckedAt = time.Now()
	cp.Refs[0].Branch = "mut"
	cp.Live.State["headline"] = "mut"
	cp.Live.State["items"].([]any)[0].(map[string]any)["n"] = float64(99)
	cp.Live.Actions.Offers[0].Label = "mut"
	*cp.Settle.At = time.Now()
	cp.SettleAsk.Why = "mut"
	*cp.PinnedAt = time.Now()
	cp.Rules[0].When.Any[0].Kind = "mut"
	cp.Rules[0].When.Not.Kind = "mut"
	cp.Rules[0].Then.Args["note"] = "mut"
	cp.Rules[0].Armed["runEnded"] = "999"
	cp.Rules[0].Observe.SHA = "mut"
	cp.Feed.Queue[0].States[0] = "mut"
	cp.Feed.Told["ci"] = time.Now()
	cp.Feed.Said["ci"] = Said{State: "mut"}
	cp.Feed.Woke[0] = time.Now()
	cp.HandedOverFrom.HostID = "mut"
	cp.HandedOverTo.HostID = "mut"

	afterJSON, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterJSON) != string(origJSON) {
		t.Fatalf("mutating clone modified original Thread!\nbefore: %s\nafter:  %s", origJSON, afterJSON)
	}
}

func TestCloneViewDeepEqualAndIsolation(t *testing.T) {
	if got := CloneView(nil); got != nil {
		t.Fatalf("CloneView(nil) = %#v, want nil", got)
	}
	orig := fullTestView()
	assertAllExportedFieldsNonZero(t, reflect.ValueOf(orig), "View")
	assertAllExportedFieldsNonZero(t, reflect.ValueOf(orig.ChangesLook), "View.ChangesLook")

	origJSON, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	cp := CloneView(orig)
	if !reflect.DeepEqual(orig, cp) {
		t.Fatalf("CloneView not DeepEqual to original")
	}

	cp.Rules[0].Armed["a"] = "mut"
	cp.Rules[0].Then.Args["k"] = "mut"
	cp.Rules[0].When.Not.Kind = "mut"
	*cp.Rules[0].RetryAt = time.Now()
	cp.ChangesLook.Files["a.go"] = "mut"
	cp.ChangesLook.Viewed["a.go"] = "mut"

	afterJSON, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterJSON) != string(origJSON) {
		t.Fatalf("mutating clone modified original View!\nbefore: %s\nafter:  %s", origJSON, afterJSON)
	}
}
