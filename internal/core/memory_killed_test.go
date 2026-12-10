package core

import (
	"strings"
	"testing"
)

// V0.oom-group-job: a kill for memory in a thread's job/, undeclared/ or
// cli/ reaches its agent as one [Fyr] line at its next turn, with the
// class's peak; a freeze of the killed work ends.
func TestMemoryKilledTellsTheAgentOnce(t *testing.T) {
	t.Parallel()
	now := at(10)
	v := &View{SeenAt: at(9)}
	for _, c := range []struct {
		args map[string]any
		want []string
	}{
		{map[string]any{"oom": "job", "by": "kernel", "class": "lint", "peak": "3.2 GB", "reached": "2.7 GB", "work": false},
			[]string{"killed for memory", "the kernel's OOM killer", "heavy job (`lint`)", "it reached 2.7 GB; its class peaks at 3.2 GB", "You and your other processes were not touched"}},
		{map[string]any{"oom": "undeclared", "by": "oomd", "work": true},
			[]string{"systemd-oomd ended your heavy work, and only it"}},
		{map[string]any{"oom": "cli", "by": "kernel"},
			[]string{"killed the largest process beside you"}},
		{map[string]any{"oom": "cli", "by": "oomd", "procs": float64(3)},
			[]string{"ended your previous agent process", "(3 processes)"}},
	} {
		th := &Thread{ID: "t", Title: "x"}
		after, _, res, err := Reduce(th, v, Input{Source: Observer(ObsHost), Kind: KindSlotPause, Thread: "t", Args: c.args}, now)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		ns := slotNotices(Reduced{Before: th, After: after, Events: res.Events, Now: now})
		if len(ns) != 1 || ns[0].Urgency != Next {
			t.Fatalf("%v: notices %+v", c.args, ns)
		}
		for _, w := range c.want {
			if !strings.Contains(ns[0].What, w) {
				t.Errorf("%v: %q lacks %q", c.args, ns[0].What, w)
			}
		}
	}
}
