package core

import (
	"strings"
	"testing"
	"time"
)

// V0.watch-host-idle: the watch fires on a grant after arming, for a spell
// at least as long as it asks; an earlier grant or a shorter spell does not.
func TestHostIdleWatch(t *testing.T) {
	t0 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t_a", Title: "Loop", ActivityAt: t0}
	v := &View{User: Owner, Entity: "t_a", SeenAt: t0}
	// a grant from before the watch was armed does not count.
	th.HostCalm = &HostCalmFact{At: t0.Add(-time.Hour), For: 600_000}
	arm := func(ms int64) error {
		nt, nv, _, err := Reduce(th, v, Input{Source: FromAgent, Kind: KindRuleArm,
			Args: RuleArmArgs{ID: "w_1", When: When{Kind: WhenHostIdle, Ms: ms}, Then: "notify", Note: "pick the next issue"}}, t0)
		if err == nil {
			*th, *v = *nt, *nv
		}
		return err
	}
	if err := arm(1000); err == nil {
		t.Fatal("a spell under 30 s is refused")
	}
	if err := arm(90_000); err != nil {
		t.Fatal(err)
	}
	if r := FindRule(th, "w_1"); r == nil || r.Status != RuleArmed {
		t.Fatalf("watch not armed: %+v", r)
	}
	if w, ok := HostIdleWaitOf(th); !ok || w.Ms != 90_000 {
		t.Fatalf("HostIdleWaitOf = %+v %v", w, ok)
	}
	if got := watchText(th, When{Kind: WhenHostIdle, Ms: 90_000}, t0); !strings.Contains(got, "calm for 90 s") {
		t.Fatalf("watch text %q", got)
	}
	grant := func(at time.Time, ms int64) {
		t.Helper()
		step(t, th, v, Input{Source: Observer(ObsHost), Kind: KindHostCalm, Args: HostCalmFact{At: at, For: ms}}, at)
	}
	grant(t0.Add(time.Minute), 30_000) // too short a spell
	if FindRule(th, "w_1") == nil {
		t.Fatal("a spell shorter than asked fired the watch")
	}
	grant(t0.Add(2*time.Minute), 95_000)
	if FindRule(th, "w_1") != nil {
		t.Fatal("the grant did not fire the watch")
	}
	if !strings.Contains(feedText(th), "pick the next issue") {
		t.Fatalf("the agent was not told with the note: %q", feedText(th))
	}
	if _, ok := HostIdleWaitOf(th); ok {
		t.Fatal("nothing waits after the watch fired")
	}
}

func feedText(th *Thread) string {
	var b strings.Builder
	for _, n := range th.Feed.Queue {
		b.WriteString(n.What + "\n")
	}
	return b.String()
}
