package engine

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

const (
	rerunKillsKey = "engine.rerunKills"
	rerunWaitKey  = "engine.rerunWait"
)

func (e *Engine) loadRerunKillsLocked(now time.Time) {
	if e.st == nil {
		return
	}
	raw, _ := e.st.GetKV(rerunKillsKey)
	if raw == "" {
		return
	}
	var m map[string][]time.Time
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for entry, ks := range m {
		if ks = guard.Recent(ks, now); len(ks) > 0 {
			if e.load.gs.RerunKills == nil {
				e.load.gs.RerunKills = map[string][]time.Time{}
			}
			e.load.gs.RerunKills[entry] = ks
		}
	}
}

// loadRerunWaitLocked reads the threads whose killed job still waits for its
// rerun (V0.persist-rerun-state), dropping entries for threads that are gone
// or already asleep.
func (e *Engine) loadRerunWaitLocked() {
	if e.st == nil {
		return
	}
	raw, _ := e.st.GetKV(rerunWaitKey)
	if raw == "" {
		return
	}
	var m map[string]string
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	pruned := false
	for th, entry := range m {
		t := e.threads[th]
		if entry == "" || t == nil || t.Asleep() {
			pruned = true
			continue
		}
		if e.load.rerunWait == nil {
			e.load.rerunWait = map[string]string{}
		}
		e.load.rerunWait[th] = entry
	}
	if pruned {
		e.saveRerunWaitLocked()
	}
}

// saveRerunWaitLocked writes e.load.rerunWait to KV (V0.persist-rerun-state),
// dropping entries for threads that are gone or asleep and deleting the key
// when empty. Call with e.mu held.
func (e *Engine) saveRerunWaitLocked() {
	if e.st == nil {
		return
	}
	for th, entry := range e.load.rerunWait {
		t := e.threads[th]
		if entry == "" || t == nil || t.Asleep() {
			delete(e.load.rerunWait, th)
		}
	}
	if len(e.load.rerunWait) == 0 {
		e.st.SetKV(rerunWaitKey, "")
		return
	}
	if b, err := json.Marshal(e.load.rerunWait); err == nil {
		e.st.SetKV(rerunWaitKey, string(b))
	}
}

// clearRerunWait drops thread's rerunWait entry when the thread completes
// (settles or archives) and updates KV (V0.persist-rerun-state).
func (e *Engine) clearRerunWait(thread string) {
	e.mu.Lock()
	if _, ok := e.load.rerunWait[thread]; ok {
		delete(e.load.rerunWait, thread)
		e.saveRerunWaitLocked()
	}
	e.mu.Unlock()
}

// V0.rerun-classes (decision 0036 (F)): a job of a class the owner marked
// rerunnable is killed instead of frozen (internal/guard decides when; its
// RerunAfter, RerunShort, RerunCap). Its thread is told to run it again, the
// gate holds that rerun until memory is fine and it fits, and its learned
// peak rises.

// RerunDeps are the rerunnable classes' measures and controls. All optional:
// without RerunMatch and JobKill nothing is killed.
type RerunDeps struct {
	// RerunMatch is the owner's entry that a job's heavy class or command
	// matches, "" for none.
	RerunMatch func(class, command string) string
	// RerunWall is the learned wall time (p90) of thread's admitted job's
	// class; false while unknown.
	RerunWall func(thread string) (time.Duration, bool)
	// JobKill kills thread's job (undeclared: its undeclared work) and
	// returns how many processes it killed.
	JobKill func(thread string, undeclared bool) int
	// RerunRaise raises the learned peak of thread's admitted job's class
	// (×1.2), before its admission goes back.
	RerunRaise func(thread string)
	// RerunSet is the owner's add or remove (host.rerunClasses).
	RerunSet func(args map[string]any) error
}

// RerunWaiting says thread's job was killed for a rerun that has not been
// admitted yet; fyrd's gate then names an undeclared command's class by its
// entry, so the rerun is admitted like a heavy job.
func (e *Engine) RerunWaiting(thread string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.load.rerunWait[thread]
	return ok
}

// rerunView is the classes killed in the last hour, for the front.
func (e *Engine) rerunView(now time.Time) []resource.GuardRerun {
	var out []resource.GuardRerun
	for entry, ks := range e.load.gs.RerunKills {
		ks = guard.Recent(ks, now)
		if len(ks) == 0 {
			continue
		}
		r := resource.GuardRerun{Class: entry, Kills: len(ks)}
		if len(ks) >= guard.RerunCap {
			t := ks[len(ks)-guard.RerunCap].Add(guard.RerunCapFor)
			r.CappedUntil = &t
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b resource.GuardRerun) int {
		if a.Class < b.Class {
			return -1
		}
		return 1
	})
	return out
}
