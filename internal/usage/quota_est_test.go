package usage

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/tokens"
)

func TestParseWindowAndScope(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		hours float64
		scope string
	}{
		{"5 h", 5, ""},
		{"7 d", 168, ""},
		{"7 d Opus", 168, "Opus"},
		{"5 h Gemini", 5, "Gemini"},
		{"7 d Claude & GPT", 168, "Claude & GPT"},
		{"1 d", 24, ""},
		{"1 mo", 720, ""},
		{"bogus", 0, ""},
	}
	for _, tc := range cases {
		h, sc := ParseWindow(tc.name)
		if h != tc.hours || sc != tc.scope {
			t.Errorf("ParseWindow(%q) = (%v, %q), want (%v, %q)", tc.name, h, sc, tc.hours, tc.scope)
		}
	}
	if !ModelMatchesScope("claude-opus-5-5", "Opus") || ModelMatchesScope("claude-haiku-5-5", "Opus") {
		t.Error("Opus scope mismatch")
	}
	if !ModelMatchesScope("gemini-3-pro", "Gemini") || ModelMatchesScope("claude-sonnet-5-5", "Gemini") {
		t.Error("Gemini scope mismatch")
	}
	if !ModelMatchesScope("claude-sonnet-5-5", "Claude & GPT") || !ModelMatchesScope("gpt-5", "Claude & GPT") || ModelMatchesScope("gemini-3-flash", "Claude & GPT") {
		t.Error("Claude & GPT scope mismatch")
	}
}

func TestWeightedMatchesSQL(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := New(st, "test", time.UTC)
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	models := []struct {
		id string
		c  tokens.Count
	}{
		{"claude-opus-5-5", tokens.Count{Input: 1000, Output: 2000, CacheRead: 100_000, CacheWrite5m: 4000, CacheWrite1h: 5000}},
		{"claude-sonnet-5-5", tokens.Count{Input: 500, Output: 1000, CacheRead: 50_000}},
		{"claude-haiku-5-5", tokens.Count{Input: 3000, Output: 200}},
		{"gemini-3-flash", tokens.Count{Input: 2000, Output: 500, CacheRead: 10_000}},
	}
	for i, tc := range models {
		r := tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{tc.id: tc.c}}
		if _, err := m.Record("r_"+string(rune('a'+i)), Dims{At: at, Source: SourceTurn, Account: "a_1", MainModel: tc.id}, r); err != nil {
			t.Fatal(err)
		}
	}
	gs, err := m.Rollup([]string{"model"}, store.UsageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	byModel := map[string]float64{}
	for _, g := range gs {
		byModel[g.Key["model"]] = g.Weighted
	}
	for _, tc := range models {
		want := WeightedModel(tc.id, tc.c)
		got := byModel[tc.id]
		if math.Abs(got-want) > 0.01 {
			t.Errorf("%s: SQL weighted = %.3f, Go = %.3f", tc.id, got, want)
		}
	}
}

