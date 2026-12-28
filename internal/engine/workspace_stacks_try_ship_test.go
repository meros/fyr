package engine

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

func gitRunTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initGitRepoTest(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRunTest(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRunTest(t, dir, "add", "README.md")
	gitRunTest(t, dir, "commit", "-m", "initial")
}

func makeBranchWTTest(t *testing.T, repo, wtDir, branch, file, content string) string {
	t.Helper()
	gitRunTest(t, repo, "worktree", "add", "-b", branch, wtDir, "main")
	if err := os.WriteFile(filepath.Join(wtDir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRunTest(t, wtDir, "add", file)
	gitRunTest(t, wtDir, "commit", "-m", "add "+file)
	return gitRunTest(t, wtDir, "rev-parse", "HEAD")
}

func waitTryDone(t *testing.T, e *Engine, wsID string) core.WorkspaceTryRun {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, g := range e.Goals() {
			if g.ID == wsID && g.TryRun != nil && !g.TryRun.Running {
				return *g.TryRun
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for workspace %s try/rollback run to finish", wsID)
	return core.WorkspaceTryRun{}
}

// V0.workspace-stacks-try-ship: owner-only Stacks, TryAllowed/RollbackAllowed
// reset on edit, project.delete pruning, auto-populated workspace projects,
// ProjectPrompt static notes, owner-led 0-thread workspace.try, multi-branch
// _try-* assembly, FYR_WS_CACHE_DIR + FYR_WS_MANIFEST + env-only passing,
// HostLiveSlot + MovedBranches + rollback clear, cleanup on Close/Delete, and
// agent workspace_try Run card.
func TestStacksTryRollbackLiveSlotAndAgentTry(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	h.e.TryCacheRoot = filepath.Join(h.dir, "try-cache")

	dirWM := filepath.Join(h.dir, "acme-wm")
	dirBar := filepath.Join(h.dir, "acme-bar")
	dirCfg := filepath.Join(h.dir, "acme-host-config")
	initGitRepoTest(t, dirWM)
	initGitRepoTest(t, dirBar)
	initGitRepoTest(t, dirCfg)

	pWM := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-wm", "folder": dirWM}).Result.(map[string]any)["id"].(string)
	pBar := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-bar", "folder": dirBar}).Result.(map[string]any)["id"].(string)
	pCfg := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-host-config", "folder": dirCfg}).Result.(map[string]any)["id"].(string)

	// 1. Agent cannot call stack.create / stack.update / stack.delete.
	if r := h.e.submit(core.Input{
		Source: core.FromAgent,
		Kind:   core.KindStackCreate,
		Args:   core.Args{"name": "hijack", "projects": []any{map[string]any{"projectId": pWM}}},
	}); r.OK {
		t.Fatal("agent stack.create must be rejected")
	}

	// 2. Owner creates Stack with TryCmd, RollbackCmd, Notes.
	stkRes := h.cmd(core.KindStackCreate, "", core.Args{
		"name": "acme desktop",
		"projects": []any{
			map[string]any{"projectId": pWM, "envSlug": "ACME_WM"},
			map[string]any{"projectId": pBar, "envSlug": "ACME_BAR"},
			map[string]any{"projectId": pCfg, "envSlug": "ACME_CFG"},
		},
		"tryCmd":      "echo trying $FYR_WS_DIR_ACME_WM $FYR_WS_DIR_ACME_BAR",
		"rollbackCmd": "echo rolling back",
		"notes":       "Always check protocol version alignment.",
	})
	stkID := stkRes.Result.(map[string]any)["id"].(string)

	// 3. Owner-led 0-thread workspace created with stackId auto-populates projects[].
	wsZeroID := h.cmd("workspace.create", "", core.Args{"title": "Owner-led zero threads", "stackId": stkID}).Result.(map[string]any)["id"].(string)
	var wsZero core.GoalView
	for _, g := range h.e.Goals() {
		if g.ID == wsZeroID {
			wsZero = g
		}
	}
	if !slices.Equal(wsZero.Projects, []string{pWM, pBar, pCfg}) {
		t.Fatalf("workspace projects not auto-populated from stack: %v", wsZero.Projects)
	}

	// 3b. thread.create with goal: {stackId} auto-populates projects[] too!
	tLead := h.cmd("thread.create", "", core.Args{
		"cwd":       dirWM,
		"projectId": pWM,
		"text":      "start lead with stack",
		"title":     "Lead with stack",
		"goal":      map[string]any{"title": "Lead stack ws", "stackId": stkID},
	}).ThreadID
	h.wait(tLead, "done", state(core.Done))
	var wsLead core.GoalView
	for _, g := range h.e.Goals() {
		if g.Lead == tLead {
			wsLead = g
		}
	}
	if wsLead.StackID != stkID || !slices.Equal(wsLead.Projects, []string{pWM, pBar, pCfg}) {
		t.Fatalf("thread.create goal with stackId did not auto-populate projects: %+v", wsLead)
	}
	h.cmd(core.KindGoalDelete, "", core.Args{"id": wsLead.ID})

	// 4. workspace.try rejected with 403 while TryAllowed == false.
	if r := h.e.Command(api.Cmd{CommandID: "try-unallowed", Action: core.KindWorkspaceTry, Args: core.Args{"id": wsZeroID}}); r.OK || r.Status != 403 {
		t.Fatalf("expected 403 for unallowed tryCmd, got %+v", r)
	}

	// Approve TryCmd and RollbackCmd explicitly.
	h.cmd(core.KindStackUpdate, "", core.Args{"id": stkID, "tryAllowed": true, "rollbackAllowed": true})

	// Capture env & argv passed to TryScriptRunner.
	var mu sync.Mutex
	var gotArgv, gotEnv []string
	h.e.TryScriptRunner = func(_ context.Context, _ string, argv []string, env []string, out func(string)) (string, int, error) {
		mu.Lock()
		gotArgv = slices.Clone(argv)
		gotEnv = slices.Clone(env)
		mu.Unlock()
		if out != nil {
			out("building...\n")
		}
		return "building...\ndone\n", 0, nil
	}

	// 5. Owner-led 0-thread workspace.try succeeds immediately!
	tryReply := h.cmd(core.KindWorkspaceTry, "", core.Args{"id": wsZeroID})
	if !tryReply.OK {
		t.Fatalf("0-thread workspace.try failed: %+v", tryReply)
	}
	tr := waitTryDone(t, h.e, wsZeroID)
	if !tr.OK || tr.Kind != "try" || tr.Exit != 0 {
		t.Fatalf("unexpected 0-thread TryRun: %+v", tr)
	}
	mu.Lock()
	argv0, env0 := gotArgv, gotEnv
	mu.Unlock()
	// Verify TryCmd is passed verbatim (NEVER string-substituted!) and FYR_WS_* are in env only.
	if len(argv0) < 4 || argv0[len(argv0)-1] != "echo trying $FYR_WS_DIR_ACME_WM $FYR_WS_DIR_ACME_BAR" {
		t.Fatalf("TryCmd was modified instead of verbatim: %v", argv0)
	}
	envMap := func(es []string) map[string]string {
		m := map[string]string{}
		for _, kv := range es {
			if k, v, ok := strings.Cut(kv, "="); ok {
				m[k] = v
			}
		}
		return m
	}
	em0 := envMap(env0)
	if em0["FYR_WS_ID"] != wsZeroID || em0["FYR_WS_TITLE"] != "Owner-led zero threads" ||
		em0["FYR_WS_DIR_ACME_WM"] != dirWM || em0["FYR_WS_DIR_ACME_BAR"] != dirBar {
		t.Fatalf("unexpected 0-thread FYR_WS env: %+v", em0)
	}
	if !strings.HasPrefix(em0["FYR_WS_CACHE_DIR"], h.e.TryCacheRoot) || strings.HasPrefix(em0["FYR_WS_CACHE_DIR"], dirWM) {
		t.Fatalf("FYR_WS_CACHE_DIR must live outside worktrees: %s", em0["FYR_WS_CACHE_DIR"])
	}
	if _, err := os.Stat(em0["FYR_WS_MANIFEST"]); err != nil {
		t.Fatalf("FYR_WS_MANIFEST missing: %v", err)
	}
	var mf map[string]any
	mb, _ := os.ReadFile(em0["FYR_WS_MANIFEST"])
	if err := json.Unmarshal(mb, &mf); err != nil || mf["workspaceId"] != wsZeroID {
		t.Fatalf("invalid manifest JSON: %s (%v)", mb, err)
	}
	// HostLiveSlot recorded on exit 0!
	if slots := h.e.LiveSlots(); len(slots) != 1 || slots[0].StackID != stkID || slots[0].WorkspaceID != wsZeroID {
		t.Fatalf("expected HostLiveSlot for wsZero, got %+v", slots)
	}

	// 6. Multi-branch workspace with 2 acme-wm branches + 1 acme-bar branch.
	wsID := h.cmd("workspace.create", "", core.Args{"title": "Style protocol", "stackId": stkID}).Result.(map[string]any)["id"].(string)
	tWM1 := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "projectId": pWM, "text": "wm branch 1", "title": "WM 1", "goalId": wsID}).ThreadID
	tWM2 := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "projectId": pWM, "text": "wm branch 2", "title": "WM 2", "goalId": wsID}).ThreadID
	tBar := h.cmd("thread.create", "", core.Args{"cwd": dirBar, "projectId": pBar, "text": "bar branch", "title": "Bar 1", "goalId": wsID}).ThreadID
	for _, tid := range []string{tWM1, tWM2, tBar} {
		h.wait(tid, "done", state(core.Done))
	}

	// ProjectPrompt appends static Stack.Notes!
	if pp := h.e.ProjectPrompt(tWM1); !strings.Contains(pp, "Always check protocol version alignment.") {
		t.Fatalf("ProjectPrompt missing static Stack.Notes:\n%s", pp)
	}

	wtWM1 := filepath.Join(dirWM, ".claude", "worktrees", "wm-one")
	wtWM2 := filepath.Join(dirWM, ".claude", "worktrees", "wm-two")
	wtBar := filepath.Join(dirBar, ".claude", "worktrees", "bar-one")
	shaWM1 := makeBranchWTTest(t, dirWM, wtWM1, "feat/wm-one", "wm1.txt", "one\n")
	shaWM2 := makeBranchWTTest(t, dirWM, wtWM2, "feat/wm-two", "wm2.txt", "two\n")
	shaBar := makeBranchWTTest(t, dirBar, wtBar, "feat/bar-one", "bar1.txt", "bar\n")

	// Register changes with worktrees and observed revisions.
	openWTChange := func(tid, title, branch, wt, sha string) {
		t.Helper()
		if _, err := h.e.Apply(core.Input{
			Source: core.Observer(core.ObsGit),
			Kind:   core.KindGitObserved,
			Thread: tid,
			Args: core.GitFacts{
				Repo:   filepath.Dir(filepath.Dir(filepath.Dir(wt))),
				Path:   wt,
				Branch: branch,
				Base:   "main",
				Head:   sha[:7],
				Ahead:  1,
			},
		}); err != nil {
			t.Fatalf("observe %s: %v", branch, err)
		}
		if txt, isErr := callAs(t, h.e, tid, "change_open", map[string]any{"key": branch, "title": title, "branch": branch}); isErr {
			t.Fatalf("change_open %s: %s", branch, txt)
		}
		// Ensure change carries worktree path & head.
		th, _ := h.e.Thread(tid)
		for i := range th.Changes {
			if th.Changes[i].Branch == branch {
				h.e.mu.Lock()
				live := h.e.threads[tid]
				cp := core.CloneThread(live)
				cp.Changes[i].Workspace = &core.Workspace{Path: wt, Branch: branch, Base: "main", Head: sha[:7]}
				cp.Changes[i].Revisions = []core.Revision{{ID: sha[:7], Summary: "1 commit"}}
				h.e.putThread(cp)
				h.e.mu.Unlock()
			}
		}
	}
	openWTChange(tWM1, "WM one", "feat/wm-one", wtWM1, shaWM1)
	openWTChange(tWM2, "WM two", "feat/wm-two", wtWM2, shaWM2)
	openWTChange(tBar, "Bar one", "feat/bar-one", wtBar, shaBar)

	// 7. Run workspace.try combining 2 acme-wm branches + 1 acme-bar branch!
	h.cmd(core.KindWorkspaceTry, "", core.Args{"id": wsID})
	tr = waitTryDone(t, h.e, wsID)
	if !tr.OK {
		t.Fatalf("multi-branch try failed: %+v", tr)
	}
	mu.Lock()
	em1 := envMap(gotEnv)
	mu.Unlock()
	tryDirWM := em1["FYR_WS_DIR_ACME_WM"]
	tryDirBar := em1["FYR_WS_DIR_ACME_BAR"]
	if !isTryWorktree(tryDirWM) || !isTryWorktree(tryDirBar) {
		t.Fatalf("expected _try-* paths for both repos, got wm=%s bar=%s", tryDirWM, tryDirBar)
	}
	// Even 1-branch repo (acme-bar) MUST use _try-* and NEVER agent's live worktree!
	if tryDirBar == wtBar {
		t.Fatalf("single-branch repo must assemble into _try-*, not agent worktree %s", wtBar)
	}
	for _, f := range []string{filepath.Join(tryDirWM, "wm1.txt"), filepath.Join(tryDirWM, "wm2.txt"), filepath.Join(tryDirBar, "bar1.txt")} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("assembled file missing: %s (%v)", f, err)
		}
	}

	// Verify observeGit ignores _try-* worktrees completely (no fake Change cards).
	beforeCh := len(func() []core.Change { th, _ := h.e.Thread(tBar); return th.Changes }())
	h.e.observeGit(tBar, &core.GitFacts{Path: tryDirBar, Branch: "fake-try-branch", Head: "deadbeef"})
	afterCh := len(func() []core.Change { th, _ := h.e.Thread(tBar); return th.Changes }())
	if afterCh != beforeCh {
		t.Fatalf("observeGit created synthetic change from _try worktree: before=%d after=%d", beforeCh, afterCh)
	}

	// GoalView LiveSlot shows MovedBranches == 0 right after Try, then 1 after a new commit!
	findGoal := func(id string) core.GoalView {
		for _, g := range h.e.Goals() {
			if g.ID == id {
				return g
			}
		}
		t.Fatalf("goal %s not found", id)
		return core.GoalView{}
	}
	gv := findGoal(wsID)
	if gv.LiveSlot == nil || gv.LiveSlot.MovedBranches != 0 {
		t.Fatalf("expected LiveSlot MovedBranches=0 right after try, got %+v", gv.LiveSlot)
	}
	// Advance bar branch head on the thread record.
	h.e.mu.Lock()
	cpBar := core.CloneThread(h.e.threads[tBar])
	cpBar.Changes[0].Revisions = append(cpBar.Changes[0].Revisions, core.Revision{ID: "9999aaa"})
	h.e.putThread(cpBar)
	h.e.mu.Unlock()
	gv = findGoal(wsID)
	if gv.LiveSlot == nil || gv.LiveSlot.MovedBranches != 1 {
		t.Fatalf("expected LiveSlot MovedBranches=1 after commit, got %+v", gv.LiveSlot)
	}
	if txt, ok := h.e.GoalText(tBar, wsID); !ok || !strings.Contains(txt, "1 branch moved since last try") {
		t.Fatalf("workspace {} manifest missing stale branch count:\n%s", txt)
	}

	// 8. Agent MCP tool workspace_try:
	// First dirty wtWM1 -> multi-branch dirty error returned BEFORE creating any Run card!
	if err := os.WriteFile(filepath.Join(wtWM1, "dirty.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, isErr := callAs(t, h.e, tBar, "workspace_try", map[string]any{}); !isErr || !strings.Contains(out, "commit before combining branches") {
		t.Fatalf("expected dirty error from workspace_try, got err=%v out=%s", isErr, out)
	}
	if th, _ := h.e.Thread(tBar); len(th.Offers) != 0 {
		t.Fatalf("dirty workspace_try must not bother owner with Run card, got %+v", th.Offers)
	}
	// Clean dirty file -> workspace_try creates a normal owner-approved Run card with exact TryCmd + Env!
	os.Remove(filepath.Join(wtWM1, "dirty.txt"))
	out, isErr := callAs(t, h.e, tBar, "workspace_try", map[string]any{"why": "Verify style protocol"})
	if isErr || !strings.Contains(out, "Run card") {
		t.Fatalf("workspace_try failed: err=%v out=%s", isErr, out)
	}
	thBar, _ := h.e.Thread(tBar)
	if len(thBar.Offers) != 1 || !thBar.Offers[0].Request {
		t.Fatalf("expected 1 Run card offer on tBar, got %+v", thBar.Offers)
	}
	if thBar.Offers[0].Command != "echo trying $FYR_WS_DIR_ACME_WM $FYR_WS_DIR_ACME_BAR" {
		t.Fatalf("Run card command must be verbatim TryCmd, got %q", thBar.Offers[0].Command)
	}
	cardEnv := envMap(thBar.Offers[0].Env)
	if cardEnv["FYR_WS_DIR_ACME_WM"] != tryDirWM || cardEnv["FYR_WS_DIR_ACME_BAR"] != tryDirBar {
		t.Fatalf("Run card Env missing resolved FYR_WS_DIR_*: %+v", cardEnv)
	}
	// Verify running the Run card actually receives FYR_WS_* via exec.Cmd.Env (without Scripts override).
	h.cmd("action.run", tBar, core.Args{"on": core.OnThread, "action": thBar.Offers[0].ID, "digest": thBar.Offers[0].Digest})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		thNow, _ := h.e.Thread(tBar)
		if len(thNow.Runs) > 0 && !thNow.Runs[len(thNow.Runs)-1].Running {
			run := thNow.Runs[len(thNow.Runs)-1]
			if !run.OK || !strings.Contains(run.Output, tryDirWM) || !strings.Contains(run.Output, tryDirBar) {
				t.Fatalf("Run card did not execute with FYR_WS_DIR_* env: %+v", run)
			}
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 8b. Verify workspace.try merge conflict returns structured 409 with (branchA, branchB, conflictedFiles).
	tWM3 := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "projectId": pWM, "text": "wm conflict", "title": "WM 3", "goalId": wsID}).ThreadID
	h.wait(tWM3, "done", state(core.Done))
	wtWM3 := filepath.Join(dirWM, ".claude", "worktrees", "wm-three")
	shaWM3 := makeBranchWTTest(t, dirWM, wtWM3, "feat/wm-three", "wm1.txt", "conflicting content\n")
	openWTChange(tWM3, "WM conflict", "feat/wm-three", wtWM3, shaWM3)
	confReply := h.e.Command(api.Cmd{CommandID: "try-conflict", Action: core.KindWorkspaceTry, Args: core.Args{"id": wsID}})
	if confReply.OK || confReply.Status != 409 {
		t.Fatalf("expected 409 on merge conflict, got %+v", confReply)
	}
	cm, _ := confReply.Result.(map[string]any)
	if cm["code"] != "conflict" || cm["branchB"] != "feat/wm-three" {
		t.Fatalf("unexpected conflict reply payload: %+v", cm)
	}
	// Remove conflicting thread so subsequent steps continue cleanly.
	h.cmd(core.KindGoalThreads, "", core.Args{"id": wsID, "remove": []any{tWM3}})

	// 9. workspace.rollback clears HostLiveSlot on exit 0!
	h.cmd(core.KindWorkspaceRollback, "", core.Args{"id": wsID})
	rb := waitTryDone(t, h.e, wsID)
	if !rb.OK || rb.Kind != "rollback" {
		t.Fatalf("rollback failed: %+v", rb)
	}
	if slots := h.e.LiveSlots(); len(slots) != 0 {
		t.Fatalf("expected HostLiveSlot cleared after rollback, got %+v", slots)
	}
	if gv = findGoal(wsID); gv.LiveSlot != nil {
		t.Fatalf("expected GoalView.LiveSlot nil after rollback, got %+v", gv.LiveSlot)
	}

	// 10. Finishing workspace cleans _try-<ws-short> and FYR_WS_CACHE_DIR!
	cacheDir := em1["FYR_WS_CACHE_DIR"]
	h.cmd(core.KindGoalFinish, "", core.Args{"id": wsID})
	if _, err := os.Stat(tryDirWM); !os.IsNotExist(err) {
		t.Fatalf("_try worktree %s not removed on goal.finish", tryDirWM)
	}
	if _, err := os.Stat(tryDirBar); !os.IsNotExist(err) {
		t.Fatalf("_try worktree %s not removed on goal.finish", tryDirBar)
	}
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Fatalf("FYR_WS_CACHE_DIR %s not removed on goal.finish", cacheDir)
	}

	// 11. project.delete atomically prunes deleted project from Stack.Projects!
	h.cmd(core.KindProjectDelete, "", core.Args{"id": pCfg})
	ss := h.e.Stacks()
	if len(ss) != 1 || len(ss[0].Projects) != 2 || ss[0].Projects[0].ProjectID != pWM || ss[0].Projects[1].ProjectID != pBar {
		t.Fatalf("project.delete did not prune Stack.Projects: %+v", ss)
	}

	// 12. stack.delete clears StackID on referencing workspace (wsZeroID).
	h.cmd(core.KindStackDelete, "", core.Args{"id": stkID})
	if len(h.e.Stacks()) != 0 {
		t.Fatalf("expected 0 stacks after delete")
	}
	if g0 := findGoal(wsZeroID); g0.StackID != "" {
		t.Fatalf("stack.delete must clear Goal.StackID, got %q", g0.StackID)
	}
}

