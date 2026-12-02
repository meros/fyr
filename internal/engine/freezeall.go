package engine

import (
	"log"
	"maps"
	"slices"
	"time"

	"github.com/meros/fyr/internal/stream"
)

// V0.freeze-all: the owner freezes all work on this host with one press and
// thaws it with another. While it holds:
//   - every thread's processes are frozen, the agent CLIs with their jobs
//     (FreezeAllDeps.Procs: the cgroup freezer, or SIGSTOP without cgroups);
//   - no message, notice or wake-up reaches an agent and no agent process
//     starts: the agents' manager keeps them for the thaw (Agents, AllHold);
//   - the merge train starts no train, auto-merge and auto-deploy approve
//     nothing, the self-update installs nothing, and the quiet check wakes
//     no agent.
// The setting outlives a restart: fyrd freezes again at its start.
// "freeze" alone is the memory guard's own (freezeguard.go); this is the
// owner's freeze of all work.

// freezeAllKey is the host kv key: the RFC 3339 time the freeze began, or
// empty when none holds.
const freezeAllKey = "freezeAll"

// FreezeAllState is the host's freeze in GET /api/state (`freeze`), the
// stream frame `freeze` and the reply of host.freezeAll.
type FreezeAllState struct {
	On    bool       `json:"on"`
	Since *time.Time `json:"since,omitempty"`
}

// AllHold is the agents' side of the freeze (*agent.Manager).
type AllHold interface {
	Freeze()
	Thaw()
}

// FreezeAllDeps are the host's job control for the freeze. Optional: without
// Procs the agents still hold every message, and the processes run on.
type FreezeAllDeps struct {
	Procs interface {
		FreezeAll() int
		ThawAll() int
	}
}

// loadFreezeAll reads the setting. Call it with e.mu held.
func (e *Engine) loadFreezeAll() {
	raw, _ := e.st.GetKV(freezeAllKey)
	if raw == "" {
		return
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		at = e.Now()
	}
	e.frozenAllSince = &at
}

// FreezeAll is the setting.
func (e *Engine) FreezeAll() FreezeAllState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.freezeAllLocked()
}

func (e *Engine) freezeAllLocked() FreezeAllState {
	if e.frozenAllSince == nil {
		return FreezeAllState{}
	}
	at := *e.frozenAllSince
	return FreezeAllState{On: true, Since: &at}
}

// allFrozen says whether the owner's freeze holds.
func (e *Engine) allFrozen() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.frozenAllSince != nil
}

// AllFrozen says whether the owner's freeze holds (the deploy watcher's gate).
func (e *Engine) AllFrozen() bool { return e.allFrozen() }

// setFreezeAll stores the owner's setting and freezes or thaws the host.
func (e *Engine) setFreezeAll(on bool) error {
	e.mu.Lock()
	was := e.frozenAllSince != nil
	e.mu.Unlock()
	if on == was {
		return nil
	}
	v := ""
	var since *time.Time
	if on {
		at := e.Now().UTC().Truncate(time.Second)
		since, v = &at, at.Format(time.RFC3339)
	}
	if err := e.st.SetKV(freezeAllKey, v); err != nil {
		return err
	}
	e.mu.Lock()
	e.frozenAllSince = since
	e.mu.Unlock()
	if on {
		e.applyFreeze()
		log.Printf("freeze-all: the owner froze all work on this host")
	} else {
		e.applyThaw()
		log.Printf("freeze-all: the owner thawed all work on this host")
	}
	e.publishFreezeAll()
	return nil
}

// ResumeFreezeAll freezes the host again at a start when the owner's freeze
// held at the last stop. Call it once the agents and the job control are
// wired.
func (e *Engine) ResumeFreezeAll() {
	if e.allFrozen() {
		log.Printf("freeze-all: all work stays frozen, as the owner left it")
		e.applyFreeze()
	}
}

// applyFreeze stops the agents' deliveries first, so no new turn starts
// while the processes freeze.
func (e *Engine) applyFreeze() {
	if h, ok := e.Agents.(AllHold); ok {
		h.Freeze()
	}
	if e.FreezeAllDeps.Procs != nil {
		e.FreezeAllDeps.Procs.FreezeAll()
	}
}

// applyThaw lets the processes run, then delivers what waited, then lets
// auto-merge and auto-deploy look at the asks that waited.
func (e *Engine) applyThaw() {
	if e.FreezeAllDeps.Procs != nil {
		e.FreezeAllDeps.Procs.ThawAll()
	}
	if h, ok := e.Agents.(AllHold); ok {
		h.Thaw()
	}
	go func() {
		e.mu.Lock()
		ids := slices.Sorted(maps.Keys(e.threads))
		e.mu.Unlock()
		for _, id := range ids {
			e.autoApprove(id)
		}
		e.AutoDeploySweep()
	}()
}

// refreezeAll freezes, on the tick, what started since the freeze (a Run
// card's process, a cgroup made after it).
func (e *Engine) refreezeAll() {
	if e.FreezeAllDeps.Procs != nil && e.allFrozen() {
		e.FreezeAllDeps.Procs.FreezeAll()
	}
}

func (e *Engine) publishFreezeAll() {
	if e.Hub != nil {
		e.Hub.Send(stream.FrameFreeze, e.FreezeAll())
	}
}
