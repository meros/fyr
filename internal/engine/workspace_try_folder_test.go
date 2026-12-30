package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// SPEC 3.19, V0.try-starts-in-copy: a relative Try command runs the changed
// code. It starts in the first project's combined copy when it has one, else
// in its normal folder, from the owner's button and on the agent's Run card
// alike. Rollback starts in the normal folder, also while the copy is there.
func TestTryStartsInCombinedCopy(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	h.e.TryCacheRoot = filepath.Join(h.dir, "try-cache")

	dirWM, dirBar := filepath.Join(h.dir, "acme-wm"), filepath.Join(h.dir, "acme-bar")
	projects := []any{}
	ids := map[string]string{}
	for _, dir := range []string{dirWM, dirBar} {
		initGitRepoTest(t, dir)
		if err := os.WriteFile(filepath.Join(dir, "which.txt"), []byte("old code\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunTest(t, dir, "add", "which.txt")
		gitRunTest(t, dir, "commit", "-m", "which")
		id := h.cmd(core.KindProjectCreate, "", core.Args{"name": filepath.Base(dir), "folder": dir}).Result.(map[string]any)["id"].(string)
		ids[dir] = id
		projects = append(projects, map[string]any{"projectId": id})
	}
	const cmd = "pwd -P && cat ./which.txt"
	stk := h.cmd(core.KindStackCreate, "", core.Args{"name": "acme desktop", "projects": projects, "tryCmd": cmd, "rollbackCmd": cmd}).Result.(map[string]any)["id"].(string)
	h.cmd(core.KindStackUpdate, "", core.Args{"id": stk, "tryAllowed": true, "rollbackAllowed": true})
	ws := h.cmd("workspace.create", "", core.Args{"title": "Style protocol", "stackId": stk}).Result.(map[string]any)["id"].(string)

	// branch gives the project at dir an unfinished branch in the workspace.
	branch := func(dir, name string) string {
		t.Helper()
		tid := h.cmd("thread.create", "", core.Args{"cwd": dir, "projectId": ids[dir], "text": name, "title": name, "goalId": ws}).ThreadID
		h.wait(tid, "done", state(core.Done))
		wt := filepath.Join(dir, ".claude", "worktrees", name)
		makeBranchWTTest(t, dir, wt, name, "which.txt", "new code\n")
		if txt, isErr := callAs(t, h.e, tid, "change_open", map[string]any{"key": name, "title": name, "branch": name}); isErr {
			t.Fatalf("change_open: %s", txt)
		}
		return tid
	}
	realDir := func(dir string) string {
		t.Helper()
		p, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ranIn := func(what, dir, code string) {
		t.Helper()
		run := waitTryDone(t, h.e, ws)
		if want := realDir(dir) + "\n" + code; !run.OK || strings.TrimSpace(run.Output) != want {
			t.Fatalf("%s: got %+v, want output %q", what, run, want)
		}
	}
	copyWM := tryWorktreePath(dirWM, ws)

	// Only the second project has a branch: the first has no copy to start in.
	branch(dirBar, "bar-one")
	h.cmd(core.KindWorkspaceTry, "", core.Args{"id": ws})
	ranIn("try without a copy of the first project", dirWM, "old code")

	tid := branch(dirWM, "wm-one")
	h.cmd(core.KindWorkspaceTry, "", core.Args{"id": ws})
	ranIn("try with a copy of the first project", copyWM, "new code")

	if out, isErr := callAs(t, h.e, tid, "workspace_try", map[string]any{}); isErr {
		t.Fatalf("workspace_try: %s", out)
	}
	th, _ := h.e.Thread(tid)
	if len(th.Offers) != 1 || th.Offers[0].Cwd != copyWM || th.Offers[0].Command != cmd {
		t.Fatalf("the Run card must name the copy %s: %+v", copyWM, th.Offers)
	}

	h.cmd(core.KindWorkspaceRollback, "", core.Args{"id": ws})
	ranIn("rollback", dirWM, "old code")
}
