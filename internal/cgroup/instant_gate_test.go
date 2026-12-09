package cgroup

import (
	"slices"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// V0.instant-gate-hold: Saw caches the thread's project outside j.mu so
// Qualify resolves "Project: class" on the first call before any sampler tick,
// and OnLearn reports finished unqualified class names outside j.mu.
func TestJobsSawCachesProjectAndOnLearnFires(t *testing.T) {
	t.Parallel()
	j := &Jobs{}
	j.Project = func(th string) string {
		j.Active(th) // must not deadlock: Project is called outside j.mu
		if th == "t_a" {
			return "acme"
		}
		return ""
	}
	j.Saw("t_a", "local-mark review")
	if got := j.Qualify("t_a", "local-mark review"); got != "acme: local-mark review" {
		t.Fatalf("Qualify before tick = %q, want %q", got, "acme: local-mark review")
	}
	// RefreshProjects for other threads must not wipe a seen thread's project.
	j.RefreshProjects([]string{"t_other"})
	if got := j.Qualify("t_a", "local-mark review"); got != "acme: local-mark review" {
		t.Fatalf("Qualify after RefreshProjects = %q, want %q", got, "acme: local-mark review")
	}

	var learned []string
	j.OnLearn = func(classes []string) {
		j.Active("t_a") // must not deadlock: OnLearn is called outside j.mu
		learned = append(learned, classes...)
	}
	p := slots.New(1)
	p.Acquire("t_a", resource.Test)
	t0 := time.Now()
	j.tick(nil, nil, p.Snapshot(), nil, nil, t0)
	j.tick(nil, nil, p.Snapshot(), nil, nil, t0.Add(2*time.Second))
	p.Release("t_a")
	j.tick(nil, nil, p.Snapshot(), nil, nil, t0.Add(3*time.Second))

	if !slices.Equal(learned, []string{"local-mark review"}) {
		t.Fatalf("OnLearn classes = %v, want [local-mark review]", learned)
	}
	if !j.TinyMemory("local-mark review", resource.Signals{CPU: 6, Memory: 31e9}) {
		t.Fatal("finished 2 s run did not prove TinyMemory")
	}
}
