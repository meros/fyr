package engine

// V0.work-out-of-fyrd: what fyrd starts that runs a project's code starts
// where its WorkPlace says, and a daemon it leaves stays there.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mergetrain"
	"github.com/meros/fyr/internal/proc"
)

// markPlace places commands under env, so each one, and all it starts,
// carries FYR_PLACED=yes.
func markPlace(ctx context.Context) context.Context {
	return proc.WithWrap(ctx, func() []string { return []string{"env", "FYR_PLACED=yes"} })
}

// daemonDirenv is a direnv whose `export json` leaves a daemon, as a dev
// shell's hook that starts a compile server does. The daemon keeps direnv's
// output open. pid reads the daemon's pid.
func daemonDirenv(t *testing.T) (bin string, pid func() int) {
	t.Helper()
	dir := t.TempDir()
	bin, pidFile := filepath.Join(dir, "direnv"), filepath.Join(dir, "pid")
	script := "#!/bin/sh\nsleep 120 &\necho $! >'" + pidFile + "'\necho '{\"A\":\"1\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	pid = func() int {
		b, _ := os.ReadFile(pidFile)
		n, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			t.Fatalf("the hook started no daemon: %v", err)
		}
		return n
	}
	t.Cleanup(func() {
		b, _ := os.ReadFile(pidFile)
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			syscall.Kill(n, syscall.SIGKILL)
		}
	})
	return bin, pid
}

// The daemon a folder's .envrc leaves is in the cgroup the placement names,
// not in fyrd's, and the variables are read although it holds the output.
func TestFolderEnvDaemonIsNotInFyrdsCgroup(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("no cgroups")
	}
	own := cgroupOf(t, os.Getpid())
	dir := filepath.Join("/sys/fs/cgroup", own, "fyr-place-test-"+strconv.Itoa(os.Getpid()))
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Skipf("this process may not make a cgroup: %v", err)
	}
	t.Cleanup(func() { // empty once the daemon, killed before this, is gone
		for range 100 {
			if os.Remove(dir) == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Errorf("%s stayed", dir)
	})
	ctx, done := proc.WithCgroup(t.Context(), dir)
	defer done()
	if err := proc.Command(ctx, "true").Run(); err != nil {
		t.Skipf("this process may not start one in its cgroup: %v", err)
	}
	bin, pid := daemonDirenv(t)
	out, err := direnvExportJSON(ctx, bin, t.TempDir())
	if err != nil || strings.TrimSpace(string(out)) != `{"A":"1"}` {
		t.Fatalf("export: %q %v", out, err)
	}
	if got, want := cgroupOf(t, pid()), strings.TrimPrefix(dir, "/sys/fs/cgroup"); got != want {
		t.Fatalf("the daemon runs in %s, want %s (fyrd is in %s)", got, want, own)
	}
}

func cgroupOf(t *testing.T, pid int) string {
	t.Helper()
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		t.Fatal(err)
	}
	_, p, ok := strings.Cut(string(b), "0::")
	if !ok {
		t.Skip("no cgroup v2")
	}
	return strings.TrimSpace(p)
}

func TestProbeRunsWhereItIsPlaced(t *testing.T) {
	t.Parallel()
	e := New(nil)
	e.Place = markPlace
	r := e.runProbe(t.Context(), probeJob{dir: t.TempDir(), sha: strings.Repeat("a", 40), repo: "acme/app", stage: core.PlaybookEntry{Probe: "echo placed=$FYR_PLACED"}})
	if r.note != "placed=yes" {
		t.Fatalf("probe: %+v", r)
	}
}

// A Run card's script is placed; a root one is not, as its pkexec needs the
// scope RootArgv gives it.
func TestRunCardRunsWhereItIsPlaced(t *testing.T) {
	t.Parallel()
	for _, root := range []bool{false, true} {
		e := New(nil)
		e.Place = markPlace
		var argv []string
		e.LiveScripts = func(ctx context.Context, _ string, a []string, _ func(string)) (string, int, error) {
			argv = proc.Command(ctx, a[0], a[1:]...).Args
			return "", 0, nil
		}
		sc := core.Script{Argv: []string{"sh", "-c", "true"}, Dir: t.TempDir(), Root: root}
		if _, _, err := e.runPress("t_a", core.Effect{Kind: core.EffectScript, ScriptFx: &core.ScriptFx{Script: &sc}}); err != nil {
			t.Fatal(err)
		}
		if placed := len(argv) > 1 && argv[1] == "FYR_PLACED=yes"; placed == root {
			t.Errorf("root %v: %q", root, argv)
		}
	}
}

func TestMergeTrainGateRunsWhereItIsPlaced(t *testing.T) {
	t.Parallel()
	e := New(nil)
	e.Place = markPlace
	var argv []string
	e.TrainGate = func(ctx context.Context, _ string, _ []int) mergetrain.Result {
		argv = proc.Command(ctx, "bash").Args
		return mergetrain.Result{Err: context.Canceled}
	}
	e.runTrain(t.Context(), "acme/app", t.TempDir(), []mergetrain.Member{{Number: 1}})
	if len(argv) != 3 || argv[1] != "FYR_PLACED=yes" {
		t.Fatalf("gate: %q", argv)
	}
}

// change_open's worktree: the repository's post-checkout hook is placed.
func TestWorktreeHookRunsWhereItIsPlaced(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
	}
	os.MkdirAll(filepath.Join(repo, ".git", "hooks"), 0o755)
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "post-checkout"), []byte("#!/bin/sh\necho \"$FYR_PLACED\" >placed\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, time.Minute)
	h.e.Place = markPlace
	r := h.cmd("thread.create", "", core.Args{"cwd": repo, "text": "x"})
	if !r.OK {
		t.Fatalf("create: %+v", r)
	}
	h.wait(r.ThreadID, "done", state(core.Done))
	if out, isErr := callAs(t, h.e, r.ThreadID, "change_open", map[string]any{"title": "A", "branch": "feat/a", "workspace": true}); isErr {
		t.Fatalf("change_open: %s", out)
	}
	if b, err := os.ReadFile(filepath.Join(repo, ".claude", "worktrees", "feat-a", "placed")); err != nil || string(b) != "yes\n" {
		t.Fatalf("the hook: %q %v", b, err)
	}
}
