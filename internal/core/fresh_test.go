package core

import (
	"testing"
	"time"
)

// V0.fresh-ci: when a PR's green counts as fresh.
func TestCIStale(t *testing.T) {
	t.Parallel()
	t0 := time.Now()
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }
	const m0, m1 = "c0ffee0000000000000000000000000000000000", "beef000000000000000000000000000000000000"
	pr := func(f func(p *PR)) *Change {
		p := &PR{State: PROpen, Checks: ChecksPass, Head: "abcdef1234567"}
		f(p)
		return &Change{PR: p}
	}
	for name, tc := range map[string]struct {
		c     *Change
		stale bool
	}{
		"no read of main (an old snapshot)":  {pr(func(p *PR) {}), false},
		"gh pr view could not read main":     {pr(func(p *PR) { p.MainUnread = true }), true},
		"run created after main's tip":       {pr(func(p *PR) { p.Main, p.MainAt, p.CIAt = m0, at(0), at(1) }), false},
		"run created before main's tip":      {pr(func(p *PR) { p.Main, p.MainAt, p.CIAt = m0, at(1), at(0) }), true},
		"a local/test with no base":          {pr(func(p *PR) { p.Main, p.MainAt = m0, at(0) }), true},
		"a train's local/test on this main":  {pr(func(p *PR) { p.Main, p.CIBase = m0, m0[:12] }), false},
		"a train's local/test on older main": {pr(func(p *PR) { p.Main, p.CIBase = m1, m0[:12] }), true},
		"checks pending: not judged":         {pr(func(p *PR) { p.Main, p.Checks = m0, ChecksPending }), false},
		"stacked: not judged":                {pr(func(p *PR) { p.Main, p.Stacked = m0, true }), false},
		"a train vouches for head on main": {func() *Change {
			c := pr(func(p *PR) { p.Main, p.CIBase = m1, m0[:12] })
			c.TrainFresh = &TrainFresh{Head: "abcdef1234567", Main: m1}
			return c
		}(), false},
		"a train's vouch for another head": {func() *Change {
			c := pr(func(p *PR) { p.Main, p.CIBase = m1, m0[:12] })
			c.TrainFresh = &TrainFresh{Head: "0000000aaaa", Main: m1}
			return c
		}(), true},
	} {
		if got := CIStale(tc.c) != ""; got != tc.stale {
			t.Errorf("%s: stale %v, want %v", name, got, tc.stale)
		}
	}
}
