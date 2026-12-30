package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/fsutil"
	"github.com/meros/fyr/internal/proc"
	"github.com/meros/fyr/internal/store"
)

// Ephemeral _try-<ws-short> assembly, HostLiveSlot updates, workspace.try,
// workspace.rollback, and agent workspace_try Run card creation (decision 0054).

// TryScriptRunner runs a workspace Try or Rollback script with explicit
// FYR_WS_* env vars (passed exclusively via exec.Cmd.Env); tests may replace it.
type TryScriptRunner func(ctx context.Context, dir string, argv []string, env []string, out func(string)) (string, int, error)

// tryTimeout bounds one workspace.try or workspace.rollback execution.
const tryTimeout = 30 * time.Minute

// maxTryOutput caps streamed/stored output for a WorkspaceTryRun.
const maxTryOutput = 64 * 1024

type workspaceTryArgs struct {
	ID             string
	AllowDirtyHead bool
}

type workspaceRollbackArgs struct {
	ID      string
	StackID string
}

func init() {
	hostCommand(core.KindWorkspaceTry, func(a core.Args) (workspaceTryArgs, error) {
		id := strings.TrimSpace(a.Str("id"))
		if id == "" {
			return workspaceTryArgs{}, badArgs("id is required")
		}
		allowDirty, _ := a["allowDirtyHead"].(bool)
		return workspaceTryArgs{ID: id, AllowDirtyHead: allowDirty}, nil
	}, func(e *Engine, _ core.Input, a workspaceTryArgs) api.Reply {
		return e.runWorkspaceTry(a)
	})

	hostCommand(core.KindWorkspaceRollback, func(a core.Args) (workspaceRollbackArgs, error) {
		id := strings.TrimSpace(a.Str("id"))
		stackID := strings.TrimSpace(a.Str("stackId"))
		if id == "" && stackID == "" {
			return workspaceRollbackArgs{}, badArgs("id or stackId is required")
		}
		return workspaceRollbackArgs{ID: id, StackID: stackID}, nil
	}, func(e *Engine, _ core.Input, a workspaceRollbackArgs) api.Reply {
		return e.runWorkspaceRollback(a)
	})
}

// tryCacheRoot returns the base directory for workspace Try caches (outside any
// repo worktree so Nix flakes never copy build artifacts into /nix/store).
func (w *WorkspaceStacks) tryCacheRoot() string {
	if w.TryCacheRoot != "" {
		return w.TryCacheRoot
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "fyr", "ws")
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return filepath.Join(os.TempDir(), "fyr", "ws")
	}
	return filepath.Join(home, ".cache", "fyr", "ws")
}

func (w *WorkspaceStacks) tryCacheDir(wsID string) string {
	return filepath.Join(w.tryCacheRoot(), tryWorktreeShort(wsID))
}

type tryManifestBranch struct {
	ThreadID string `json:"threadId"`
	ChangeID string `json:"changeId"`
	Branch   string `json:"branch"`
	Head     string `json:"head"`
}

type tryManifestProject struct {
	ProjectID string              `json:"projectId"`
	Name      string              `json:"name"`
	EnvSlug   string              `json:"envSlug"`
	Dir       string              `json:"dir"`
	Assembled bool                `json:"assembled"`
	Head      string              `json:"head,omitempty"`
	Branches  []tryManifestBranch `json:"branches,omitempty"`
}

type tryManifest struct {
	WorkspaceID    string               `json:"workspaceId"`
	WorkspaceTitle string               `json:"workspaceTitle"`
	StackID        string               `json:"stackId"`
	StackName      string               `json:"stackName"`
	CacheDir       string               `json:"cacheDir"`
	Projects       []tryManifestProject `json:"projects"`
}

type tryPlan struct {
	wsID         string
	wsTitle      string
	stack        core.Stack
	cacheDir     string
	manifestPath string
	cwd          string            // where TryCmd starts: the first project's entry in dirs
	dirs         map[string]string // EnvSlug -> path
	heads        map[string]string // projectID -> assembled/current HEAD SHA
	branchHeads  map[string]string // "<thread>/<change>" -> branch HEAD SHA
	env          []string          // FYR_WS_* env entries (passed exclusively via exec.Cmd.Env)
	workDirs     []string          // assembled _try-* worktree paths
}

