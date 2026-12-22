package engine

// Cold threads (V0.cold-threads-engine): a thread that has slept long
// enough, with nothing armed, waiting or in flight (core.Cold), is kept as
// its row only. Its full record and view stay in the store, unchanged, and
// come back (warm) when an Input is about to reduce it.
//
// A row is never a record: it lives in e.cold, never in e.threads, e.views
// or e.stored, and every path that reduces or stores a thread takes it from
// e.threads. So a row cannot be staged, and the store refuses a row's id
// (store.MarkSlim) and a slim record (core.Thread.Slim) as a second line.

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"sort"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

// coldRow is a cold thread as the engine keeps it: its slim record and
// what its DTO derives from the full one, computed when it went cold.
type coldRow struct {
	t      *core.Thread // core.SlimThread: never reduced, stored or cloned on
	att    core.Attention
	seen   time.Time         // the view's SeenAt
	noView bool              // e.views held no view for it
	un     map[string]string // the row and bulk actions' Unavailable
	pr     *core.PR          // MainPR of the full record
}

// rowActions are the actions a cold row answers for (the inbox row's
// swipes, the bulk bar, the board); the opened thread reads the full DTO.
var rowActions = []string{"thread.settle", "thread.unsettle", "thread.snooze", "thread.snoozeWhenDone", "thread.unsnooze",
	"thread.archive", "thread.unarchive", "thread.pin", "thread.unpin", "thread.markSeen", "thread.markUnseen", core.KindHold, core.KindResume}

// coldWindow is how long a thread that just came back or changed stays
// whole, and how often the pass runs: an hour, or ColdAfter when shorter.
func (e *Engine) coldWindow() time.Duration { return min(time.Hour, e.ColdAfter) }

// known reports a thread of this host, whole or cold. Call it with e.mu held.
func (e *Engine) known(id string) bool { return e.threads[id] != nil || e.cold[id] != nil }

// maybeColdPass runs the cold pass when its window passed since the last.
// Call it without e.mu.
func (e *Engine) maybeColdPass() {
	e.mu.Lock()
	due := e.ColdAfter > 0 && e.Now().Sub(e.coldPassAt) >= e.coldWindow()
	e.mu.Unlock()
	if due {
		e.coldPass()
	}
}

// coldPass keeps the threads that may go cold as their rows. It writes
// nothing: it reads each one's stored record and view first, and a thread
// whose memory and store differ stays whole, so a thaw gives back exactly
// what the engine held. No rev moves and nothing is broadcast: clients keep
// the DTO they have. Call it without e.mu.
func (e *Engine) coldPass() {
	type cand struct {
		id string
		t  *core.Thread
		v  *core.View
	}
	e.mu.Lock()
	after := e.ColdAfter
	if after <= 0 {
		e.mu.Unlock()
		return
	}
	now := e.Now()
	e.coldPassAt = now
	recent := e.coldWindow()
	for id, at := range e.thawedAt {
		if now.Sub(at) >= recent || !e.known(id) {
			delete(e.thawedAt, id)
		}
	}
	var cs []cand
	for id, t := range e.threads {
		if _, ok := e.thawedAt[id]; ok || now.Sub(t.UpdatedAt) < recent || len(e.restartFx[id]) > 0 {
			continue
		}
		v := e.views[id]
		if !core.Cold(t, v, now, after) || len(e.probeJobsOf(t, now)) > 0 {
			continue
		}
		cs = append(cs, cand{id, t, v})
	}
	e.mu.Unlock()
	sort.Slice(cs, func(i, j int) bool { return cs[i].id < cs[j].id })
	ok := cs[:0]
	for _, c := range cs {
		if same, err := e.sameAsStored(c.id, c.t, c.v); err != nil {
			log.Printf("thread %s: cold: %v", c.id, err)
		} else if same {
			ok = append(ok, c)
		}
	}
	var frozen []string
	e.mu.Lock()
	for _, c := range ok {
		// A thread that moved while the store was read is checked next pass.
		if e.threads[c.id] == c.t && e.views[c.id] == c.v {
			e.freezeLocked(c.id, c.t, c.v, now)
			frozen = append(frozen, c.id)
		}
	}
	e.mu.Unlock()
	e.pruneThreadInv(frozen...)
}

// sameAsStored reports that the stored record and view of thread id read
// back as t and v. Call it without e.mu.
func (e *Engine) sameAsStored(id string, t *core.Thread, v *core.View) (bool, error) {
	st, err := e.st.Thread(id)
	if err != nil || st == nil {
		return false, err
	}
	sv, err := e.st.View(core.Owner, id)
	if err != nil {
		return false, err
	}
	a, err := json.Marshal(t)
	if err != nil {
		return false, err
	}
	b, err := json.Marshal(st)
	if err != nil {
		return false, err
	}
	if string(a) != string(b) {
		return false, nil
	}
	if sv == nil {
		if v == nil {
			return true, nil
		}
		sv = &core.View{User: core.Owner, Entity: id} // what a thaw puts back
	}
	a, err = json.Marshal(v)
	if err != nil {
		return false, err
	}
	b, err = json.Marshal(sv)
	if err != nil {
		return false, err
	}
	return string(a) == string(b), nil
}

