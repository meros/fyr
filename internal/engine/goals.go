package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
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
		if len(g.Threads) == 0 && g.FinishedAt != nil {
			continue
		}
		// Never auto-promote Threads[0] to Lead.
		if g.Lead != "" && !slices.Contains(g.Threads, g.Lead) {
			g.Lead = ""
		}
		e.goals[g.ID] = g
	}
	return nil
}

// goalEnvLocked is what the goals read of the host at now. Call it, and what
// it returns, with e.mu held.
func (e *Engine) goalEnvLocked(now time.Time) core.GoalEnv {
	return core.GoalEnv{On: e.autoMergeOn, Projects: e.projects, Look: func(id string) *core.GoalThread {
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

// goalsMoved sends the goals again when something a goal reads moved, and
// writes down the changes it saw land and the Run cards whose proof state
// moved. thread is the one that moved; "" is the clock, which looks at them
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