// assembleWorkspaceTry snapshots workspace+stack state, assembles _try-<ws-short>
// for every stack project that has 1+ active workspace branches, writes the JSON
// manifest and cache dir outside any worktree, and builds FYR_WS_* env vars.
func (w *WorkspaceStacks) assembleWorkspaceTry(ctx context.Context, wsID string, allowDirtyHead bool) (*tryPlan, *api.Reply) {
	e := w.e
	type projSpec struct {
		sp       core.StackProject
		name     string
		folder   string
		branches []tryBranch
	}

	e.mu.Lock()
	g := e.goals[wsID]
	if g == nil {
		e.mu.Unlock()
		r := failed(404, "no workspace "+wsID)
		return nil, &r
	}
	if g.FinishedAt != nil {
		e.mu.Unlock()
		r := failed(409, "workspace "+g.Title+" is finished")
		return nil, &r
	}
	if g.StackID == "" {
		e.mu.Unlock()
		r := failed(400, "workspace has no stack attached")
		return nil, &r
	}
	st := e.stacks[g.StackID]
	if st == nil {
		e.mu.Unlock()
		r := failed(404, "no stack "+g.StackID)
		return nil, &r
	}
	wsTitle := g.Title
	stackCopy := *core.CloneStack(st)

	// Collect active in-flight workspace branches per project.
	byProj := map[string][]tryBranch{}
	seenBranch := map[string]bool{}
	for _, tid := range g.Threads {
		var t *core.Thread
		if live := e.threads[tid]; live != nil {
			t = live
		} else if c := e.cold[tid]; c != nil {
			t = c.t
		}
		if t == nil || t.ArchivedAt != nil {
			continue
		}
		for i := range t.Changes {
			c := &t.Changes[i]
			if !c.Phase.InFlight() || c.IsDone() || c.Branch == "" {
				continue
			}
			pr := e.projectForChange(t, c)
			if pr == nil {
				continue
			}
			key := pr.ID + "\x00" + c.Branch
			if seenBranch[key] {
				continue
			}
			seenBranch[key] = true
			wt := ""
			if c.Workspace != nil {
				wt = c.Workspace.Path
			}
			byProj[pr.ID] = append(byProj[pr.ID], tryBranch{
				ThreadID:     tid,
				ChangeID:     c.ID,
				ProjectName:  pr.Name,
				Branch:       c.Branch,
				WorktreePath: wt,
			})
		}
	}

	specs := make([]projSpec, 0, len(stackCopy.Projects))
	for _, sp := range stackCopy.Projects {
		pr := e.projects[sp.ProjectID]
		if pr == nil {
			continue
		}
		bs := byProj[sp.ProjectID]
		slices.SortFunc(bs, func(a, b tryBranch) int {
			if c := strings.Compare(a.Branch, b.Branch); c != 0 {
				return c
			}
			if c := strings.Compare(a.ThreadID, b.ThreadID); c != 0 {
				return c
			}
			return strings.Compare(a.ChangeID, b.ChangeID)
		})
		specs = append(specs, projSpec{
			sp:       sp,
			name:     pr.Name,
			folder:   pr.Folder,
			branches: bs,
		})
	}
	e.mu.Unlock()

	if len(specs) == 0 {
		r := failed(400, "stack has no projects on this host")
		return nil, &r
	}

	cacheDir := e.tryCacheDir(wsID)
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		r := failed(500, "create workspace cache dir: "+err.Error())
		return nil, &r
	}
	manifestPath := filepath.Join(cacheDir, "manifest.json")

	plan := &tryPlan{
		wsID:         wsID,
		wsTitle:      wsTitle,
		stack:        stackCopy,
		cacheDir:     cacheDir,
		manifestPath: manifestPath,
		dirs:         make(map[string]string, len(specs)),
		heads:        make(map[string]string, len(specs)),
		branchHeads:  map[string]string{},
	}

	manifest := tryManifest{
		WorkspaceID:    wsID,
		WorkspaceTitle: wsTitle,
		StackID:        stackCopy.ID,
		StackName:      stackCopy.Name,
		CacheDir:       cacheDir,
		Projects:       make([]tryManifestProject, 0, len(specs)),
	}

	for _, ps := range specs {
		if ps.folder == "" {
			r := failed(400, fmt.Sprintf("project %q has no folder configured", ps.name))
			return nil, &r
		}
		if len(ps.branches) > 0 {
			res, err := assembleTry(ctx, tryAssembleReq{
				RepoDir:        ps.folder,
				WorkspaceID:    wsID,
				Branches:       ps.branches,
				AllowDirtyHead: allowDirtyHead,
			})
			if err != nil {
				var de *tryDirtyError
				if errors.As(err, &de) {
					r := api.Reply{
						Error:  de.Error(),
						Status: 409,
						Result: map[string]any{
							"code":        "dirty",
							"multiBranch": de.MultiBranch,
							"dirty":       de.Dirty,
						},
					}
					return nil, &r
				}
				var ce *tryConflictError
				if errors.As(err, &ce) {
					r := api.Reply{
						Error:  ce.Error(),
						Status: 409,
						Result: map[string]any{
							"code":            "conflict",
							"project":         ce.ProjectName,
							"branchA":         ce.BranchA,
							"branchB":         ce.BranchB,
							"conflictedFiles": ce.ConflictedFiles,
						},
					}
					return nil, &r
				}
				r := failed(500, err.Error())
				return nil, &r
			}
			plan.dirs[ps.sp.EnvSlug] = res.WorktreePath
			plan.heads[ps.sp.ProjectID] = res.AssembledSHA
			plan.workDirs = append(plan.workDirs, res.WorktreePath)
			maps.Copy(plan.branchHeads, res.BranchHeads)
			mbs := make([]tryManifestBranch, 0, len(ps.branches))
			for _, b := range ps.branches {
				mbs = append(mbs, tryManifestBranch{
					ThreadID: b.ThreadID,
					ChangeID: b.ChangeID,
					Branch:   b.Branch,
					Head:     res.BranchHeads[b.ThreadID+"/"+b.ChangeID],
				})
			}
			manifest.Projects = append(manifest.Projects, tryManifestProject{
				ProjectID: ps.sp.ProjectID,
				Name:      ps.name,
				EnvSlug:   ps.sp.EnvSlug,
				Dir:       res.WorktreePath,
				Assembled: true,
				Head:      res.AssembledSHA,
				Branches:  mbs,
			})
		} else {
			head := repoHeadSHA(ctx, ps.folder)
			plan.dirs[ps.sp.EnvSlug] = ps.folder
			if head != "" {
				plan.heads[ps.sp.ProjectID] = head
			}
			manifest.Projects = append(manifest.Projects, tryManifestProject{
				ProjectID: ps.sp.ProjectID,
				Name:      ps.name,
				EnvSlug:   ps.sp.EnvSlug,
				Dir:       ps.folder,
				Assembled: false,
				Head:      head,
			})
		}
	}

	b, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		r := failed(500, "marshal workspace manifest: "+err.Error())
		return nil, &r
	}
	if err := fsutil.WriteAtomic(manifestPath, append(b, '\n'), 0o644); err != nil {
		r := failed(500, "write workspace manifest: "+err.Error())
		return nil, &r
	}

	// V0.try-starts-in-copy: a relative command runs the changed code, so it
	// starts in the first project's combined copy when it has one.
	plan.cwd = plan.dirs[specs[0].sp.EnvSlug]

	env := []string{
		"FYR_WS_ID=" + wsID,
		"FYR_WS_TITLE=" + wsTitle,
		"FYR_WS_CACHE_DIR=" + cacheDir,
		"FYR_WS_MANIFEST=" + manifestPath,
	}
	for _, ps := range specs {
		env = append(env, "FYR_WS_DIR_"+ps.sp.EnvSlug+"="+plan.dirs[ps.sp.EnvSlug])
	}
	plan.env = env
	return plan, nil
}

