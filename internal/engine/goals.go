package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/stream"
)

// Goals (SPEC 3.19). The record and every rule are in core
// (goal.go, goalview.go); this is their store, their frame and the agent's
// one tool.

// goalKeep is how long a finished goal stays in the state.
const goalKeep = 30 * 24 * time.Hour

// loadGoals reads the goals/workspaces. Unknown member threads and deleted
// projects are pruned. Open workspaces with 0 threads are kept, and Lead is
// never auto-promoted from Threads[0] (decision 0054). Call it with e.mu held,
// after threads and projects are loaded.
func (e *Engine) loadGoals() error {
	gs, err := e.st.Goals()
	if err != nil {
		return err
	}
	for _, g := range gs {
		g.Threads = slices.DeleteFunc(g.Threads, func(id string) bool { return !e.known(id) })
		if g.Threads == nil {
			g.Threads = []string{}
		}
		if len(g.Projects) > 0 {
			g.Projects = slices.DeleteFunc(g.Projects, func(pid string) bool { return e.projects[pid] == nil })
			if len(g.Projects) == 0 {
				g.Projects = nil
			}
		}
		if g.StackID != "" && e.stacks[g.StackID] == nil {
			g.StackID = ""
		}
		if len(g.Threads) == 0 && g.FinishedAt != nil {
			continue
		}
		// Never auto-promote Threads[0] to Lead.
		if g.Lead != "" && !slices.Contains(g.Threads, g.Lead) {
			g.Lead = ""
		}
		if len(g.Deps) > 0 {
			g.Deps = slices.DeleteFunc(g.Deps, func(d core.GoalDep) bool {
				return !e.known(d.From.Thread)
			})
			if len(g.Deps) == 0 {
				g.Deps = nil
			}
		}
		e.goals[g.ID] = g
	}
	return nil
}

// goalEnvLocked is what the goals read of the host at now. Call it, and what
// it returns, with e.mu held.
func (e *Engine) goalEnvLocked(now time.Time) core.GoalEnv {
	return core.GoalEnv{On: e.autoMergeOn, Projects: e.projects, Stacks: e.stacks, LiveSlots: e.liveSlots, TryRuns: e.tryRuns, Look: func(id string) *core.GoalThread {
		if t := e.threads[id]; t != nil {
			return &core.GoalThread{T: t, Att: core.ComputeWith(t, e.view(id), now, e.autoMergeOn)}
		}
		if r := e.cold[id]; r != nil {
			return &core.GoalThread{T: r.t, Att: r.att}
		}
		return nil
	}}
}

// goalOf is the goal a thread is in, or nil. Never change it.
func (e *Engine) goalOf(thread string) *core.Goal {
	e.mu.Lock()
	defer e.mu.Unlock()
	return core.GoalOf(e.goals, thread)
}

// Goals are the goals as clients see them, oldest first: the open ones and
// those finished within goalKeep.
func (e *Engine) Goals() []core.GoalView {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.goalViewsLocked(e.Now())
}

