package engine

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/stream"
)

// Owner-only Stacks and HostLiveSlot storage & wire frames (decision 0054).
// All stack mutations are strictly ownerOnly (core.RecStack) and never exposed
// through any agent MCP tool.

// WorkspaceStacks is the self-contained component embedded on Engine that owns
// Stacks, HostLiveSlot, ephemeral _try-* assembly/execution, selective
// workspace.ship, and workspace/stack SSE frame deduplication.
type WorkspaceStacks struct {
	e *Engine

	goalSend sync.Mutex
	goalSent string

	stacks    map[string]*core.Stack
	stackSend sync.Mutex
	stackSent string

	liveSlots map[string]*core.HostLiveSlot
	slotSend  sync.Mutex
	slotSent  string

	tryRuns   map[string]*core.WorkspaceTryRun
	tryActive map[string][]string

	// TryScriptRunner runs workspace.try / workspace.rollback with explicit
	// FYR_WS_* env vars; nil runs with runScriptLiveEnv.
	TryScriptRunner TryScriptRunner
	// TryCacheRoot overrides the base directory for FYR_WS_CACHE_DIR (tests).
	TryCacheRoot string
}

func newWorkspaceStacks(e *Engine) *WorkspaceStacks {
	return &WorkspaceStacks{
		e:         e,
		stacks:    map[string]*core.Stack{},
		liveSlots: map[string]*core.HostLiveSlot{},
		tryRuns:   map[string]*core.WorkspaceTryRun{},
		tryActive: map[string][]string{},
	}
}

// loadStacks reads persisted stacks and prunes unknown project IDs. Call with
// e.mu held, after projects are loaded and before loadGoals.
func (w *WorkspaceStacks) loadStacks() error {
	e := w.e
	ss, err := e.st.Stacks()
	if err != nil {
		return err
	}
	for _, s := range ss {
		if len(s.Projects) > 0 {
			s.Projects = slices.DeleteFunc(s.Projects, func(sp core.StackProject) bool {
				return e.projects[sp.ProjectID] == nil
			})
			if s.Projects == nil {
				s.Projects = []core.StackProject{}
			}
		}
		w.stacks[s.ID] = s
	}
	return nil
}

// loadLiveSlots reads persisted HostLiveSlot records, discarding any whose
// stack no longer exists. Call with e.mu held, after loadStacks.
func (w *WorkspaceStacks) loadLiveSlots() error {
	ls, err := w.e.st.LiveSlots()
	if err != nil {
		return err
	}
	for _, slot := range ls {
		if w.stacks[slot.StackID] == nil {
			continue
		}
		w.liveSlots[slot.StackID] = slot
	}
	return nil
}

// Stacks returns all stacks on this host, sorted by Name then ID.
func (w *WorkspaceStacks) Stacks() []core.Stack {
	e := w.e
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]core.Stack, 0, len(w.stacks))
	for _, s := range w.stacks {
		out = append(out, *core.CloneStack(s))
	}
	slices.SortFunc(out, func(a, b core.Stack) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// LiveSlots returns all active HostLiveSlots on this host, sorted by StackID.
func (w *WorkspaceStacks) LiveSlots() []core.HostLiveSlot {
	e := w.e
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]core.HostLiveSlot, 0, len(w.liveSlots))
	for _, slot := range w.liveSlots {
		out = append(out, *core.CloneLiveSlot(slot))
	}
	slices.SortFunc(out, func(a, b core.HostLiveSlot) int {
		return strings.Compare(a.StackID, b.StackID)
	})
	return out
}