// runWorkspaceTry executes owner-triggered workspace.try immediately when
// Stack.TryAllowed == true (works even when Lead == "" and len(Threads) == 0).
func (w *WorkspaceStacks) runWorkspaceTry(a workspaceTryArgs) api.Reply {
	e := w.e
	e.mu.Lock()
	g := e.goals[a.ID]
	if g == nil {
		e.mu.Unlock()
		return failed(404, "no workspace "+a.ID)
	}
	if g.FinishedAt != nil {
		e.mu.Unlock()
		return failed(409, "workspace is finished")
	}
	if g.StackID == "" {
		e.mu.Unlock()
		return failed(400, "workspace has no stack attached")
	}
	st := e.stacks[g.StackID]
	if st == nil {
		e.mu.Unlock()
		return failed(404, "no stack "+g.StackID)
	}
	if strings.TrimSpace(st.TryCmd) == "" {
		e.mu.Unlock()
		return failed(400, "stack has no try command configured")
	}
	if !st.TryAllowed {
		e.mu.Unlock()
		return failed(403, "stack try command is not allowed; allow it in Settings first")
	}
	if cur := e.tryRuns[a.ID]; cur != nil && cur.Running {
		e.mu.Unlock()
		return failed(409, "a try or rollback run is already in progress for this workspace")
	}
	e.mu.Unlock()

	plan, failReply := e.assembleWorkspaceTry(e.context(), a.ID, a.AllowDirtyHead)
	if failReply != nil {
		return *failReply
	}

	now := e.Now()
	e.mu.Lock()
	if cur := e.tryRuns[a.ID]; cur != nil && cur.Running {
		e.mu.Unlock()
		return failed(409, "a try or rollback run is already in progress for this workspace")
	}
	e.tryRuns[a.ID] = &core.WorkspaceTryRun{
		Kind:    "try",
		Running: true,
		At:      now,
		Heads:   maps.Clone(plan.heads),
	}
	if e.tryActive == nil {
		e.tryActive = map[string][]string{}
	}
	e.tryActive[a.ID] = slices.Clone(plan.workDirs)
	e.mu.Unlock()
	e.sendGoals()

	argv := core.RunArgv(plan.stack.TryCmd)
	e.goBG(func() {
		ctx, cancel := context.WithTimeout(e.context(), tryTimeout)
		defer cancel()
		runner := e.TryScriptRunner
		if runner == nil {
			runner = runScriptLiveEnv
		}
		feed := func(s string) {
			s = core.TruncTail(s, maxTryOutput)
			e.mu.Lock()
			if tr := e.tryRuns[a.ID]; tr != nil && tr.Running {
				tr.Output = s
			}
			e.mu.Unlock()
			e.sendGoals()
		}
		out, exit, err := runner(e.Place.In(ctx), plan.cwd, argv, plan.env, feed)
		endAt := e.Now()
		ok := exit == 0 && err == nil
		errMsg := ""
		if !ok {
			if err != nil {
				errMsg = err.Error()
			} else {
				errMsg = fmt.Sprintf("exit %d", exit)
			}
		}

		var slot *core.HostLiveSlot
		if ok {
			slot = &core.HostLiveSlot{
				StackID:     plan.stack.ID,
				WorkspaceID: a.ID,
				Heads:       maps.Clone(plan.heads),
				BranchHeads: maps.Clone(plan.branchHeads),
				At:          endAt,
			}
			if _, werr := e.st.Write(func(tx *store.Tx) error {
				return tx.PutLiveSlot(slot)
			}); werr != nil {
				log.Printf("workspace %s: persist live slot: %v", a.ID, werr)
				slot = nil
			}
		}

		e.mu.Lock()
		e.tryRuns[a.ID] = &core.WorkspaceTryRun{
			Kind:    "try",
			Running: false,
			OK:      ok,
			Exit:    exit,
			Output:  core.TruncTail(out, maxTryOutput),
			Error:   errMsg,
			At:      now,
			EndedAt: &endAt,
			Heads:   maps.Clone(plan.heads),
		}
		delete(e.tryActive, a.ID)
		if slot != nil {
			nextSlots := maps.Clone(e.liveSlots)
			nextSlots[slot.StackID] = slot
			e.liveSlots = nextSlots
		}
		e.mu.Unlock()

		if slot != nil {
			e.sendLiveSlots()
		}
		e.sendGoals()
	})

	return done(map[string]any{
		"id":       a.ID,
		"stackId":  plan.stack.ID,
		"running":  true,
		"cacheDir": plan.cacheDir,
		"manifest": plan.manifestPath,
		"dirs":     plan.dirs,
		"heads":    plan.heads,
	})
}

