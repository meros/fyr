// V0.restart-frozen-job: a restart starts the thread's new CLI in a new
// scope (fyr-agent-<t>.1.scope) while the job the guard froze stays in the old
// one. The guard's calls on the job go to every scope of the thread, so the
// job is not taken for gone and its thaw reaches it.
package cgroup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestartedThreadsFrozenJobIsSeenAndThawed(t *testing.T) {
	t.Parallel()
	tr, agents, _, _ := scopeTree(t)
	old := filepath.Join(agents, "fyr-agent-t_a.scope")
	runScope(t, old, 1)
	job := filepath.Join(old, JobDir)
	runScope(t, job, 1)
	g := &JobGroups{Tree: tr}
	if !g.Freeze("t_a") {
		t.Fatal("the job did not freeze")
	}
	// The owner presses Restart: the new CLI starts in the next scope.
	_, wrap := tr.Launch("t_a")
	if !strings.Contains(strings.Join(wrap, " "), "fyr-agent-t_a.1.scope") {
		t.Fatalf("restart did not get the next scope: %q", wrap)
	}
	runScope(t, filepath.Join(agents, "fyr-agent-t_a.1.scope"), 1)

	if g.JobEmpty("t_a") {
		t.Fatal("the job in the old scope still runs, but JobEmpty says it is gone")
	}
	if !g.Has("t_a") {
		t.Fatal("Has does not see the job in the old scope")
	}
	if !g.Holds("t_a", 10) {
		t.Fatal("Holds does not see the job's process in the old scope")
	}
	g.Thaw("t_a")
	if b, _ := os.ReadFile(filepath.Join(job, "cgroup.freeze")); strings.TrimSpace(string(b)) != "0" {
		t.Fatalf("the thaw did not reach the old scope's job: cgroup.freeze=%q", b)
	}
	if !g.Freeze("t_a") {
		t.Fatal("the job in the old scope did not freeze again")
	}
	if d := g.frozenDirs("t_a"); len(d) != 1 || d[0] != job {
		t.Fatalf("frozen dirs %q, want the old scope's job", d)
	}
	endScope(t, job)
	if !g.JobEmpty("t_a") {
		t.Fatal("the job ended, JobEmpty still says it runs")
	}
}

func TestRestartedThreadsFrozenUndeclaredWorkIsSeenAndThawed(t *testing.T) {
	t.Parallel()
	tr, agents, _, _ := scopeTree(t)
	old := filepath.Join(agents, "fyr-agent-t_a.scope")
	runScope(t, old, 1)
	ud := filepath.Join(old, undeclaredDir)
	runScope(t, ud, 1)
	write(t, filepath.Join(ud, "cgroup.freeze"), "1")
	g := &JobGroups{Tree: tr}
	tr.Launch("t_a")
	runScope(t, filepath.Join(agents, "fyr-agent-t_a.1.scope"), 1)

	if g.UndeclaredEmpty("t_a") {
		t.Fatal("the undeclared work in the old scope still runs, but UndeclaredEmpty says it is gone")
	}
	g.ThawUndeclared("t_a")
	if b, _ := os.ReadFile(filepath.Join(ud, "cgroup.freeze")); strings.TrimSpace(string(b)) != "0" {
		t.Fatalf("the thaw did not reach the old scope's undeclared work: cgroup.freeze=%q", b)
	}
}
