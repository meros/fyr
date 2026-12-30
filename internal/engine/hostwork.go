package engine

import (
	"cmp"
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/keptrun"
)

// OwnWork is the work Fyr runs itself, not an agent: the commands and effects
// the owner approved. An update waits for it, and a command goes on over a
// restart (V0.update-waits-for-work). Its locks never nest with Engine.mu.
type OwnWork struct {
	// Commands runs a command of the owner's so that it outlives this fyrd; with
	// no Dir a command ends with fyrd, as in tests.
	Commands keptrun.Runs
	// RootRelay is the command line of the relay that holds a passkey
	// approval's connection to the root helper; nil holds it in fyrd.
	RootRelay []string
	// closeLimit fires when Close stops waiting; nil is closeWait.
	closeLimit func() <-chan time.Time

	pressMu sync.Mutex
	presses map[string]*pressRun

	workMu sync.Mutex
	next   int
	works  map[int]core.HostWork
}

// closeWait bounds Close: background work gets this long to end.
const closeWait = 5 * time.Second

func (o *OwnWork) closeAfter() <-chan time.Time {
	if o.closeLimit != nil {
		return o.closeLimit()
	}
	return time.After(closeWait)
}

// begin notes w as running until the returned func is called.
func (o *OwnWork) begin(w core.HostWork) (end func()) {
	o.workMu.Lock()
	defer o.workMu.Unlock()
	if o.works == nil {
		o.works = map[int]core.HostWork{}
	}
	o.next++
	id := o.next
	o.works[id] = w
	return func() {
		o.workMu.Lock()
		defer o.workMu.Unlock()
		delete(o.works, id)
	}
}

// beginEffect is begin for an effect the owner approved. An update is not
// work here: it would wait for itself.
func (o *OwnWork) beginEffect(thread string, ef core.Effect, survives bool) (end func()) {
	w := core.HostWork{Kind: core.WorkEffect, Thread: thread}
	switch ef.Kind {
	case core.EffectScript:
		w.Kind, w.Survives = core.WorkCommand, survives
		if ef.Press != nil {
			w.What = cmp.Or(ef.Press.Action.Why, ef.Press.Action.Label)
		}
	case core.EffectRun:
		req := ef.AsRun().Request
		if req == nil || req.Action == core.FyrDeploy {
			return func() {}
		}
		if req.Action == core.FyrMerge {
			w.Kind = core.WorkMerge
		}
	default:
		return func() {}
	}
	return o.begin(w)
}

// HostWork is what e's host runs itself now, oldest first: the commands and
// effects the owner approved, then a merge train whose gate runs. A train that
// still waits for its slot has done nothing a restart would lose.
func HostWork(e *Engine) []core.HostWork {
	var out []core.HostWork
	e.workMu.Lock()
	for _, id := range slices.Sorted(maps.Keys(e.works)) {
		out = append(out, e.works[id])
	}
	e.workMu.Unlock()
	if w, ok := trainWork(e.MergeTrain); ok {
		out = append(out, w)
	}
	return out
}

// keepsCommand: ef's command runs so that it outlives this fyrd.
func keepsCommand(e *Engine, ef core.Effect) bool {
	return ef.Kind == core.EffectScript && e.Commands.Dir != "" && ef.ID != "" && e.Scripts == nil && e.LiveScripts == nil &&
		(ef.AsScript().Script.Approval == nil || len(e.RootRelay) > 0)
}

// adoptCommand follows the command an earlier fyrd started for ef and lands
// its result; false when there is none.
func adoptCommand(e *Engine, threadID string, ef core.Effect) bool {
	m, ok := e.Commands.Left(ef.ID)
	if !ok || ef.Kind != core.EffectScript {
		return false
	}
	log.Printf("thread %s: the command of %s went on over the restart; Fyr follows it", threadID, ef.ID)
	// Both before it returns: an update that looks, and the owner's Stop, find it.
	end := e.beginEffect(threadID, ef, true)
	r := e.openPress(threadID, ef, m.Deadline)
	started := e.goBG(func() {
		defer end()
		out, exit, err := followPress(e, threadID, ef, r, time.Since(m.Started), func(ctx context.Context, feed func(string)) (string, int, error) {
			return e.Commands.Follow(ctx, e.context().Done(), ef.ID, m, feed)
		})
		if errors.Is(err, keptrun.ErrDetached) {
			return
		}
		e.observeGit(threadID, nil) // as after a command this fyrd started
		finishEffect(e, threadID, ef, core.EffectResult{Effect: ef, OK: err == nil, Exit: exit, Text: out})
	})
	if !started {
		e.closePress(threadID, ef, r)
		end()
	}
	return true // when fyrd already stops, the next one follows it
}