// freezeLocked makes thread id cold. Call it with e.mu held.
func (e *Engine) freezeLocked(id string, t *core.Thread, v *core.View, now time.Time) {
	vv := v
	if vv == nil {
		vv = &core.View{User: core.Owner, Entity: id}
	}
	row := &coldRow{t: core.SlimThread(t), att: core.ComputeWith(t, vv, now, e.autoMergeOn), seen: vv.SeenAt, noView: v == nil,
		un: map[string]string{}, pr: t.MainPR()}
	for _, name := range rowActions {
		if a := core.OwnerCommands[name]; a != nil {
			if r := a.Available(t, vv, now); r != "" {
				row.un[name] = r
			}
		}
	}
	e.st.MarkSlim(id, true)
	e.dropThread(id)
	delete(e.views, id)
	delete(e.stored, id)
	e.cold[id] = row
}

// readStored reads a cold thread's full record and view from the store, as
// a thaw puts them back. It takes no lock.
func (e *Engine) readStored(id string, row *coldRow) (*core.Thread, *core.View, error) {
	t, err := e.st.Thread(id)
	if err != nil {
		return nil, nil, err
	}
	if t == nil {
		return nil, nil, fmt.Errorf("cold thread %s is not in the store", id)
	}
	v, err := e.st.View(core.Owner, id)
	if err != nil {
		return nil, nil, err
	}
	if v == nil && !row.noView {
		v = &core.View{User: core.Owner, Entity: id}
	}
	return t, v, nil
}

// warm brings thread id back whole when it is cold, reading the store
// outside e.mu. Call it without e.mu.
func (e *Engine) warm(id string) error {
	if id == "" {
		return nil
	}
	e.mu.Lock()
	row := e.cold[id]
	e.mu.Unlock()
	if row == nil {
		return nil
	}
	t, v, err := e.readStored(id, row)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.cold[id] == row {
		e.thawLocked(id, t, v)
	}
	e.mu.Unlock()
	return nil
}

// warmLocked is warm with e.mu held: it reads the store under the lock (one
// row). It reports whether id was cold.
func (e *Engine) warmLocked(id string) (bool, error) {
	row := e.cold[id]
	if row == nil {
		return false, nil
	}
	t, v, err := e.readStored(id, row)
	if err != nil {
		return false, err
	}
	e.thawLocked(id, t, v)
	return true, nil
}

// thawLocked puts a cold thread's full record back. Call it with e.mu held.
func (e *Engine) thawLocked(id string, t *core.Thread, v *core.View) {
	delete(e.cold, id)
	e.putThread(t)
	if v != nil {
		e.views[id] = v
	}
	e.thawedAt[id] = e.Now()
	e.st.MarkSlim(id, false)
}

// whole is thread id's full record and view, and ok: the live ones, or a
// cold thread's read from the store, which the engine does not keep (the
// view is nil then when it has none). Never change what it returns in
// place. Call it without e.mu.
func (e *Engine) whole(id string) (t *core.Thread, v *core.View, live, ok bool) {
	e.mu.Lock()
	if t := e.threads[id]; t != nil {
		v := e.views[id]
		e.mu.Unlock()
		return t, v, true, true
	}
	row := e.cold[id]
	e.mu.Unlock()
	if row == nil {
		return nil, nil, false, false
	}
	t, v, err := e.readStored(id, row)
	if err != nil {
		log.Printf("thread %s: read cold: %v", id, err)
		return nil, nil, false, false
	}
	return t, v, false, true
}

// coldRows are the cold threads' rows, for a reader that scans them
// without e.mu. Never change one or pass one to a reduce.
func (e *Engine) coldRows() []*core.Thread {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*core.Thread, 0, len(e.cold))
	for _, r := range e.cold {
		out = append(out, r.t)
	}
	return out
}

// coldDTO is a cold thread's DTO: its row. Call it with e.mu held.
func (e *Engine) coldDTO(id string, row *coldRow, now time.Time) api.Thread {
	t := row.t
	return api.Thread{Thread: t, Rev: e.revs[id], Attention: row.att,
		View:        &api.View{View: &core.View{User: core.Owner, Entity: id, SeenAt: row.seen}},
		Unavailable: maps.Clone(row.un), PR: row.pr, Project: e.projectName(t), QuietUntil: e.quietUntil(t.ProjectID, now),
		SettledAt: t.Settle.At, Settle: api.SettledOf(t), Changes: e.shown(t), Cold: true}
}
