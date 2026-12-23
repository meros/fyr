package core

import (
	"strings"
	"testing"
	"time"
)

// every watched condition reads as words, never as the
// record's "deploy:prod ok on PR #12".
func TestWatchedConditionsReadAsWords(t *testing.T) {
	th := &Thread{ID: "t_1", Changes: []Change{{ID: "c_1", PR: &PR{Number: 12, State: "OPEN"}}}}
	say := func(typ CondType, st CondStatus) string {
		return watchText(th, When{Kind: WhenCondition, Change: "c_1", Type: typ, Status: st}, ct0)
	}
	for _, c := range []struct {
		typ  CondType
		st   CondStatus
		want string
	}{
		{CondDeployTo("prod"), CondOK, "waiting for PR #12 to reach prod"},
		{CondDeployTo("prod"), CondFail, "waiting for PR #12 to fail on prod"},
		{CondChecks, CondOK, "waiting for CI to pass on PR #12"},
		{CondReview, CondOK, "waiting for an approval on PR #12"},
		{CondReview, CondFail, "waiting for review comments on PR #12"},
		{CondConflict, CondOK, "waiting for PR #12 to have no conflict"},
		{"db_migration", CondPending, "waiting for db migration to start on PR #12"},
	} {
		if got := say(c.typ, c.st); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.typ, c.st, got, c.want)
		}
	}
	for _, typ := range []CondType{CondChecks, CondReview, CondConflict, CondDeploy, CondDeployTo("dev"), "x_y"} {
		for _, st := range []CondStatus{CondOK, CondFail, CondPending} {
			if got := say(typ, st); strings.Contains(got, " ok") || strings.Contains(got, "deploy:") || strings.Contains(got, "_") {
				t.Errorf("%s %s shows a code: %q", typ, st, got)
			}
		}
	}
}

// A lone wake-up says why it comes: the first sentence of its note.
func TestWakeUpSaysWhy(t *testing.T) {
	now := time.Date(2026, 11, 20, 1, 0, 0, 0, time.Local)
	at := now.Add(5 * time.Hour)
	th := &Thread{Rules: []Rule{{ID: "a", Purpose: PurposeWatch, CreatedBy: ByAgent, Status: RuleArmed, When: When{Kind: WhenAt, At: &at},
		Then: Then{Kind: KindRuleNotify, Args: map[string]any{"note": "Check the soak test. Then read /tmp/x and go on with step 4."}}}}}
	if s := WatchWaitText(th, now); s != "Wakes 06:00: Check the soak test" {
		t.Fatalf("%q", s)
	}
	for _, note := range []string{"", "Read /tmp/x/plan.md and go on", "Run `make test`", "Call mcp__fyr__change_list", "Read the build: main 226b118f"} {
		th.Rules[0].Then.Args["note"] = note
		if s := WatchWaitText(th, now); s != "Wakes 06:00" {
			t.Errorf("note %q: %q", note, s)
		}
	}
}

func TestSnoozeReasonIsAClockTime(t *testing.T) {
	now := time.Date(2026, 11, 20, 1, 0, 0, 0, time.Local)
	for d, want := range map[time.Duration]string{5 * time.Hour: "until 06:00", 48 * time.Hour: "until 22 Nov 01:00"} {
		v := snoozed(View{}, now.Add(d), now)
		if a := Compute(&Thread{}, &v, now); a.State != Snoozed || a.Reason != want {
			t.Errorf("%v: %+v, want %q", d, a, want)
		}
	}
}

// Said is the live run's words: gone when the run ends, never the last run's.
func TestSaidBelongsToTheLiveRun(t *testing.T) {
	th, v := &Thread{ID: "t_1", ActivityAt: ct0}, &View{}
	say := func(s string) {
		step(t, th, v, Input{Kind: KindDigest, Args: DigestArgs{Summary: s}}, ct0)
	}
	RunStarted(th, ct0)
	say("Reading the failing test")
	if th.Said != "Reading the failing test" {
		t.Fatalf("said %q", th.Said)
	}
	RunEnded(th, nil, ct0)
	if th.Said != "" || th.Summary != "Reading the failing test" {
		t.Fatalf("after the run: said %q summary %q", th.Said, th.Summary)
	}
	say("A late line")
	if th.Said != "" {
		t.Fatalf("no run is live, said %q", th.Said)
	}
}
