package core

import (
	"encoding/json"
	"testing"
	"time"
)

// V0.cold-threads-engine: a thread is cold only when every condition holds;
// one case per exclusion.
func TestCold(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	after := 7 * 24 * time.Hour
	old := now.Add(-10 * 24 * time.Hour)
	recent := now.Add(-2 * 24 * time.Hour)
	later := now.Add(time.Hour)
	ptr := func(x time.Time) *time.Time { return &x }
	base := func() *Thread {
		return &Thread{ID: "t1", Cwd: "/w", Profile: "p", CreatedAt: old.Add(-time.Hour), UpdatedAt: old, ActivityAt: old,
			Settle: Settle{At: ptr(old)},
			Changes: []Change{{ID: "c1", Kind: KindCode, Phase: PhaseLanded, LandedAt: ptr(old),
				PR: &PR{URL: "https://github.com/acme/app/pull/1", Repo: "acme/app", Number: 1, State: "MERGED", MergedAt: ptr(old)}}}}
	}
	cases := []struct {
		name  string
		edit  func(*Thread, *View)
		after time.Duration
		want  bool
	}{
		{"settled long ago", func(*Thread, *View) {}, after, true},
		{"archived long ago", func(t *Thread, _ *View) { t.Settle.At = nil; t.ArchivedAt = ptr(old) }, after, true},
		{"off", func(*Thread, *View) {}, 0, false},
		{"awake", func(t *Thread, _ *View) { t.Settle.At = nil }, after, false},
		{"settled recently", func(t *Thread, _ *View) { t.Settle.At = ptr(recent) }, after, false},
		{"archived recently, settled long ago", func(t *Thread, _ *View) { t.ArchivedAt = ptr(recent) }, after, false},
		{"updated recently", func(t *Thread, _ *View) { t.UpdatedAt = recent }, after, false},
		{"change landed recently", func(t *Thread, _ *View) { t.Changes[0].LandedAt = ptr(recent) }, after, false},
		{"change done recently", func(t *Thread, _ *View) { t.Changes[0].Done = &DoneMark{At: recent, By: "owner"} }, after, false},
		{"PR merged recently", func(t *Thread, _ *View) { t.Changes[0].PR.MergedAt = ptr(recent) }, after, false},
		{"pinned", func(t *Thread, _ *View) { t.PinnedAt = ptr(old) }, after, false},
		{"running", func(t *Thread, _ *View) { t.Running = true }, after, false},
		{"running task", func(t *Thread, _ *View) { t.Tasks = []Task{{ID: "k", Status: "running"}} }, after, false},
		{"starting", func(t *Thread, _ *View) { t.Starting = ptr(old) }, after, false},
		{"slot queued", func(t *Thread, _ *View) { t.SlotQueued = true }, after, false},
		{"handover", func(t *Thread, _ *View) { t.Handover = &Handover{} }, after, false},
		{"gate hold", func(t *Thread, _ *View) { t.GateHold = &GateHold{} }, after, false},
		{"machine wait", func(t *Thread, _ *View) { t.MachineWait = &MachineWait{} }, after, false},
		{"frozen", func(t *Thread, _ *View) { t.Frozen = &Frozen{} }, after, false},
		{"unresponsive", func(t *Thread, _ *View) { t.Unresponsive = &Unresponsive{} }, after, false},
		{"quota out ahead", func(t *Thread, _ *View) { t.QuotaOut = &QuotaOut{Profile: "q", Until: later} }, after, false},
		// A passed record is the clock's to clear (NextCheck) before the thread goes cold.
		{"quota out passed, not cleared yet", func(t *Thread, _ *View) { t.QuotaOut = &QuotaOut{Profile: "q", Until: old} }, after, false},
		{"held message", func(t *Thread, _ *View) { t.Held = []HeldMsg{{Text: "x", At: old}} }, after, false},
		{"outbox", func(t *Thread, _ *View) { t.Outbox = []OutMsg{{Text: "x"}} }, after, false},
		{"settle ask", func(t *Thread, _ *View) { t.SettleAsk = &SettleAsk{} }, after, false},
		{"live view", func(t *Thread, _ *View) { t.Live = &LiveView{Enabled: true} }, after, false},
		{"open decision", func(t *Thread, _ *View) { t.Decisions = []Decision{{ID: "d"}} }, after, false},
		{"held ask", func(t *Thread, _ *View) { t.HeldAsks = []Decision{{ID: "d"}} }, after, false},
		{"request offer", func(t *Thread, _ *View) { t.Offers = []ActionSpec{{ID: "o", Request: true}} }, after, false},
		{"change in flight", func(t *Thread, _ *View) { t.Changes[0].Phase = PhaseReview }, after, false},
		{"change in flight but done long ago", func(t *Thread, _ *View) {
			t.Changes[0].Phase = PhaseReview
			t.Changes[0].Done = &DoneMark{At: old, By: "owner"}
		}, after, true},
		{"armed rule", func(t *Thread, _ *View) {
			t.Rules = []Rule{{ID: "w", Purpose: PurposeWatch, Status: RuleArmed, When: When{Kind: WhenAt, At: ptr(later)}}}
		}, after, false},
		{"snoozed view", func(_ *Thread, v *View) {
			v.Rules = []Rule{{ID: snoozeRule, Purpose: PurposeSnooze, Status: RuleArmed, When: When{Kind: WhenAt, At: ptr(later)}}}
		}, after, false},
		{"slim already", func(t *Thread, _ *View) { t.slim = true }, after, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			th, v := base(), &View{User: Owner, Entity: "t1"}
			c.edit(th, v)
			if got := Cold(th, v, now, c.after); got != c.want {
				t.Fatalf("Cold = %v, want %v", got, c.want)
			}
		})
	}
}

// V0.cold-threads-engine: the row keeps what rows and scans read, is
// marked slim, and the mark never reaches JSON.
func TestSlimThread(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	full := &Thread{ID: "t1", Title: "Fix", Cwd: "/w", Settle: Settle{At: &at}, Refs: []Ref{{ID: "r1", Branch: "b"}},
		Rules:   []Rule{{ID: "x"}},
		Changes: []Change{{ID: "c1", Kind: KindCode, Phase: PhaseLanded, Branch: "b", Label: "drop", Workspace: &Workspace{Path: "/w/b", MadeByFyr: true, Head: "h"}, PR: &PR{URL: "u", Number: 1, Checks: ChecksPass, MergeSHA: "m"}}}}
	s := SlimThread(full)
	if !s.Slim() || full.Slim() {
		t.Fatal("only the row is slim")
	}
	if s.Title != "Fix" || len(s.Refs) != 1 || s.Settle.At == nil || len(s.Rules) != 0 {
		t.Fatalf("row: %+v", s)
	}
	c := s.Changes[0]
	if c.Label != "" || c.PR.Checks != "" || c.PR.MergeSHA != "m" || c.Workspace.Path != "/w/b" || c.Workspace.Head != "" {
		t.Fatalf("change: %+v %+v %+v", c, c.PR, c.Workspace)
	}
	b, _ := json.Marshal(s)
	var back Thread
	json.Unmarshal(b, &back)
	if back.Slim() || CloneThread(s).Slim() {
		t.Fatal("the mark must not survive JSON")
	}
}
