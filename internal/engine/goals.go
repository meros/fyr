package engine

import (
	"encoding/json"
	"errors"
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

// Goals (V0.goals-record, SPEC 3.19). The record and every rule are in core
// (goal.go, goalview.go); this is their store, their frame and the agent's
// one tool.

// goalKeep is how long a finished goal stays in the state.
const goalKeep = 30 * 24 * time.Hour

// loadGoals reads the goals. A member that is not in the store (its start
// failed after the goal was written) is left out, and a goal with none is
// dropped. Call it with e.mu held, after the threads are loaded.
func (e *Engine) loadGoals() error {
	gs, err := e.st.Goals()
	if err != nil {
		return err
	}
	for _, g := range gs {
		g.Threads = slices.DeleteFunc(g.Threads, func(id string) bool { return !e.known(id) })
		if len(g.Threads) == 0 {
			continue
		}
		if !slices.Contains(g.Threads, g.Lead) {
			g.Lead = g.Threads[0]
		}
		e.goals[g.ID] = g
	}
	return nil
}

// goalEnvLocked is what the goals read of the host at now. Call it, and what
// it returns, with e.mu held.
func (e *Engine) goalEnvLocked(now time.Time) core.GoalEnv {
	return core.GoalEnv{On: e.autoMergeOn, Look: func(id string) *core.GoalThread {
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

// goalForNew puts a thread that is about to start in its goal: a new one the
// owner asked for (goal: true or {title}), or the one goalId names, at
// point. undo takes it back when the start fails.
func (e *Engine) goalForNew(thread string, a core.Args) (undo func(), r api.Reply) {
	none := func() {}
	host := core.Observer(core.ObsHost)
	if id := a.Str("goalId"); id != "" {
		j := core.GoalJoinArgs{Goal: id, Thread: thread, Point: a.Str("point")}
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
	r = e.applyGoal(core.Input{Source: host, Kind: core.KindGoalStart, Args: core.GoalStartArgs{Lead: thread, Title: title}})
	if !r.OK {
		return none, r
	}
	id := r.Result.(map[string]any)["id"]
	return func() {
		e.applyGoal(core.Input{Source: core.FromOwner, Kind: core.KindGoalDelete, Args: core.Args{"id": id}})
	}, r
}

// goalsMoved sends the goals again when something a goal reads moved, and
// writes down the changes it saw land. thread is the one that moved; "" is
// the clock, which looks at them all. Call it without e.mu.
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
		if l := core.GoalLandings(g, env, now); l != nil {
			land = append(land, core.GoalLandedArgs{Goal: id, Landed: l})
		}
		if ps := core.GoalUnlinked(g, env); ps != nil { // V0.goal-closable-points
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