func TestWorkspaceShipSelectiveOrderedAndGuards(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)

	dirWM := filepath.Join(h.dir, "acme-wm")
	dirBar := filepath.Join(h.dir, "acme-bar")
	dirCfg := filepath.Join(h.dir, "acme-host-config")
	initGitRepoTest(t, dirWM)
	initGitRepoTest(t, dirBar)
	initGitRepoTest(t, dirCfg)

	pWM := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-wm", "folder": dirWM}).Result.(map[string]any)["id"].(string)
	pBar := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-bar", "folder": dirBar}).Result.(map[string]any)["id"].(string)
	pCfg := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-host-config", "folder": dirCfg}).Result.(map[string]any)["id"].(string)

	stkID := h.cmd(core.KindStackCreate, "", core.Args{
		"name": "acme desktop",
		"projects": []any{
			map[string]any{"projectId": pWM, "envSlug": "ACME_WM"},
			map[string]any{"projectId": pBar, "envSlug": "ACME_BAR"},
			map[string]any{"projectId": pCfg, "envSlug": "ACME_CFG"},
		},
	}).Result.(map[string]any)["id"].(string)

	wsID := h.cmd("workspace.create", "", core.Args{"title": "Ship wave", "stackId": stkID}).Result.(map[string]any)["id"].(string)
	tWM := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "projectId": pWM, "text": "wm work", "title": "WM", "goalId": wsID}).ThreadID
	tBar := h.cmd("thread.create", "", core.Args{"cwd": dirBar, "projectId": pBar, "text": "bar work", "title": "Bar", "goalId": wsID}).ThreadID
	tCfg := h.cmd("thread.create", "", core.Args{"cwd": dirCfg, "projectId": pCfg, "text": "cfg work", "title": "Cfg", "goalId": wsID}).ThreadID
	tSkip := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "projectId": pWM, "text": "extra work", "title": "Extra", "goalId": wsID}).ThreadID
	for _, tid := range []string{tWM, tBar, tCfg, tSkip} {
		h.wait(tid, "done", state(core.Done))
	}

	wtWM := filepath.Join(dirWM, ".claude", "worktrees", "ship-wm")
	wtBar := filepath.Join(dirBar, ".claude", "worktrees", "ship-bar")
	wtCfg := filepath.Join(dirCfg, ".claude", "worktrees", "ship-cfg")
	makeBranchWTTest(t, dirWM, wtWM, "feat/ship-wm", "wm.txt", "wm\n")
	makeBranchWTTest(t, dirBar, wtBar, "feat/ship-bar", "bar.txt", "bar\n")
	makeBranchWTTest(t, dirCfg, wtCfg, "feat/ship-cfg", "cfg.txt", "cfg\n")

	if txt, isErr := callAs(t, h.e, tWM, "change_open", map[string]any{"key": "feat/ship-wm", "title": "WM change", "branch": "feat/ship-wm"}); isErr {
		t.Fatal(txt)
	}
	if txt, isErr := callAs(t, h.e, tBar, "change_open", map[string]any{"key": "feat/ship-bar", "title": "Bar change", "branch": "feat/ship-bar", "pr": "https://github.com/acme/acme-bar/pull/42"}); isErr {
		t.Fatal(txt)
	}
	if txt, isErr := callAs(t, h.e, tCfg, "change_open", map[string]any{"key": "feat/ship-cfg", "title": "Cfg change", "branch": "feat/ship-cfg"}); isErr {
		t.Fatal(txt)
	}
	if txt, isErr := callAs(t, h.e, tSkip, "change_open", map[string]any{"key": "feat/unselected", "title": "Unselected", "branch": "feat/unselected"}); isErr {
		t.Fatal(txt)
	}

	// Attach worktrees + PR metadata on tBar.
	now := time.Now()
	PRWatch{E: h.e}.Observe(tBar, core.PR{URL: "https://github.com/acme/acme-bar/pull/42", Repo: "acme/acme-bar", Number: 42, State: core.PROpen, CheckedAt: &now})
	setWT := func(tid, wt, branch string) string {
		h.e.mu.Lock()
		defer h.e.mu.Unlock()
		cp := core.CloneThread(h.e.threads[tid])
		cp.Changes[0].Workspace = &core.Workspace{Path: wt, Branch: branch, Base: "main"}
		h.e.putThread(cp)
		return cp.Changes[0].ID
	}
	cWM := setWT(tWM, wtWM, "feat/ship-wm")
	cBar := setWT(tBar, wtBar, "feat/ship-bar")
	cCfg := setWT(tCfg, wtCfg, "feat/ship-cfg")

	// 1. Dirty worktree + running thread rejection (409 with per-branch errors, zero side effects!).
	if err := os.WriteFile(filepath.Join(wtWM, "uncommitted.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.e.mu.Lock()
	cpCfg := core.CloneThread(h.e.threads[tCfg])
	cpCfg.Running = true
	h.e.putThread(cpCfg)
	h.e.mu.Unlock()

	badShip := h.e.Command(api.Cmd{
		CommandID: "ship-bad",
		Action:    core.KindWorkspaceShip,
		Args: core.Args{
			"id":      wsID,
			"ordered": true,
			"branches": []any{
				map[string]any{"thread": tWM, "change": cWM},
				map[string]any{"thread": tBar, "change": cBar},
				map[string]any{"thread": tCfg, "change": cCfg},
			},
		},
	})
	if badShip.OK || badShip.Status != 409 {
		t.Fatalf("expected 409 for dirty+running ship, got %+v", badShip)
	}
	resMap, _ := badShip.Result.(map[string]any)
	errs, _ := resMap["errors"].([]shipBranchError)
	if len(errs) != 2 {
		t.Fatalf("expected 2 per-branch errors (running + dirty), got %+v", resMap)
	}
	// Verify zero deps were wired on rejection!
	for _, g := range h.e.Goals() {
		if g.ID == wsID && len(g.Deps) != 0 {
			t.Fatalf("rejected ship must not wire deps: %+v", g.Deps)
		}
	}

	// Clean dirty file, stop simulated running state, and put tBar on hold so ship must resume it!
	os.Remove(filepath.Join(wtWM, "uncommitted.txt"))
	h.e.mu.Lock()
	cpCfg = core.CloneThread(h.e.threads[tCfg])
	cpCfg.Running = false
	h.e.putThread(cpCfg)
	h.e.mu.Unlock()
	h.cmd(core.KindHold, tBar, core.Args{"why": "waiting to ship"})
	if th, _ := h.e.Thread(tBar); th.Hold == nil {
		t.Fatal("expected tBar on hold")
	}

	// Mark cCfg already landed so ordered: true skips wiring deps to/from already-landed branches.
	h.e.mu.Lock()
	cpCfg = core.CloneThread(h.e.threads[tCfg])
	cpCfg.Changes[0].Phase = core.PhaseLanded
	cpCfg.Changes[0].PhaseBy = core.ByObserved
	cpCfg.Changes[0].LandedAt = &now
	h.e.putThread(cpCfg)
	h.e.mu.Unlock()

	// 2. Selective ordered ship of tWM (no PR), tBar (existing PR #42, held), and tCfg (already landed); tSkip omitted!
	shipRes := h.cmd(core.KindWorkspaceShip, "", core.Args{
		"id":      wsID,
		"ordered": true,
		"branches": []any{
			map[string]any{"thread": tBar, "change": cBar}, // intentionally out of stack order to test Stack.Projects ordering!
			map[string]any{"thread": tWM, "change": cWM},
			map[string]any{"thread": tCfg, "change": cCfg},
		},
	})
	if !shipRes.OK {
		t.Fatalf("workspace.ship failed: %+v", shipRes)
	}

	// Verify WorkspaceDep wired Bar -> WM (in Stack.Projects order) and skipped landed Cfg!
	var ws core.GoalView
	for _, g := range h.e.Goals() {
		if g.ID == wsID {
			ws = g
		}
	}
	wantDep := core.GoalDep{
		From:  core.ChangeRef{Thread: tBar, Change: cBar},
		After: core.ChangeRef{Thread: tWM, Change: cWM},
	}
	if len(ws.Deps) != 1 || ws.Deps[0] != wantDep {
		t.Fatalf("expected 1 ordered dep Bar->WM (skipping landed Cfg), got %+v", ws.Deps)
	}

	// Verify held tBar was resumed!
	if th, _ := h.e.Thread(tBar); th.Hold != nil {
		t.Fatalf("workspace.ship must resume held thread tBar, hold=%+v", th.Hold)
	}

	// Wait for the async ship messages to be delivered and processed by the fake agent.
	for _, tid := range []string{tWM, tBar, tCfg} {
		h.wait(tid, "shipped", func(_ core.Thread, a core.Attention) bool {
			evs, _ := h.e.st.EventsFor(tid, 0, 200, false)
			for _, ev := range evs {
				if ev.Type == "user" && strings.Contains(string(ev.Data), "Push ") {
					return a.State == core.Done
				}
			}
			return false
		})
	}

	// Verify exact messages sent to tWM (new PR) and tBar (existing PR #42 + upstream dep note), and tSkip untouched!
	allUserTexts := func(tid string) []string {
		evs, err := h.e.st.EventsFor(tid, 0, 200, false)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, ev := range evs {
			if ev.Type == "user" {
				var d map[string]any
				json.Unmarshal(ev.Data, &d)
				if s, _ := d["text"].(string); s != "" {
					out = append(out, s)
				}
			}
		}
		return out
	}
	wmMsgs := strings.Join(allUserTexts(tWM), "\n")
	barMsgs := strings.Join(allUserTexts(tBar), "\n")
	skipMsgs := allUserTexts(tSkip)
	if !strings.Contains(wmMsgs, "Push `feat/ship-wm`, open PR with `pr_create`, and request merge.") {
		t.Fatalf("unexpected WM ship messages: %q", wmMsgs)
	}
	if !strings.Contains(barMsgs, "Push the new local commits on `feat/ship-bar` to PR #42 and ensure merge is requested.") ||
		!strings.Contains(barMsgs, "acme-wm (feat/ship-wm)") {
		t.Fatalf("unexpected Bar ship messages: %q", barMsgs)
	}
	if len(skipMsgs) != 1 || skipMsgs[0] != "extra work" {
		t.Fatalf("unselected thread tSkip should not receive a ship message, got %q", skipMsgs)
	}
}