// runWorkspaceRollback executes owner-triggered workspace.rollback when
// Stack.RollbackAllowed == true, and clears HostLiveSlot for StackID on exit 0.
func (w *WorkspaceStacks) runWorkspaceRollback(a workspaceRollbackArgs) api.Reply {
	e := w.e
	e.mu.Lock()
	var g *core.Goal
	if a.ID != "" {
		g = e.goals[a.ID]
		if g == nil {
			e.mu.Unlock()
			return failed(404, "no workspace "+a.ID)
		}
	}
	stackID := a.StackID
	if stackID == "" && g != nil {
		stackID = g.StackID
	}
	if stackID == "" {
		e.mu.Unlock()
		return failed(400, "workspace has no stack attached")
	}
	st := e.stacks[stackID]
	if st == nil {
		e.mu.Unlock()
		return failed(404, "no stack "+stackID)
	}
	if strings.TrimSpace(st.RollbackCmd) == "" {
		e.mu.Unlock()
		return failed(400, "stack has no rollback command configured")
	}
	if !st.RollbackAllowed {
		e.mu.Unlock()
		return failed(403, "stack rollback command is not allowed; allow it in Settings first")
	}
	wsID := a.ID
	if wsID == "" {
		if slot := e.liveSlots[stackID]; slot != nil {
			wsID = slot.WorkspaceID
		}
	}
	runKey := wsID
	if runKey == "" {
		runKey = stackID
	}
	if cur := e.tryRuns[runKey]; cur != nil && cur.Running {
		e.mu.Unlock()
		return failed(409, "a try or rollback run is already in progress")
	}
	wsTitle := ""
	if g != nil {
		wsTitle = g.Title
	}
	stackCopy := *core.CloneStack(st)
	var cwd string
	dirs := map[string]string{}
	type dirItem struct {
		slug string
		path string
	}
	var dirList []dirItem
	for _, sp := range stackCopy.Projects {
		pr := e.projects[sp.ProjectID]
		if pr == nil || pr.Folder == "" {
			continue
		}
		if cwd == "" {
			cwd = pr.Folder // never the combined copy: it may be gone by now (V0.try-starts-in-copy)
		}
		dir := pr.Folder
		if wsID != "" {
			cand := tryWorktreePath(pr.Folder, wsID)
			if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
				dir = cand
			}
		}
		dirs[sp.EnvSlug] = dir
		dirList = append(dirList, dirItem{slug: sp.EnvSlug, path: dir})
	}
	now := e.Now()
	e.tryRuns[runKey] = &core.WorkspaceTryRun{
		Kind:    "rollback",
		Running: true,
		At:      now,
	}
	e.mu.Unlock()

	cacheDir := ""
	manifestPath := ""
	if wsID != "" {
		cacheDir = e.tryCacheDir(wsID)
		manifestPath = filepath.Join(cacheDir, "manifest.json")
	}
	if cwd == "" {
		cwd = cacheDir
	}
	env := []string{
		"FYR_WS_ID=" + wsID,
		"FYR_WS_TITLE=" + wsTitle,
		"FYR_WS_CACHE_DIR=" + cacheDir,
		"FYR_WS_MANIFEST=" + manifestPath,
	}
	for _, item := range dirList {
		env = append(env, "FYR_WS_DIR_"+item.slug+"="+item.path)
	}
	e.sendGoals()

	argv := core.RunArgv(stackCopy.RollbackCmd)
	e.goBG(func() {
		ctx, cancel := context.WithTimeout(e.context(), tryTimeout)
		defer cancel()
		runner := e.TryScriptRunner
		if runner == nil {
			runner = runScriptLiveEnv
		}
		feed := func(s string) {
			s = core.TruncTail(s, maxTryOutput)
			e.mu.Lock()
			if tr := e.tryRuns[runKey]; tr != nil && tr.Running {
				tr.Output = s
			}
			e.mu.Unlock()
			e.sendGoals()
		}
		out, exit, err := runner(e.Place.In(ctx), cwd, argv, env, feed)
		endAt := e.Now()
		ok := exit == 0 && err == nil
		errMsg := ""
		if !ok {
			if err != nil {
				errMsg = err.Error()
			} else {
				errMsg = fmt.Sprintf("exit %d", exit)
			}
		}

		cleared := false
		if ok {
			if _, werr := e.st.Write(func(tx *store.Tx) error {
				return tx.DeleteLiveSlot(stackCopy.ID)
			}); werr != nil {
				log.Printf("stack %s: clear live slot: %v", stackCopy.ID, werr)
			} else {
				cleared = true
			}
		}

		e.mu.Lock()
		e.tryRuns[runKey] = &core.WorkspaceTryRun{
			Kind:    "rollback",
			Running: false,
			OK:      ok,
			Exit:    exit,
			Output:  core.TruncTail(out, maxTryOutput),
			Error:   errMsg,
			At:      now,
			EndedAt: &endAt,
		}
		if cleared {
			nextSlots := maps.Clone(e.liveSlots)
			delete(nextSlots, stackCopy.ID)
			e.liveSlots = nextSlots
		}
		e.mu.Unlock()

		if cleared {
			e.sendLiveSlots()
		}
		e.sendGoals()
	})

	return done(map[string]any{
		"id":      wsID,
		"stackId": stackCopy.ID,
		"running": true,
		"dirs":    dirs,
	})
}

