package engine

import (
	"log"
	"sort"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/usage"
)

func (e *Engine) dto(t *core.Thread, now time.Time) api.Thread {
	d, _ := e.seen(t, now)
	return d
}

// seen builds a thread's DTO, records its attention as the one clients have
// and returns the attention they had before.
func (e *Engine) seen(t *core.Thread, now time.Time) (api.Thread, core.State) {
	d := e.build(t, now)
	prev := e.last[t.ID]
	e.last[t.ID] = d.Attention.State
	e.lastWhy[t.ID] = attentionWhy(d.Attention)
	return d, prev
}

// build makes a DTO without recording it as seen by clients.
func (e *Engine) build(t *core.Thread, now time.Time) api.Thread {
	return e.buildWith(t, e.view(t.ID), now)
}

// buildWith is build with the thread's view, nil for none; it keeps
// nothing, so a cold thread read from the store builds without being kept
// (V0.cold-threads-engine). Call it with e.mu held.
func (e *Engine) buildWith(t *core.Thread, v *core.View, now time.Time) api.Thread {
	e.builds.Add(1)
	if v == nil {
		v = &core.View{User: core.Owner, Entity: t.ID}
	}
	un := map[string]string{}
	for name, a := range core.OwnerCommands {
		if name == "thread.create" {
			continue
		}
		if r := a.Available(t, v, now); r != "" {
			un[name] = r
		}
	}
	att := core.ComputeWith(t, v, now, e.autoMergeOn)
	vc := *v
	vc.ChangesLook = nil // V0.65: served with the Changes tab, not on every push
	vd := &api.View{View: &vc}
	vd.SnoozeUntil, vd.SnoozedAt = core.SnoozeOf(v)
	vd.SnoozeWhenDone = core.SnoozedWhenDone(v)
	vd.SnoozeWait = core.SnoozedWait(t, v, now)
	changes := e.shown(t)
	running := t.Running || t.RunningTasks() > 0
	for i := range changes { // V0.97, V0.change-view: derived, never stored
		c := &changes[i]
		if c.Phase.InFlight() && !c.Dismissed && !c.InMerge() { // V0.merge-in-flight: a started merge is not Ready
			c.Ready = core.Ready(c.PR, running)
		}
		c.Need = core.ChangeNeedWith(t, &c.Change, e.autoMergeOn) // V0.101: the client only reads it
		// V0.sensitive-pr: the agent's reason or the GitHub label.
		c.Sensitive = core.SensitiveWhy(&c.Change)
		c.CIStale = core.CIStale(&c.Change) // V0.fresh-ci: the merge card says so
	}
	quiet := core.PushQuiet(t, att.State, e.autoMergeOn)
	return api.Thread{Thread: t, Rev: e.revs[t.ID], Attention: att, View: vd, Unavailable: un, NewProject: e.draft(t), QuietUntil: e.quietUntil(t.ProjectID, now), PushQuiet: quiet,
		PR: t.MainPR(), Project: e.projectName(t), LiveView: t.ViewOn(),
		SettledAt: t.Settle.At, Settle: api.SettledOf(t), SettleWhenDone: core.SettlesWhenDone(t), SettleWhenMerged: core.SettlesWhenMerged(t), SettleWhen: core.SettleWhenChange(t), Wakes: core.Wakes(t), Waits: core.Waits(t, now), QuotaAccount: core.QuotaAccountOf(t, now), Changes: changes,
		RootPrompt: e.threadRootPrompt(t), Usage: e.threadUsage(t.ID)}
}

// threadUsage is the thread's token total (V0.usage-ledger). Call it with
// e.mu held.
func (e *Engine) threadUsage(id string) *api.Usage {
	if u := e.usage[id]; u != nil {
		c := *u
		return &c
	}
	return nil
}

// SetThreadUsage takes a thread's token total from the meter
// (V0.usage-ledger). The meter calls it right after it wrote a report and
// before the agent reports the run's end, so that apply's DTO carries the
// new total. It calls no dependency and takes e.mu only to store the total.
func (e *Engine) SetThreadUsage(thread string, u api.Usage) {
	e.mu.Lock()
	e.usage[thread] = &u
	e.mu.Unlock()
}

// threadRootPrompt is why the thread's root run requests cannot ask for a
// password on this host, read only when it has one (V0.149 (4)). Called
// under e.mu, it reads only the value rootPrompt kept
// (V0.root-prompt-off-lock); Tick refreshes it outside the lock.
func (e *Engine) threadRootPrompt(t *core.Thread) string {
	if hasRootOffer(t) {
		if p := e.rootShown.Load(); p != nil {
			return *p
		}
	}
	return ""
}

func hasRootOffer(t *core.Thread) bool {
	for _, a := range t.Offers {
		if a.Request && a.Root {
			return true
		}
	}
	return false
}