// applyStack applies one owner-only stack command, persists atomically, and
// broadcasts stacks (plus liveSlots and goals if a deleted stack affected them).
func (w *WorkspaceStacks) applyStack(in core.Input) api.Reply {
	e := w.e
	e.mu.Lock()
	if in.CmdID != "" {
		if r, done := e.replay(in.CmdID); done {
			e.mu.Unlock()
			return r
		}
	}
	now := e.Now()
	before, after, res, err := core.ReduceStack(w.stacks, core.StackEnv{Projects: e.projects}, &core.Stack{ID: core.NewStackID()}, in, now)
	if err != nil {
		e.mu.Unlock()
		return rejected(err)
	}
	id := ""
	if after != nil {
		id = after.ID
	} else if before != nil {
		id = before.ID
	}
	var prunedGoals map[string]*core.Goal
	dropSlot := false
	if after == nil && before != nil {
		prunedGoals = core.PruneGoalStack(e.goals, before.ID, now)
		dropSlot = w.liveSlots[before.ID] != nil
	}
	reply := api.Reply{OK: true, Status: 200, Result: res.Reply}
	if _, err := e.st.Write(func(tx *store.Tx) error {
		if after != nil {
			if err := tx.PutStack(after); err != nil {
				return err
			}
		} else if before != nil {
			if err := tx.DeleteStack(before.ID); err != nil {
				return err
			}
			if dropSlot {
				if err := tx.DeleteLiveSlot(before.ID); err != nil {
					return err
				}
			}
			for _, g := range prunedGoals {
				if err := tx.PutGoal(g); err != nil {
					return err
				}
			}
		}
		for _, ev := range res.Events {
			if err := tx.Append(id, ev.Type, ev.Data, now); err != nil {
				return err
			}
		}
		if in.CmdID == "" {
			return nil
		}
		return tx.PutReceipt(in.CmdID, reply, now)
	}); err != nil {
		e.mu.Unlock()
		return api.Reply{Error: err.Error(), Status: 500}
	}
	nextStacks := maps.Clone(w.stacks)
	if after != nil {
		nextStacks[after.ID] = after
	} else if before != nil {
		delete(nextStacks, before.ID)
	}
	w.stacks = nextStacks
	if dropSlot {
		nextSlots := maps.Clone(w.liveSlots)
		delete(nextSlots, before.ID)
		w.liveSlots = nextSlots
	}
	if len(prunedGoals) > 0 {
		nextGoals := maps.Clone(e.goals)
		maps.Copy(nextGoals, prunedGoals)
		e.goals = nextGoals
	}
	e.mu.Unlock()

	w.sendStacks()
	if dropSlot {
		w.sendLiveSlots()
	}
	if len(prunedGoals) > 0 || dropSlot {
		e.sendGoals()
	}
	return reply
}

// sendStacks broadcasts FrameStacks when the list differs from the last frame.
func (w *WorkspaceStacks) sendStacks() {
	e := w.e
	if e.Hub == nil {
		return
	}
	w.stackSend.Lock()
	defer w.stackSend.Unlock()
	ss := w.Stacks()
	b, err := json.Marshal(ss)
	if err != nil || string(b) == w.stackSent {
		return
	}
	w.stackSent = string(b)
	e.Hub.Send(stream.FrameStacks, map[string]any{"stacks": ss})
}

// sendLiveSlots broadcasts FrameLiveSlots when the list differs from the last frame.
func (w *WorkspaceStacks) sendLiveSlots() {
	e := w.e
	if e.Hub == nil {
		return
	}
	w.slotSend.Lock()
	defer w.slotSend.Unlock()
	ls := w.LiveSlots()
	b, err := json.Marshal(ls)
	if err != nil || string(b) == w.slotSent {
		return
	}
	w.slotSent = string(b)
	e.Hub.Send(stream.FrameLiveSlots, map[string]any{"liveSlots": ls})
}

func (w *WorkspaceStacks) workspaceRepoDirs(wsID string) []string {
	e := w.e
	e.mu.Lock()
	defer e.mu.Unlock()
	g := e.goals[wsID]
	if g == nil {
		return nil
	}
	var dirs []string
	add := func(pid string) {
		if p := e.projects[pid]; p != nil && p.Folder != "" && !slices.Contains(dirs, p.Folder) {
			dirs = append(dirs, p.Folder)
		}
	}
	for _, pid := range g.Projects {
		add(pid)
	}
	if g.StackID != "" {
		if st := w.stacks[g.StackID]; st != nil {
			for _, sp := range st.Projects {
				add(sp.ProjectID)
			}
		}
	}
	return dirs
}