// WorkspaceTry implements the agent MCP tool workspace_try: it assembles
// _try-<ws-short> cleanly first (surfacing dirty/conflict errors to the agent
// before bothering the owner), then opens a standard owner-approved Run card
// on thread self carrying the exact TryCmd and resolved FYR_WS_* env vars.
func (w *WorkspaceStacks) WorkspaceTry(ctx context.Context, self string, allowDirtyHead bool, why string) (string, error) {
	e := w.e
	g := e.goalOf(self)
	if g == nil {
		return "", errors.New("this thread is not in an open workspace")
	}
	e.mu.Lock()
	if g.StackID == "" {
		e.mu.Unlock()
		return "", errors.New("this workspace has no stack attached")
	}
	st := e.stacks[g.StackID]
	if st == nil {
		e.mu.Unlock()
		return "", fmt.Errorf("stack %q not found", g.StackID)
	}
	if strings.TrimSpace(st.TryCmd) == "" {
		e.mu.Unlock()
		return "", fmt.Errorf("stack %q has no try command configured", st.Name)
	}
	e.mu.Unlock()

	plan, failReply := e.assembleWorkspaceTry(ctx, g.ID, allowDirtyHead)
	if failReply != nil {
		return "", errors.New(failReply.Error)
	}

	var dirParts []string
	for _, sp := range plan.stack.Projects {
		if d := plan.dirs[sp.EnvSlug]; d != "" {
			dirParts = append(dirParts, fmt.Sprintf("FYR_WS_DIR_%s=%s", sp.EnvSlug, d))
		}
	}
	cardWhy := strings.TrimSpace(why)
	if cardWhy == "" {
		cardWhy = fmt.Sprintf("Try %s (%s)", plan.stack.Name, strings.Join(dirParts, ", "))
	} else {
		cardWhy = fmt.Sprintf("%s (%s)", cardWhy, strings.Join(dirParts, ", "))
	}
	// RunRequestArgs.Why is bounded to 200 chars in core.checkRequest.
	if len(cardWhy) > 196 {
		cardWhy = cardWhy[:193] + "..."
	}

	req := core.RunRequestArgs{
		Command: plan.stack.TryCmd,
		Env:     plan.env,
		Why:     cardWhy,
		Cwd:     plan.cwd,
	}
	if _, err := e.Apply(core.Input{
		Source: core.FromAgent,
		Kind:   core.KindRunRequest,
		Thread: self,
		Args:   req,
	}); err != nil {
		return "", err
	}
	return fmt.Sprintf("Assembled workspace %q and opened a Run card for the owner with stack %q try command.\nResolved paths:\n- %s\n- FYR_WS_CACHE_DIR=%s\n- FYR_WS_MANIFEST=%s\nEnd your turn or wait for the owner to run it.",
		plan.wsTitle, plan.stack.Name, strings.Join(dirParts, "\n- "), plan.cacheDir, plan.manifestPath), nil
}

