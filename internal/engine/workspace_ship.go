package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

// Selective per-branch workspace.ship (ownerOnly, decision 0054).
// Ships owner-selected branches one by one (never "Combine into 1 PR"):
// rejects running threads or dirty worktrees upfront with per-branch errors,
// optionally wires WorkspaceDeps in Stack.Projects (or ws.Projects) order,
// resumes any held thread, and sends each thread an owner push/PR instruction.

type shipBranchArg struct {
	Thread string `json:"thread"`
	Change string `json:"change"`
}

type workspaceShipArgs struct {
	ID       string
	Branches []shipBranchArg
	Ordered  bool
}

type shipBranchError struct {
	Thread string `json:"thread"`
	Change string `json:"change"`
	Branch string `json:"branch,omitempty"`
	Reason string `json:"reason"`
}

func init() {
	hostCommand(core.KindWorkspaceShip, parseWorkspaceShip, func(e *Engine, in core.Input, a workspaceShipArgs) api.Reply {
		return e.runWorkspaceShip(in, a)
	})
}

func parseWorkspaceShip(a core.Args) (workspaceShipArgs, error) {
	id := strings.TrimSpace(a.Str("id"))
	if id == "" {
		return workspaceShipArgs{}, badArgs("id is required")
	}
	raw, ok := a["branches"]
	if !ok || raw == nil {
		return workspaceShipArgs{}, badArgs("branches is required")
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return workspaceShipArgs{}, badArgs("branches must be a list of {thread, change}")
	}
	var branches []shipBranchArg
	if err := json.Unmarshal(b, &branches); err != nil {
		return workspaceShipArgs{}, badArgs("branches must be a list of {thread, change}")
	}
	if len(branches) == 0 {
		return workspaceShipArgs{}, badArgs("select at least one branch to ship")
	}
	dedup := make([]shipBranchArg, 0, len(branches))
	seen := map[core.ChangeRef]bool{}
	for _, br := range branches {
		br.Thread = strings.TrimSpace(br.Thread)
		br.Change = strings.TrimSpace(br.Change)
		if br.Thread == "" || br.Change == "" {
			return workspaceShipArgs{}, badArgs("each branch needs thread and change")
		}
		ref := core.ChangeRef{Thread: br.Thread, Change: br.Change}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		dedup = append(dedup, br)
	}
	ordered, _ := a["ordered"].(bool)
	return workspaceShipArgs{ID: id, Branches: dedup, Ordered: ordered}, nil
}

