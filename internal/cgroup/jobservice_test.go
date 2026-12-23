package cgroup

import (
	"os"
	"path/filepath"
	"testing"
)

// Decision 0036 (D): a service's pid in the thread's job or undeclared cgroup
// (or a part under it) is held; one in the thread's cli/ is not.
func TestJobGroupsHoldsAServiceInTheJobOrUndeclaredWork(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tr := &Tree{root: root}
	g := &JobGroups{Tree: tr}
	th := "t_1"
	td := g.threadDir(th)
	write := func(dir, procs string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(procs), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(td, "cli"), "10\n")
	write(filepath.Join(td, JobDir), "20\n")
	write(filepath.Join(td, undeclaredDir, "u30"), "30\n31\n")
	for pid, want := range map[int]bool{10: false, 20: true, 31: true, 99: false, 0: false} {
		if got := g.Holds(th, pid); got != want {
			t.Errorf("Holds(%d) = %v, want %v", pid, got, want)
		}
	}
}

// JobProcs reads each process of the job cgroup (and a cgroup under it), with
// its command line and memory; the CLI's processes are not the job's.
func TestJobGroupsJobProcs(t *testing.T) {
	t.Parallel()
	root, proc := t.TempDir(), t.TempDir()
	g := &JobGroups{Tree: &Tree{root: root}, Proc: proc}
	th := "t_1"
	td := g.threadDir(th)
	write := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(td, "cli", "cgroup.procs"), "10\n")
	write(filepath.Join(td, JobDir, "cgroup.procs"), "20\n")
	write(filepath.Join(td, JobDir, "part", "cgroup.procs"), "21\n")
	write(filepath.Join(proc, "20", "cmdline"), "nix\x00flake\x00check\x00-L\x00")
	write(filepath.Join(proc, "20", "statm"), "1000 300 100 0 0 0 0\n")
	write(filepath.Join(proc, "21", "cmdline"), "tail\x00-20\x00")
	got := g.JobProcs(th)
	if len(got) != 2 || got[0].PID != 20 || got[0].Cmdline != "nix flake check -L" || got[0].RSS != 200*uint64(PageSize()) || got[1].PID != 21 || got[1].RSS != 0 {
		t.Fatalf("JobProcs = %+v", got)
	}
}
