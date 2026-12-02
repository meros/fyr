package rowpr

import (
	"github.com/meros/fyr/internal/core"
	"testing"
	"time"
)

// V0.threads-row-pr: the threads tool names the core.PR the inbox row shows.
func TestRowPR(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ch := func(n int, at int, ph core.Phase, p core.PR) core.Change {
		p.Number = n
		return core.Change{ID: "c" + string(rune('a'+at)), Phase: ph, CreatedAt: t0.Add(time.Duration(at) * time.Minute), PR: &p}
	}
	merged := core.PR{State: "MERGED", Checks: core.ChecksPass}
	cases := []struct {
		name    string
		changes []core.Change
		want    string
	}{
		{"an open conflicting core.PR beats the first, merged one", []core.Change{
			ch(1678, 0, core.PhaseLive, merged),
			ch(13569, 1, core.PhaseReview, core.PR{State: "OPEN", Checks: core.ChecksPass, Conflict: true}),
		}, "core.PR #13569 conflicts"},
		{"failing beats newer open PRs, +N counts the other open ones", []core.Change{
			ch(1158, 0, core.PhaseLanded, merged),
			ch(1168, 1, core.PhaseReview, core.PR{State: "OPEN", Checks: core.ChecksFail}),
			ch(1169, 2, core.PhaseReview, core.PR{State: "OPEN", Checks: core.ChecksPending}),
			ch(1170, 3, core.PhaseReview, core.PR{State: "OPEN", Checks: core.ChecksPass}),
		}, "core.PR #1168 failing +2 open"},
		{"all merged: the newest", []core.Change{
			ch(1615, 0, core.PhaseLanded, merged),
			ch(1672, 2, core.PhaseLive, merged),
			ch(1664, 1, core.PhaseLive, merged),
		}, "core.PR #1672 merged"},
		{"an abandoned change's core.PR is not open", []core.Change{
			ch(10, 0, core.PhaseLanded, merged),
			ch(11, 1, core.PhaseAbandoned, core.PR{State: "OPEN", Checks: core.ChecksPass}),
		}, "core.PR #11 open"},
		{"a dismissed change is left out", []core.Change{
			ch(20, 0, core.PhaseReview, core.PR{State: "OPEN", Checks: core.ChecksPass}),
			func() core.Change {
				c := ch(21, 1, core.PhaseReview, core.PR{State: "OPEN", Checks: core.ChecksFail})
				c.Dismissed = true
				return c
			}(),
		}, "core.PR #20 open"},
		{"a closed core.PR reads closed", []core.Change{
			ch(30, 0, core.PhaseReview, core.PR{State: "CLOSED"}),
		}, "core.PR #30 closed"},
	}
	for _, c := range cases {
		if got := Text(c.changes, c.changes[0].PR); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if got := Text(nil, nil); got != "" {
		t.Errorf("no PR: %q", got)
	}
	if got := Text(nil, &core.PR{Number: 5, State: "OPEN"}); got != "core.PR #5 open" {
		t.Errorf("main only: %q", got)
	}
}
