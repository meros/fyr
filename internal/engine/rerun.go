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

func (g *Guard) loadRerunKillsLocked(now time.Time) {
	if g.kv == nil {
		return
	}
	raw, _ := g.kv.GetKV(rerunKillsKey)
	if raw == "" {
		return
	}
	var m map[string][]time.Time
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for entry, ks := range m {
		if ks = guard.Recent(ks, now); len(ks) > 0 {
			if g.gs.RerunKills == nil {
				g.gs.RerunKills = map[string][]time.Time{}
			}
			g.gs.RerunKills[entry] = ks
		}
	}
}

// loadRerunWaitLocked reads the threads whose killed job still waits for its
// rerun (V0.persist-rerun-state), dropping entries for threads that are gone
// or already asleep.
func (g *Guard) loadRerunWaitLocked() {
	if g.kv == nil {
		return
	}
	raw, _ := g.kv.GetKV(rerunWaitKey)
	if raw == "" {
		return
	}
	var m map[string]string
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	pruned := false
	for th, entry := range m {
		t := g.host.threadLocked(th)
		if entry == "" || t == nil || t.Asleep() {
			pruned = true
			continue
		}
		if g.rerunWait == nil {
			g.rerunWait = map[string]string{}
		}
		g.rerunWait[th] = entry
	}
	if pruned {
		g.saveRerunWaitLocked()
	}
}

// saveRerunWaitLocked writes g.rerunWait to KV (V0.persist-rerun-state),
// dropping entries for threads that are gone or asleep and deleting the key
// when empty. Call with g.mu held.
func (g *Guard) saveRerunWaitLocked() {
	if g.kv == nil {
		return
	}
	for th, entry := range g.rerunWait {
		t := g.host.threadLocked(th)
		if entry == "" || t == nil || t.Asleep() {
			delete(g.rerunWait, th)
		}
	}
	if len(g.rerunWait) == 0 {
		g.kv.SetKV(rerunWaitKey, "")
		return
	}
	if b, err := json.Marshal(g.rerunWait); err == nil {
		g.kv.SetKV(rerunWaitKey, string(b))
	}
}

// clearRerunWait drops thread's rerunWait entry when the thread completes
// (settles or archives) and updates KV (V0.persist-rerun-state).
func (g *Guard) clearRerunWait(thread string) {
	g.engineMu.Lock()
	if _, ok := g.rerunWait[thread]; ok {
		delete(g.rerunWait, thread)
		g.saveRerunWaitLocked()
	}
	g.engineMu.Unlock()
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
func (g *Guard) RerunWaiting(thread string) bool {
	g.engineMu.Lock()
	defer g.engineMu.Unlock()
	_, ok := g.rerunWait[thread]
	return ok
}

// rerunView is the classes killed in the last hour, for the front.
func (g *Guard) rerunView(now time.Time) []resource.GuardRerun {
	var out []resource.GuardRerun
	for entry, ks := range g.gs.RerunKills {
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