// cleanupWorkspaceTry removes _try-<ws-short> across repoDirs and deletes the
// workspace's external FYR_WS_CACHE_DIR, skipping if a Try run is currently active.
func (w *WorkspaceStacks) cleanupWorkspaceTry(wsID string, repoDirs []string) {
	e := w.e
	if wsID == "" {
		return
	}
	e.mu.Lock()
	busy := e.tryRuns[wsID] != nil && e.tryRuns[wsID].Running
	e.mu.Unlock()
	if busy {
		return
	}
	ctx := e.context()
	seen := map[string]bool{}
	for _, dir := range repoDirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		if err := removeTryWorktree(ctx, dir, wsID); err != nil {
			log.Printf("workspace %s: remove _try worktree in %s: %v", wsID, dir, err)
		}
	}
	_ = os.RemoveAll(e.tryCacheDir(wsID))
}

// PruneOrphanTryWorktrees removes any _try-* worktrees and cache directories
// belonging to closed/deleted workspaces, skipping any _try-* currently running
// a Try command or holding a live process CWD.
func (w *WorkspaceStacks) PruneOrphanTryWorktrees(liveCwds []string) []string {
	e := w.e
	e.mu.Lock()
	activeShorts := map[string]bool{}
	for _, g := range e.goals {
		if g.FinishedAt == nil {
			activeShorts[tryWorktreeShort(g.ID)] = true
		}
	}
	busyPaths := map[string]bool{}
	for wsID, paths := range e.tryActive {
		activeShorts[tryWorktreeShort(wsID)] = true
		for _, p := range paths {
			busyPaths[filepath.Clean(p)] = true
		}
	}
	repoDirs := make([]string, 0, len(e.projects))
	for _, p := range e.projects {
		if p.Folder != "" {
			repoDirs = append(repoDirs, p.Folder)
		}
	}
	e.mu.Unlock()

	isBusy := func(wtPath string) bool {
		clean := filepath.Clean(wtPath)
		if busyPaths[clean] {
			return true
		}
		for _, c := range liveCwds {
			if c != "" && (filepath.Clean(c) == clean || strings.HasPrefix(filepath.Clean(c), clean+string(filepath.Separator))) {
				return true
			}
		}
		return false
	}
	removed := pruneOrphanTryWorktrees(e.context(), repoDirs, activeShorts, isBusy)

	// Also prune orphan external cache dirs under tryCacheRoot().
	cacheRoot := e.tryCacheRoot()
	if entries, err := os.ReadDir(cacheRoot); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() || activeShorts[ent.Name()] {
				continue
			}
			_ = os.RemoveAll(filepath.Join(cacheRoot, ent.Name()))
		}
	}
	return removed
}

// runScriptLiveEnv runs argv in dir with extraEnv appended exclusively via
// exec.Cmd.Env, streaming combined stdout/stderr to out.
func runScriptLiveEnv(ctx context.Context, dir string, argv []string, extraEnv []string, out func(string)) (string, int, error) {
	cmd := proc.Command(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	var mu sync.Mutex
	var b bytes.Buffer
	w := lockedWriter{mu: &mu, b: &b}
	cmd.Stdout, cmd.Stderr = w, w
	snapshot := func() string { mu.Lock(); defer mu.Unlock(); return b.String() }
	doneCh := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		last := ""
		for {
			select {
			case <-doneCh:
				return
			case <-t.C:
				if s := snapshot(); s != last && out != nil {
					last = s
					out(s)
				}
			}
		}
	}()
	err := cmd.Run()
	close(doneCh)
	exit := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		exit = ee.ExitCode()
	} else if err != nil {
		exit = -1
		fmt.Fprintf(w, "\n%v", err)
	}
	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(w, "\nstopped after the time limit")
	}
	s := snapshot()
	if out != nil {
		out(s)
	}
	return s, exit, err
}