func (w *WorkspaceStacks) runWorkspaceShip(in core.Input, a workspaceShipArgs) api.Reply {
	e := w.e
	// Pre-warm any cold selected threads before locking e.mu.
	for _, br := range a.Branches {
		if err := e.warm(br.Thread); err != nil {
			return failed(500, err.Error())
		}
	}

	type resolvedBranch struct {
		ref         core.ChangeRef
		branch      string
		projectID   string
		projectName string
		prNumber    int
		prURL       string
		worktree    string
		landed      bool
		held        bool
		dirtyCond   bool
	}

	e.mu.Lock()
	g := e.goals[a.ID]
	if g == nil {
		e.mu.Unlock()
		return failed(404, "no workspace "+a.ID)
	}
	if g.FinishedAt != nil {
		e.mu.Unlock()
		return failed(409, "workspace "+g.Title+" is finished")
	}
	var projOrder []string
	if g.StackID != "" {
		if st := e.stacks[g.StackID]; st != nil {
			projOrder = st.ProjectIDs()
		}
	}
	if len(projOrder) == 0 {
		projOrder = slices.Clone(g.Projects)
	}
	existingDeps := slices.Clone(g.Deps)

	resolved := make([]resolvedBranch, 0, len(a.Branches))
	var branchErrs []shipBranchError
	for _, br := range a.Branches {
		if !slices.Contains(g.Threads, br.Thread) {
			e.mu.Unlock()
			return failed(400, fmt.Sprintf("thread %s is not in workspace %q", br.Thread, g.Title))
		}
		t := e.threads[br.Thread]
		if t == nil {
			e.mu.Unlock()
			return failed(404, "no thread "+br.Thread)
		}
		c := core.FindChange(t, br.Change)
		if c == nil {
			e.mu.Unlock()
			return failed(404, fmt.Sprintf("thread %s has no change %q", br.Thread, br.Change))
		}
		if t.ArchivedAt != nil {
			branchErrs = append(branchErrs, shipBranchError{Thread: br.Thread, Change: c.ID, Branch: c.Branch, Reason: "thread is archived"})
			continue
		}
		if t.Running || t.RunningTasks() > 0 {
			branchErrs = append(branchErrs, shipBranchError{Thread: br.Thread, Change: c.ID, Branch: c.Branch, Reason: "thread is currently running"})
			continue
		}
		if len(t.Decisions) > 0 {
			branchErrs = append(branchErrs, shipBranchError{Thread: br.Thread, Change: c.ID, Branch: c.Branch, Reason: "thread has an open question or approval"})
			continue
		}
		dirtyCond := false
		for _, k := range c.Conditions {
			if k.Type == core.CondClean && k.Status == core.CondPending {
				dirtyCond = true
				break
			}
		}
		pr := e.projectForChange(t, c)
		pid, pname := "", ""
		if pr != nil {
			pid, pname = pr.ID, pr.Name
		}
		wt := ""
		if c.Workspace != nil {
			wt = c.Workspace.Path
		}
		landed := c.Phase.Reached(core.PhaseLanded) && (c.PhaseBy != core.ByAgent || c.ForgeMerged())
		resolved = append(resolved, resolvedBranch{
			ref:         core.ChangeRef{Thread: br.Thread, Change: c.ID},
			branch:      c.Branch,
			projectID:   pid,
			projectName: pname,
			prNumber:    c.ForgeNumber(),
			prURL:       c.ForgeURL(),
			worktree:    wt,
			landed:      landed,
			held:        t.Hold != nil,
			dirtyCond:   dirtyCond,
		})
	}
	e.mu.Unlock()

	// Live dirty check outside e.mu for worktrees on disk.
	git := e.git()
	for _, rb := range resolved {
		dirty := rb.dirtyCond
		if !dirty && rb.worktree != "" {
			if fi, err := os.Stat(rb.worktree); err == nil && fi.IsDir() {
				if f := git.Facts(rb.worktree); f.Dirty > 0 {
					dirty = true
				}
			}
		}
		if dirty {
			branchErrs = append(branchErrs, shipBranchError{
				Thread: rb.ref.Thread,
				Change: rb.ref.Change,
				Branch: rb.branch,
				Reason: "worktree has uncommitted edits",
			})
		}
	}

	if len(branchErrs) > 0 {
		parts := make([]string, len(branchErrs))
		for i, be := range branchErrs {
			label := be.Branch
			if label == "" {
				label = be.Thread + "/" + be.Change
			}
			parts[i] = fmt.Sprintf("%s: %s", label, be.Reason)
		}
		return api.Reply{
			Error:  "cannot ship selected branches: " + strings.Join(parts, "; "),
			Status: 409,
			Result: map[string]any{"errors": branchErrs},
		}
	}

	// Build labels for naming upstream dependencies in prompts.
	labelOf := func(rb resolvedBranch) string {
		if rb.prNumber > 0 {
			if rb.projectName != "" {
				return fmt.Sprintf("%s PR #%d", rb.projectName, rb.prNumber)
			}
			return fmt.Sprintf("PR #%d", rb.prNumber)
		}
		name := rb.branch
		if name == "" {
			name = rb.ref.String()
		}
		if rb.projectName != "" {
			return fmt.Sprintf("%s (%s)", rb.projectName, name)
		}
		return name
	}

	upstreamLabels := map[core.ChangeRef][]string{}
	addUpstreamLabel := func(from core.ChangeRef, lbl string) {
		if !slices.Contains(upstreamLabels[from], lbl) {
			upstreamLabels[from] = append(upstreamLabels[from], lbl)
		}
	}

	// Wire WorkspaceDeps when ordered: true following Stack.Projects (or ws.Projects)
	// order, skipping already-landed branches.
	var wiredDeps []core.GoalDep
	if a.Ordered {
		tiers := map[int][]resolvedBranch{}
		var tierKeys []int
		for _, rb := range resolved {
			if rb.landed {
				continue
			}
			idx := slices.Index(projOrder, rb.projectID)
			if idx < 0 {
				continue
			}
			if _, ok := tiers[idx]; !ok {
				tierKeys = append(tierKeys, idx)
			}
			tiers[idx] = append(tiers[idx], rb)
		}
		slices.Sort(tierKeys)
		for i := 1; i < len(tierKeys); i++ {
			prevTier := tiers[tierKeys[i-1]]
			curTier := tiers[tierKeys[i]]
			for _, cur := range curTier {
				for _, prev := range prevTier {
					if cur.ref == prev.ref {
						continue
					}
					depReply := e.applyGoal(core.Input{
						Source: core.FromOwner,
						Kind:   core.KindGoalDep,
						Actor:  in.Actor,
						Front:  in.Front,
						Args: core.Args{
							"id":          a.ID,
							"fromThread":  cur.ref.Thread,
							"fromChange":  cur.ref.Change,
							"afterThread": prev.ref.Thread,
							"afterChange": prev.ref.Change,
						},
					})
					if !depReply.OK {
						return depReply
					}
					wiredDeps = append(wiredDeps, core.GoalDep{From: cur.ref, After: prev.ref})
					addUpstreamLabel(cur.ref, labelOf(prev))
				}
			}
		}
	}

	// Also note any pre-existing upstream deps for selected branches.
	if len(existingDeps) > 0 {
		e.mu.Lock()
		for _, rb := range resolved {
			for _, d := range existingDeps {
				if d.From != rb.ref {
					continue
				}
				lbl := d.After.String()
				if t := e.threads[d.After.Thread]; t != nil {
					if c := core.FindChange(t, d.After.Change); c != nil {
						pname := ""
						if pr := e.projectForChange(t, c); pr != nil {
							pname = pr.Name
						}
						lbl = labelOf(resolvedBranch{ref: d.After, branch: c.Branch, projectName: pname, prNumber: c.ForgeNumber()})
					}
				}
				addUpstreamLabel(rb.ref, lbl)
			}
		}
		e.mu.Unlock()
	}

	// Resume any held thread and send each selected branch its owner ship prompt.
	resumed := map[string]bool{}
	shipped := make([]map[string]any, 0, len(resolved))
	for i, rb := range resolved {
		if rb.held && !resumed[rb.ref.Thread] {
			r := e.submit(core.Input{
				Source: core.FromOwner,
				Kind:   core.KindResume,
				Thread: rb.ref.Thread,
				Args:   core.Args{},
				CmdID:  fmt.Sprintf("%s:resume:%s", in.CmdID, rb.ref.Thread),
				Actor:  in.Actor,
				Front:  in.Front,
			})
			if !r.OK {
				return r
			}
			resumed[rb.ref.Thread] = true
		}

		branchLabel := rb.branch
		if branchLabel == "" {
			branchLabel = rb.ref.Change
		}
		var text string
		if rb.prNumber > 0 {
			text = fmt.Sprintf("Push the new local commits on `%s` to PR #%d and ensure merge is requested.", branchLabel, rb.prNumber)
		} else {
			text = fmt.Sprintf("Push `%s`, open PR with `pr_create`, and request merge.", branchLabel)
		}
		if ups := upstreamLabels[rb.ref]; len(ups) > 0 {
			text += fmt.Sprintf(" Note: merge waits on upstream dependency %s.", strings.Join(ups, ", "))
		}

		r := e.submit(core.Input{
			Source: core.FromOwner,
			Kind:   "thread.send",
			Thread: rb.ref.Thread,
			Args:   core.Args{"text": text},
			CmdID:  fmt.Sprintf("%s:ship:%d:%s", in.CmdID, i, rb.ref.Change),
			Actor:  in.Actor,
			Front:  in.Front,
		})
		if !r.OK {
			return r
		}
		shipped = append(shipped, map[string]any{
			"thread": rb.ref.Thread,
			"change": rb.ref.Change,
			"branch": rb.branch,
			"pr":     rb.prNumber,
		})
	}

	return done(map[string]any{
		"id":      a.ID,
		"shipped": shipped,
		"deps":    wiredDeps,
	})
}