// Snapshot returns every thread as DTOs, most recently updated first.
func (e *Engine) Snapshot() []api.Thread { return e.SnapshotWhere(nil) }

// SnapshotWhere is Snapshot of the threads keep takes (nil: every one).
// keep runs under e.mu on the record: it only reads it. A DTO holds the
// record itself, as commit's DTO does: a record is never changed in place,
// so a JSON clone of every thread under the lock bought nothing and cost
// most of the hold (V0.settled-lock-cost).
func (e *Engine) SnapshotWhere(keep func(*core.Thread) bool) []api.Thread {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.Now()
	out := make([]api.Thread, 0, len(e.threads)+len(e.cold))
	for _, t := range e.threads {
		if keep == nil || keep(t) {
			out = append(out, e.build(t, now))
		}
	}
	for id, r := range e.cold { // V0.cold-threads-engine: their rows
		if keep == nil || keep(r.t) {
			out = append(out, e.coldDTO(id, r, now))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

// liveThreads are the thread records as they stand, for a reader that needs
// no DTO (V0.settled-lock-cost): the lock is held only to copy the pointers.
// A record is never changed in place; never change one either.
func (e *Engine) liveThreads() []*core.Thread {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*core.Thread, 0, len(e.threads))
	for _, t := range e.threads {
		out = append(out, t)
	}
	return out
}

// Index lists every thread as id, rev and attention state (V0.state-index),
// without building the thread DTOs: a device diffs it against its stored copy.
func (e *Engine) Index() []api.IndexEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.Now()
	out := make([]api.IndexEntry, 0, len(e.threads)+len(e.cold))
	for _, t := range e.threads {
		att := core.ComputeWith(t, e.view(t.ID), now, e.autoMergeOn)
		out = append(out, api.IndexEntry{ID: t.ID, Rev: e.revs[t.ID], State: string(att.State)})
	}
	for id, r := range e.cold { // V0.cold-threads-engine: the attention it went cold with
		out = append(out, api.IndexEntry{ID: id, Rev: e.revs[id], State: string(r.att.State)})
	}
	return out
}

// ThreadsByID builds the named threads only, in the order asked; one the host
// does not have is left out (V0.state-index). A cold thread is its row; with
// full it is read whole from the store and built, and not kept
// (V0.cold-threads-engine).
func (e *Engine) ThreadsByID(ids []string, full bool) []api.Thread {
	type rec struct {
		t *core.Thread
		v *core.View
	}
	var whole map[string]rec
	if full {
		e.mu.Lock()
		rows := map[string]*coldRow{}
		for _, id := range ids {
			if r := e.cold[id]; r != nil && e.threads[id] == nil {
				rows[id] = r
			}
		}
		e.mu.Unlock()
		for id, r := range rows {
			t, v, err := e.readStored(id, r)
			if err != nil {
				log.Printf("thread %s: read cold: %v", id, err)
				continue
			}
			if whole == nil {
				whole = map[string]rec{}
			}
			whole[id] = rec{t, v}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.Now()
	out := make([]api.Thread, 0, len(ids))
	for _, id := range ids {
		if t := e.threads[id]; t != nil {
			out = append(out, e.build(t, now))
		} else if r := e.cold[id]; r != nil {
			if w, ok := whole[id]; ok {
				out = append(out, e.buildWith(w.t, w.v, now))
			} else {
				out = append(out, e.coldDTO(id, r, now))
			}
		}
	}
	return out
}

// ThreadSource names a thread whose turns are Fyr's own job for the usage
// ledger (V0.usage-jobs): a project's setup run is "job:setup"; any other
// thread is "". The agent calls it outside e.mu.
func (e *Engine) ThreadSource(thread string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.projects {
		if p.Setup != nil && p.Setup.Thread == thread && thread != "" {
			return "job:" + core.JobSetup
		}
	}
	return ""
}

// ThreadTitles names threads for the usage page (V0.usage-page); a thread
// the host no longer has is left out.
func (e *Engine) ThreadTitles(ids []string) map[string]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if t := e.threads[id]; t != nil {
			out[id] = t.Title
		} else if r := e.cold[id]; r != nil {
			out[id] = r.t.Title
		}
	}
	return out
}

// ProjectNames names projects for the usage page, with the link that joins
// a linked project's records on other hosts (decision 0034).
func (e *Engine) ProjectNames(ids []string) map[string]usage.ProjectName {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]usage.ProjectName, len(ids))
	for _, id := range ids {
		if p := e.projects[id]; p != nil {
			out[id] = usage.ProjectName{Name: p.Name, Link: p.Link}
		}
	}
	return out
}

// attentionWhy is the words of an attention beside its state: Tick sends the
// thread again when they change with the clock alone (V0.thread-claims: a
// quota wait that turns to "resuming", a wake-up that gains its date).
func attentionWhy(a core.Attention) string {
	return a.Reason + "\x00" + a.Word + "\x00" + a.Subject
}