func TestQuotaEstimateDay1WindowAndPacing(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := New(st, "test", time.UTC)
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)

	// 5 h window: started at 13:00 (2 h elapsed = 40 %), resets at 18:00, 60 % used (fast pace -> projected 150 %, runs out ~16:20).
	reset5h := now.Add(3 * time.Hour)
	// 7 d window: 3.5 d elapsed = 50 %, resets in 3.5 d, 40 % used (projected 80 %, no run-out).
	reset7d := now.Add(84 * time.Hour)

	// Record one turn inside 5 h window and one turn 2 days ago (inside 7 d only).
	c5h := tokens.Count{Input: 1000, Output: 20_000, CacheRead: 1_000_000, CacheWrite1h: 50_000}
	cOld := tokens.Count{Input: 2000, Output: 40_000, CacheRead: 2_000_000, CacheWrite1h: 100_000}
	if _, err := m.Record("r1", Dims{At: now.Add(-30 * time.Minute), Source: SourceTurn, Provider: "claude", Account: "a_1", MainModel: "claude-opus-5-5"},
		tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{"claude-opus-5-5": c5h}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Record("r2", Dims{At: now.Add(-48 * time.Hour), Source: SourceTurn, Provider: "claude", Account: "a_1", MainModel: "claude-opus-5-5"},
		tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{"claude-opus-5-5": cOld}}); err != nil {
		t.Fatal(err)
	}
	// A Haiku turn inside 5 h window (should NOT count toward 7 d Opus scoped window).
	cHaiku := tokens.Count{Input: 5000, Output: 100}
	if _, err := m.Record("r3", Dims{At: now.Add(-15 * time.Minute), Source: SourceJob("title"), Provider: "claude", Account: "a_1", MainModel: "claude-haiku-5-5"},
		tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{"claude-haiku-5-5": cHaiku}}); err != nil {
		t.Fatal(err)
	}

	statuses := []quota.Status{{
		Profile: "claude",
		Kind:    quota.KindAnthropic,
		Windows: []quota.Window{
			{Name: "5 h", UsedPct: 60, ResetsAt: &reset5h},
			{Name: "7 d", UsedPct: 40, ResetsAt: &reset7d},
			{Name: "7 d Opus", UsedPct: 50, ResetsAt: &reset7d},
		},
		UpdatedAt: &now,
	}}
	v, err := m.QuotaEstimate(now, statuses, Lookup{
		Providers: func() map[string]string { return map[string]string{"claude": "Claude"} },
		AccountOf: func(string) (string, string) { return "a_1", "subscription" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Accounts) != 1 || len(v.Accounts[0].Windows) != 3 {
		t.Fatalf("unexpected view: %+v", v)
	}
	w5 := v.Accounts[0].Windows[0]
	if w5.ElapsedPct != 40 || w5.ProjectedPct != 150 || w5.RunOutAt == nil {
		t.Fatalf("5 h pacing wrong: %+v", w5)
	}
	if w5.Method != "window" || w5.WindowTokens != Total(c5h)+Total(cHaiku) || w5.WindowReports != 2 {
		t.Fatalf("5 h window calibration wrong: %+v", w5)
	}
	if w5.EstWindowTokens <= w5.WindowTokens || w5.EstRemainingTokens <= 0 {
		t.Fatalf("5 h estimates wrong: %+v", w5)
	}

	w7 := v.Accounts[0].Windows[1]
	if w7.ElapsedPct != 50 || w7.ProjectedPct != 80 || w7.RunOutAt != nil {
		t.Fatalf("7 d pacing wrong: %+v", w7)
	}
	if w7.WindowTokens != Total(c5h)+Total(cOld)+Total(cHaiku) {
		t.Fatalf("7 d window tokens = %d", w7.WindowTokens)
	}

	wOpus := v.Accounts[0].Windows[2]
	if wOpus.Scope != "Opus" || wOpus.WindowTokens != Total(c5h)+Total(cOld) {
		t.Fatalf("7 d Opus scope should exclude Haiku: %+v", wOpus)
	}
}

func TestQuotaEstimateFromSamplesRejectsExternalUsage(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := New(st, "test", time.UTC)
	base := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	reset := base.Add(5 * time.Hour)

	// True rate: 100_000 weighted units per 1 % (Sonnet: 100k input = 100k weighted).
	// Interval 1 (t0->t1): +10 % with 1_000_000 Fyr tokens (clean: 100k/%)
	// Interval 2 (t1->t2): +10 % with 1_000_000 Fyr tokens (clean: 100k/%)
	// Interval 3 (t2->t3): +10 % with 200_000 Fyr tokens (external usage happened outside Fyr: 20k/%)
	// Interval 4 (t3->t4): +10 % with 1_000_000 Fyr tokens (clean: 100k/%)
	pts := []struct {
		min int
		pct float64
		in  int64
	}{
		{0, 10, 0},
		{20, 20, 1_000_000},
		{40, 30, 1_000_000},
		{60, 40, 200_000},
		{80, 50, 1_000_000},
	}
	for i, pt := range pts {
		at := base.Add(time.Duration(pt.min) * time.Minute)
		if pt.in > 0 {
			r := tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{"claude-sonnet-5-5": {Input: pt.in}}}
			if _, err := m.Record("rep_"+string(rune('a'+i)), Dims{At: at.Add(-time.Minute), Source: SourceTurn, Account: "a_1", MainModel: "claude-sonnet-5-5"}, r); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.RecordQuotaSample(store.QuotaSample{Account: "a_1", Window: "5 h", At: at, UsedPct: pt.pct, ResetsAt: reset}); err != nil {
			t.Fatal(err)
		}
	}

	now := base.Add(85 * time.Minute)
	v, err := m.QuotaEstimate(now, []quota.Status{{
		Profile: "claude",
		Kind:    quota.KindAnthropic,
		Windows: []quota.Window{{Name: "5 h", UsedPct: 50, ResetsAt: &reset}},
	}}, Lookup{
		AccountOf: func(string) (string, string) { return "a_1", "subscription" },
	})
	if err != nil {
		t.Fatal(err)
	}
	w := v.Accounts[0].Windows[0]
	if w.Method != "samples" || w.Samples != 4 {
		t.Fatalf("expected samples method with 4 intervals, got %+v", w)
	}
	if math.Abs(w.WeightedPerPct-100_000) > 1 {
		t.Fatalf("WeightedPerPct = %v, want 100000 (external usage interval should be rejected)", w.WeightedPerPct)
	}
	// Total Fyr tokens in window = 3.2M -> observed ~32 % out of 50 % reported.
	if math.Abs(w.WindowObservedPct-32) > 0.2 {
		t.Fatalf("WindowObservedPct = %v, want ~32", w.WindowObservedPct)
	}
}

func TestQuotaEstimateAfterResetUsesPreviousCycle(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := New(st, "test", time.UTC)
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	prevReset := now.Add(-10 * time.Minute)
	nextReset := now.Add(5 * time.Hour)

	// Previous cycle used 50 % with 5M sonnet input tokens.
	if _, err := m.Record("prev1", Dims{At: prevReset.Add(-1 * time.Hour), Source: SourceTurn, Account: "a_1", MainModel: "claude-sonnet-5-5"},
		tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{"claude-sonnet-5-5": {Input: 5_000_000}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordQuotaSample(store.QuotaSample{Account: "a_1", Window: "5 h", At: prevReset.Add(-5 * time.Minute), UsedPct: 50, ResetsAt: prevReset}); err != nil {
		t.Fatal(err)
	}

	// Current cycle just reset to 0 %.
	v, err := m.QuotaEstimate(now, []quota.Status{{
		Profile: "claude",
		Kind:    quota.KindAnthropic,
		Windows: []quota.Window{{Name: "5 h", UsedPct: 0, ResetsAt: &nextReset}},
	}}, Lookup{
		AccountOf: func(string) (string, string) { return "a_1", "subscription" },
	})
	if err != nil {
		t.Fatal(err)
	}
	w := v.Accounts[0].Windows[0]
	if w.Method != "previous" || w.EstWindowTokens != 10_000_000 || w.EstRemainingTokens != 10_000_000 {
		t.Fatalf("after reset should fall back to previous cycle: %+v", w)
	}
}