func (e *Engine) goalViewsLocked(now time.Time) []core.GoalView {
	env := e.goalEnvLocked(now)
	out := []core.GoalView{}
	for _, g := range e.goals {
		if g.FinishedAt == nil || now.Sub(*g.FinishedAt) < goalKeep {
			out = append(out, core.ViewGoal(g, env))
		}
	}
	slices.SortFunc(out, func(a, b core.GoalView) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// applyGoal is the path of a goal kind: reduce, store with the receipt, send
// the goals, then tell the threads. Call it without e.mu.
func (e *Engine) applyGoal(in core.Input) api.Reply {
	var cleanupID string
	var cleanupDirs []string
	if in.Kind == core.KindGoalFinish || in.Kind == core.KindGoalDelete {
		cleanupID = core.MapArgs(in).Str("id")
		if cleanupID != "" {
			cleanupDirs = e.workspaceRepoDirs(cleanupID)
		}
	}
	reply, follow := e.storeGoal(in)
	if !reply.OK {
		return reply
	}
	e.sendGoals()
	for _, f := range follow {
		if _, err := e.Apply(f); err != nil {
			log.Printf("thread %s: %s: %v", f.Thread, f.Kind, err)
		}
	}
	switch in.Kind {
	case core.KindGoalDep, core.KindGoalReopen, core.KindGoalThreads, core.KindGoalFinish, core.KindGoalDelete, core.KindGoalCreate, core.KindGoalJoin:
		syncWorkspaceProjections(e, "")
	}
	if cleanupID != "" {
		e.cleanupWorkspaceTry(cleanupID, cleanupDirs)
	}
	return reply
}

func (e *Engine) storeGoal(in core.Input) (api.Reply, []core.Input) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if in.CmdID != "" {
		if r, done := e.replay(in.CmdID); done {
			return r, nil
		}
	}
	now := e.Now()
	wrote, res, err := core.ReduceGoal(e.goals, e.goalEnvLocked(now), &core.Goal{ID: core.NewGoalID()}, in, now)
	if err != nil {
		return rejected(err), nil
	}
	reply := api.Reply{OK: true, Status: 200, Result: res.Reply}
	about := ""
	if m, ok := res.Reply.(map[string]any); ok {
		about, _ = m["id"].(string)
	}
	if _, err := e.st.Write(func(tx *store.Tx) error {
		for id, g := range wrote {
			if g == nil {
				if err := tx.DeleteGoal(id); err != nil {
					return err
				}
			} else if err := tx.PutGoal(g); err != nil {
				return err
			}
		}
		for _, ev := range res.Events {
			if err := tx.Append(about, ev.Type, ev.Data, now); err != nil {
				return err
			}
		}
		if in.CmdID == "" {
			return nil
		}
		return tx.PutReceipt(in.CmdID, reply, now)
	}); err != nil {
		return api.Reply{Error: err.Error(), Status: 500}, nil
	}
	next := maps.Clone(e.goals)
	for id, g := range wrote {
		if g == nil {
			delete(next, id)
		} else {
			next[id] = g
		}
	}
	e.goals = next
	return reply, res.Follow
}

// goalForNew puts a thread that is about to start in its workspace/goal: a new
// one the owner asked for (goal: true or {title, projects?, stackId?}), or the
// one goalId names, at point (or asLead: true). undo takes it back when the
// start fails. Post-commit notices to Lead/members run in afterGoalJoin.
func (e *Engine) goalForNew(thread string, a core.Args) (undo func(), r api.Reply) {
	none := func() {}
	host := core.Observer(core.ObsHost)
	if id := a.Str("goalId"); id != "" {
		asLead, _ := a["asLead"].(bool)
		j := core.GoalJoinArgs{Goal: id, Thread: thread, Point: a.Str("point"), AsLead: asLead}
		r := e.applyGoal(core.Input{Source: host, Kind: core.KindGoalJoin, Args: j})
		j.Undo = true
		return func() { e.applyGoal(core.Input{Source: host, Kind: core.KindGoalJoin, Args: j}) }, r
	}
	m, _ := a["goal"].(map[string]any)
	if m == nil && a["goal"] != true {
		return none, api.Reply{OK: true}
	}
	title, _ := m["title"].(string)
	if title == "" {
		title = a.Str("title")
	}
	if title == "" {
		title = a.Str("text")
	}
	var projects []string
	var stackID string
	if m != nil {
		projects = strSliceArg(m["projects"])
		stackID, _ = m["stackId"].(string)
	}
	if len(projects) == 0 {
		projects = strSliceArg(a["projects"])
	}
	if stackID == "" {
		stackID = a.Str("stackId")
	}
	r = e.applyGoal(core.Input{Source: host, Kind: core.KindGoalStart, Args: core.GoalStartArgs{Lead: thread, Title: title, Projects: projects, StackID: stackID}})
	if !r.OK {
		return none, r
	}
	id := r.Result.(map[string]any)["id"]
	return func() {
		e.applyGoal(core.Input{Source: core.FromOwner, Kind: core.KindGoalDelete, Args: core.Args{"id": id}})
	}, r
}

func strSliceArg(v any) []string {
	var out []string
	switch xs := v.(type) {
	case []string:
		for _, s := range xs {
			if s != "" {
				out = append(out, s)
			}
		}
	case []any:
		for _, x := range xs {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// seedLeadFirstMessage seeds a mid-flight Lead's initial message with the live
// Workspace Manifest before thread.create reduces (decision 0054).
func seedLeadFirstMessage(e *Engine, goalID, threadID string, args core.Args) {
	manifest, ok := e.GoalText(threadID, goalID)
	if !ok || manifest == "" {
		return
	}
	orig := strings.TrimSpace(args.Str("text"))
	if orig == "" {
		return
	}
	if args.Str("title") == "" {
		args["title"] = core.PlaceholderTitle(orig)
	}
	args["text"] = orig + "\n\n" + manifest
}

// afterGoalJoin emits post-commit workspace.told notices after thread.create
// commits (never inside KindGoalJoin before Undo). initiator is ByOwner for an
// owner-created thread or the parent thread ID for thread_new: Lead is notified
// ONLY when initiator != g.Lead, coalesced under "workspace:members",
// non-waking if Lead is busy. When a Lead starts mid-flight (asLead), existing
// member threads receive a non-waking notice (and an empty-start Lead receives
// the live Workspace Manifest).
func afterGoalJoin(e *Engine, goalID, threadID string, asLead bool, initiator string, emptyText bool) {
	if goalID == "" {
		return
	}
	e.mu.Lock()
	g := e.goals[goalID]
	if g == nil || g.FinishedAt != nil {
		e.mu.Unlock()
		return
	}
	title := threadID
	if t := e.threads[threadID]; t != nil && t.Title != "" {
		title = t.Title
	}
	var notices []core.Input
	host := core.Observer(core.ObsHost)
	if asLead {
		if emptyText {
			manifest := core.WorkspaceText(g, threadID, e.goalEnvLocked(e.Now()))
			notices = append(notices, core.Input{
				Source: host,
				Kind:   core.KindGoalTold,
				Thread: threadID,
				Args:   core.GoalToldArgs{What: manifest, Wake: false, Key: "workspace:manifest"},
			})
		}
		for _, mid := range g.Threads {
			if mid == threadID {
				continue
			}
			notices = append(notices, core.Input{
				Source: host,
				Kind:   core.KindGoalTold,
				Thread: mid,
				Args: core.GoalToldArgs{
					What: fmt.Sprintf("The owner started %s (%q) as the lead of the workspace %q.", threadID, title, g.Title),
					Wake: false,
					Key:  "workspace:members",
				},
			})
		}
	} else if g.Lead != "" && initiator != g.Lead && threadID != g.Lead {
		lead := e.threads[g.Lead]
		busy := lead != nil && (lead.Running || lead.RunningTasks() > 0)
		what := fmt.Sprintf("The owner added thread %s (%q) to the workspace %q. workspace {} reads the workspace.", threadID, title, g.Title)
		if initiator != "" && initiator != core.ByOwner {
			what = fmt.Sprintf("Thread %s added thread %s (%q) to the workspace %q. workspace {} reads the workspace.", initiator, threadID, title, g.Title)
		}
		notices = append(notices, core.Input{
			Source: host,
			Kind:   core.KindGoalTold,
			Thread: g.Lead,
			Args:   core.GoalToldArgs{What: what, Wake: !busy, Key: "workspace:members"},
		})
	}
	e.mu.Unlock()
	for _, n := range notices {
		if _, err := e.Apply(n); err != nil {
			log.Printf("thread %s: %s: %v", n.Thread, n.Kind, err)
		}
	}
}

// goalsMoved sends the goals again when something a goal reads moved, writes
// down the changes it saw land and the Run cards whose proof state moved, and
// projects aggregate transitive CondAfter and DepLanded facts onto member
// threads. thread is the one that moved; "" is the clock, which looks at them
// all. Call it without e.mu.
func (e *Engine) goalsMoved(thread string) {
	e.mu.Lock()
	var land []core.GoalLandedArgs
	var unlinked []core.GoalUnlinkedArgs
	hit := thread == "" && len(e.goals) > 0
	now := e.Now()
	env := e.goalEnvLocked(now)
	for id, g := range e.goals {
		if g.FinishedAt != nil || thread != "" && !slices.Contains(g.Threads, thread) {
			continue
		}
		hit = true
		l := core.GoalLandings(g, env, now)
		rs := core.GoalRunUpdates(g, env, now)
		if l != nil || rs != nil {
			land = append(land, core.GoalLandedArgs{Goal: id, Landed: l, Runs: rs})
		}
		if ps := core.GoalUnlinked(g, env); ps != nil {
			unlinked = append(unlinked, core.GoalUnlinkedArgs{Goal: id, Points: ps})
		}
	}
	e.mu.Unlock()
	syncWorkspaceProjections(e, thread)
	if !hit {
		return
	}
	for _, l := range land {
		if r, _ := e.storeGoal(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindGoalLanded, Args: l}); !r.OK {
			log.Printf("goal %s: landed: %s", l.Goal, r.Error)
		}
	}
	for _, u := range unlinked {
		if r := e.applyGoal(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindGoalUnlinked, Args: u}); !r.OK {
			log.Printf("goal %s: unlinked: %s", u.Goal, r.Error)
		}
	}
	e.sendGoals()
}

// syncWorkspaceProjections projects aggregate transitive CondAfter and observed
// DepLanded facts onto member threads, and clears any orphaned observed
// CondAfter so no change is ever stranded unmergeable (decision 0054).
func syncWorkspaceProjections(e *Engine, thread string) {
	e.mu.Lock()
	now := e.Now()
	env := e.goalEnvLocked(now)
	var updates []core.Input
	activeFrom := map[core.ChangeRef]bool{}
	for _, g := range e.goals {
		if g.FinishedAt != nil {
			continue
		}
		for _, d := range g.Deps {
			activeFrom[d.From] = true
		}
		if thread != "" && !slices.Contains(g.Threads, thread) {
			continue
		}
		updates = append(updates, core.GoalAfterUpdates(g, env)...)
		updates = append(updates, core.GoalDepLandings(g, env, now)...)
	}
	// Clear any orphaned observed CondAfter on live threads whose change is no
	// longer a From in any open workspace's Deps.
	checkOrphan := func(t *core.Thread) {
		if t == nil {
			return
		}
		for i := range t.Changes {
			c := &t.Changes[i]
			if activeFrom[core.ChangeRef{Thread: t.ID, Change: c.ID}] {
				continue
			}
			for _, k := range c.Conditions {
				if k.Type == core.CondAfter && k.Source == core.ByObserved {
					updates = append(updates, core.Input{
						Source: core.Observer(core.ObsHost),
						Kind:   core.KindAfterObserved,
						Thread: t.ID,
						Args:   core.AfterObservedArgs{Change: c.ID, Clear: true},
					})
					break
				}
			}
		}
	}
	if thread != "" {
		checkOrphan(e.threads[thread])
	} else {
		for _, t := range e.threads {
			checkOrphan(t)
		}
	}
	e.mu.Unlock()
	for _, in := range updates {
		if _, err := e.Apply(in); err != nil {
			log.Printf("thread %s: %s: %v", in.Thread, in.Kind, err)
		}
	}
}

// resolveWorkspaceChange resolves a cross-thread or local change reference
// (<thread>/<change>, <owner/repo>#<N>, PR URL, <project>:<branch>, or a unique
// change id/key/branch) inside self's open workspace into a canonical ChangeRef.
// When allowMissing is true (for dep removal), a syntactically valid
// <thread>/<change> ref is returned even if the change is already gone.
func resolveWorkspaceChange(e *Engine, self, rawRef string, allowMissing bool) (core.ChangeRef, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	g := core.GoalOf(e.goals, self)
	if g == nil {
		return core.ChangeRef{}, errors.New("this thread is not in an open workspace")
	}
	env := e.goalEnvLocked(e.Now())
	ref, _, _, err := resolveWorkspaceChangeLocked(e, g, env, self, rawRef, allowMissing)
	return ref, err
}

// hasDepLandedWhen reports whether w contains any WhenDepLanded node.
func hasDepLandedWhen(w *core.When) bool {
	if w == nil {
		return false
	}
	if w.Kind == core.WhenDepLanded {
		return true
	}
	for i := range w.All {
		if hasDepLandedWhen(&w.All[i]) {
			return true
		}
	}
	for i := range w.Any {
		if hasDepLandedWhen(&w.Any[i]) {
			return true
		}
	}
	return hasDepLandedWhen(w.Not)
}

// resolveDepWhen resolves every WhenDepLanded node inside w against th's open
// workspace, rewriting w.Change to canonical "<thread>/<change>", and returns
// any upstream landing facts that have already observed-landed (squash-merge
// SHA ready) so the caller never misses an already-landed upstream.
func resolveDepWhen(e *Engine, th string, w *core.When) ([]core.DepLandedFact, error) {
	if !hasDepLandedWhen(w) {
		return nil, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	g := core.GoalOf(e.goals, th)
	if g == nil {
		return nil, errors.New("changeLanded requires this thread to be in an open workspace")
	}
	now := e.Now()
	env := e.goalEnvLocked(now)
	var already []core.DepLandedFact
	seen := map[string]bool{}
	var walk func(node *core.When) error
	walk = func(node *core.When) error {
		for i := range node.All {
			if err := walk(&node.All[i]); err != nil {
				return err
			}
		}
		for i := range node.Any {
			if err := walk(&node.Any[i]); err != nil {
				return err
			}
		}
		if node.Not != nil {
			if err := walk(node.Not); err != nil {
				return err
			}
		}
		if node.Kind != core.WhenDepLanded {
			return nil
		}
		ref, upTh, upC, err := resolveWorkspaceChangeLocked(e, g, env, th, node.Change, false)
		if err != nil {
			return err
		}
		node.Change = ref.String()
		if !seen[node.Change] {
			if fact, ok := core.ChangeLandedFact(ref.Thread, upTh.T, upC, e.projects, now); ok {
				seen[node.Change] = true
				already = append(already, fact)
			}
		}
		return nil
	}
	if err := walk(w); err != nil {
		return nil, err
	}
	return already, nil
}

// resolveWorkspaceChangeLocked resolves rawRef inside workspace g into a
// canonical ChangeRef. Must be called with e.mu held.
func resolveWorkspaceChangeLocked(e *Engine, g *core.Goal, env core.GoalEnv, selfThread, rawRef string, allowMissing bool) (core.ChangeRef, *core.GoalThread, *core.Change, error) {
	ref := strings.TrimSpace(rawRef)
	if ref == "" {
		return core.ChangeRef{}, nil, nil, errors.New("change reference is required")
	}
	// 1. Canonical <thread>/<change> when the prefix names a workspace member (or allowMissing).
	if thID, chRef, ok := strings.Cut(ref, "/"); ok && thID != "" && chRef != "" && slices.Contains(g.Threads, thID) {
		th := env.Look(thID)
		if th != nil {
			if c := core.FindChange(th.T, chRef); c != nil {
				return core.ChangeRef{Thread: thID, Change: c.ID}, th, c, nil
			}
			for i := range th.T.Changes {
				if th.T.Changes[i].Branch == chRef {
					c := &th.T.Changes[i]
					return core.ChangeRef{Thread: thID, Change: c.ID}, th, c, nil
				}
			}
		}
		if allowMissing {
			return core.ChangeRef{Thread: thID, Change: chRef}, th, nil, nil
		}
		return core.ChangeRef{}, nil, nil, fmt.Errorf("thread %s has no change %q", thID, chRef)
	}
	if allowMissing {
		if thID, chRef, ok := strings.Cut(ref, "/"); ok && strings.HasPrefix(thID, "t_") && chRef != "" {
			return core.ChangeRef{Thread: thID, Change: chRef}, nil, nil, nil
		}
	}

	type hit struct {
		ref core.ChangeRef
		th  *core.GoalThread
		c   *core.Change
	}
	unique := func(hits []hit) (core.ChangeRef, *core.GoalThread, *core.Change, error) {
		switch len(hits) {
		case 1:
			return hits[0].ref, hits[0].th, hits[0].c, nil
		case 0:
			return core.ChangeRef{}, nil, nil, fmt.Errorf("no change %q in workspace %q", ref, g.Title)
		default:
			return core.ChangeRef{}, nil, nil, fmt.Errorf("change %q matches %d changes in workspace %q; qualify as <thread>/<change> or <project>:<branch>", ref, len(hits), g.Title)
		}
	}

	// 2. Canonical PR URL or <owner/repo>#<N>.
	if u, ok := core.CanonicalPR(ref); ok {
		var hits []hit
		for _, mid := range g.Threads {
			th := env.Look(mid)
			if th == nil {
				continue
			}
			if c := core.FindChange(th.T, u); c != nil {
				hits = append(hits, hit{core.ChangeRef{Thread: mid, Change: c.ID}, th, c})
			}
		}
		return unique(hits)
	}
	if strings.Contains(ref, "/") && strings.Contains(ref, "#") {
		var hits []hit
		for _, mid := range g.Threads {
			th := env.Look(mid)
			if th == nil {
				continue
			}
			if c := core.FindChange(th.T, ref); c != nil {
				hits = append(hits, hit{core.ChangeRef{Thread: mid, Change: c.ID}, th, c})
			}
		}
		if len(hits) > 0 {
			return unique(hits)
		}
	}

	// 3. <project>:<branch> (matching project ID, project Name, or folder base name).
	if projRef, branch, ok := strings.Cut(ref, ":"); ok && projRef != "" && branch != "" && !strings.Contains(projRef, "/") {
		wantPID := ""
		for pid, p := range e.projects {
			if pid == projRef || strings.EqualFold(p.Name, projRef) || (p.Folder != "" && strings.EqualFold(filepath.Base(filepath.Clean(p.Folder)), projRef)) {
				wantPID = pid
				break
			}
		}
		var hits []hit
		for _, mid := range g.Threads {
			th := env.Look(mid)
			if th == nil {
				continue
			}
			for i := range th.T.Changes {
				c := &th.T.Changes[i]
				if c.Key == ref {
					hits = append(hits, hit{core.ChangeRef{Thread: mid, Change: c.ID}, th, c})
					continue
				}
				if c.Branch != branch {
					continue
				}
				cPID := ""
				if c.Workspace != nil && c.Workspace.Path != "" {
					cPID = core.MatchFolder(e.projects, c.Workspace.Path)
				}
				if cPID == "" {
					cPID = th.T.ProjectID
				}
				matched := (wantPID != "" && cPID == wantPID)
				if !matched && cPID != "" && e.projects[cPID] != nil {
					p := e.projects[cPID]
					matched = strings.EqualFold(p.Name, projRef) || (p.Folder != "" && strings.EqualFold(filepath.Base(filepath.Clean(p.Folder)), projRef))
				}
				if !matched && c.Workspace != nil && c.Workspace.Path != "" {
					matched = strings.EqualFold(filepath.Base(repoRoot(c.Workspace.Path)), projRef)
				}
				if matched {
					hits = append(hits, hit{core.ChangeRef{Thread: mid, Change: c.ID}, th, c})
				}
			}
		}
		if len(hits) > 0 {
			return unique(hits)
		}
	}

	// 4. Same-thread lookup first, then unique lookup across all workspace threads.
	if selfThread != "" && slices.Contains(g.Threads, selfThread) {
		if th := env.Look(selfThread); th != nil {
			if c := core.FindChange(th.T, ref); c != nil {
				return core.ChangeRef{Thread: selfThread, Change: c.ID}, th, c, nil
			}
		}
	}
	var hits []hit
	for _, mid := range g.Threads {
		th := env.Look(mid)
		if th == nil {
			continue
		}
		if c := core.FindChange(th.T, ref); c != nil {
			hits = append(hits, hit{core.ChangeRef{Thread: mid, Change: c.ID}, th, c})
			continue
		}
		for i := range th.T.Changes {
			if th.T.Changes[i].Branch == ref {
				c := &th.T.Changes[i]
				hits = append(hits, hit{core.ChangeRef{Thread: mid, Change: c.ID}, th, c})
			}
		}
	}
	return unique(hits)
}

// sendGoals sends the goals when they differ from the last frame.
func (e *Engine) sendGoals() {
	if e.Hub == nil {
		return
	}
	e.goalSend.Lock()
	defer e.goalSend.Unlock()
	gs := e.Goals()
	b, err := json.Marshal(gs)
	if err != nil || string(b) == e.goalSent {
		return
	}
	e.goalSent = string(b)
	e.Hub.Send(stream.FrameGoals, map[string]any{"goals": gs})
}

// GoalOf is the id and title of the goal thread self is in (goal).
func (e *Engine) GoalOf(self string) (id, title string, ok bool) {
	g := e.goalOf(self)
	if g == nil {
		return "", "", false
	}
	return g.ID, g.Title, true
}

// ApplyGoal applies an agent's change of kind to its goal id (goal).
func (e *Engine) ApplyGoal(self, id, kind string, args core.Args) error {
	args["id"] = id
	if r := e.applyGoal(core.Input{Source: core.FromAgent, From: self, Kind: kind, Args: args}); !r.OK {
		return errors.New(r.Error)
	}
	return nil
}

// GoalText is the goal id as thread self reads it (goal), false when it is
// gone.
func (e *Engine) GoalText(self, id string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cur := e.goals[id]
	if cur == nil {
		return "", false
	}
	return core.GoalText(cur, self, e.goalEnvLocked(e.Now())), true
}
