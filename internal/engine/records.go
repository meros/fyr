package engine

// Host change records (#35, decision 0018 addendum): an observed branch is
// one record per repo and branch on the host, stored once with its own
// events. Each Input of a record goes down this path: reduce the record,
// then send the record to every thread that shows it as a change.observed
// Input through the thread's reduce, and store all of it in one
// transaction. Each thread gets its own notices from its own reduce.

import (
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

// GitReader reads checkouts for the git observer. defaultGitReader (git_adapter.go) reads with git.
type GitReader interface {
	Facts(dir string) core.GitFacts
	End(dir, branch, base, lastHead string, since time.Time) (gone, merged, known bool)
	Left(dir, worktree, branch, base string) (left core.BranchLeft, known bool)
}

func (e *Engine) git() GitReader {
	if e.Git != nil {
		return e.Git
	}
	return defaultGitReader()
}

// loadRecords reads the host records and drops records that ended over 30
// days ago with the threads' references to them. It stores what changed.
// The load passes ran once, at store.Open. Call it with
// e.mu held, after the threads are loaded.
func (e *Engine) loadRecords() error {
	rs, err := e.st.Changes()
	if err != nil {
		return err
	}
	for _, c := range rs {
		e.records[c.ID] = c
	}
	now := e.Now()
	var dirty []*core.Thread
	var gone []string
	for id, c := range e.records {
		if core.RecordExpired(c, now) {
			gone = append(gone, id)
			delete(e.records, id)
		}
	}
	for _, t := range e.threads {
		n := len(t.Refs)
		t.Refs = slices.DeleteFunc(t.Refs, func(r core.Ref) bool { return e.records[r.ID] == nil })
		if len(t.Refs) != n {
			dirty = append(dirty, t)
		}
	}
	e.refIdx = nil // the references just dropped, in place: Load's threads are not shared yet
	if len(dirty) == 0 && len(gone) == 0 {
		return nil
	}
	_, err = e.st.Write(func(tx *store.Tx) error {
		for _, id := range gone {
			if err := tx.DeleteChange(id); err != nil {
				return err
			}
		}
		for _, t := range dirty {
			if err := tx.PutThread(t); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// applyRecord is the path of a host record's Input (#35): the record's
// reduce, then a change.observed Input to every thread that shows it, all
// stored in one transaction with the command's receipt:
// the receipt is checked and written under e.mu, so a command sent twice
// runs once and a crash leaves neither. reply is the command's reply, the
// stored one on a replay.
func (e *Engine) applyRecord(in core.Input) ([]*applied, api.Reply, error) {
	// Pre-warm cold threads referencing this record outside e.mu so SQLite
	// reads do not hold the core lock.
	e.prewarmRecord(in)
	e.mu.Lock()
	ps, reply, ss, err := e.applyRecordLocked(in)
	check := e.threadChecks(ss...)
	e.mu.Unlock()
	check()
	return ps, reply, err
}

// prewarmRecord thaws cold threads referencing the record in will update,
// reading them from SQLite outside e.mu.
func (e *Engine) prewarmRecord(in core.Input) {
	e.mu.Lock()
	if len(e.cold) == 0 {
		e.mu.Unlock()
		return
	}
	now := e.Now()
	rs := slices.Collect(maps.Values(e.records))
	sort.Slice(rs, func(i, j int) bool { return rs[i].CreatedAt.Before(rs[j].CreatedAt) })
	_, after, _, err := core.ReduceRecord(rs, in, now)
	if err != nil || after == nil {
		e.mu.Unlock()
		return
	}
	var ids []string
	for id, r := range e.cold {
		if slices.ContainsFunc(r.t.Refs, func(x core.Ref) bool { return x.ID == after.ID }) {
			ids = append(ids, id)
		}
	}
	e.mu.Unlock()
	sort.Strings(ids)
	for _, id := range ids {
		if err := e.warm(id); err != nil {
			log.Printf("thread %s: prewarm record: %v", id, err)
		}
	}
}

// applyRecordLocked is applyRecord with e.mu held; ss are the committed
// thread reduces.
func (e *Engine) applyRecordLocked(in core.Input) (ps []*applied, reply api.Reply, ss []*staged, err error) {
	if in.CmdID != "" {
		if r, done := e.replay(in.CmdID); done {
			if r.Status == 500 {
				return nil, r, nil, errors.New(r.Error)
			}
			return nil, r, nil, nil
		}
	}
	reply = api.Reply{OK: true, Status: 200, ThreadID: in.Thread}
	now := e.Now()
	rs := slices.Collect(maps.Values(e.records))
	sort.Slice(rs, func(i, j int) bool { return rs[i].CreatedAt.Before(rs[j].CreatedAt) })
	before, after, evs, err := core.ReduceRecord(rs, in, now)
	if err != nil {
		return nil, api.Reply{}, nil, err
	}
	moved := after != nil && (before == nil || !sameJSON(before, after))
	if after != nil {
		// The threads see the record as observed, whoever moved it.
		src := in.Source
		if src.Principal() != core.ByObserved {
			src = core.Observer(core.ObsHost)
		}
		for _, id := range e.showing(after, in.Thread) {
			if _, err := e.warmLocked(id); err != nil { // it references the record
				log.Printf("thread %s: %s: %v", id, core.KindChangeObserved, err)
				continue
			}
			s, err := e.stage(e.threads[id], core.Input{Source: src, Kind: core.KindChangeObserved, Thread: id, Args: core.ChangeObservedArgs{Before: before, After: *after}}, now, false)
			if err != nil {
				log.Printf("thread %s: %s: %v", id, core.KindChangeObserved, err)
				continue
			}
			if moved || !s.idle() {
				ss = append(ss, s)
			}
		}
	}
	if !moved && len(ss) == 0 && in.CmdID == "" {
		return nil, reply, nil, nil
	}
	if _, err := e.st.Write(func(tx *store.Tx) error {
		if moved {
			if err := tx.PutChange(after); err != nil {
				return err
			}
			for _, ev := range evs {
				if err := tx.Append(after.ID, ev.Type, ev.Data, now); err != nil {
					return err
				}
			}
		}
		for _, s := range ss {
			if !s.idle() {
				if err := s.persist(tx); err != nil {
					return err
				}
			}
		}
		if in.CmdID == "" {
			return nil
		}
		return tx.PutReceipt(in.CmdID, reply, now)
	}); err != nil {
		log.Printf("record %s: %v", in.Kind, err)
		return nil, api.Reply{}, nil, err
	}
	if moved {
		e.records[after.ID] = after
	}
	ps = make([]*applied, len(ss))
	for i, s := range ss {
		e.commit(s, moved)
		ps[i] = s.applied
	}
	return ps, reply, ss, nil
}

// showing are the threads that show a record: those that reference it,
// and, while it is in flight, the thread that observed it and every thread
// not archived in its folder. A cold thread shows it only when it references
// it: a new branch in its folder does not wake a
// thread that slept that long. Call it with e.mu held.
func (e *Engine) showing(rec *core.Change, observer string) []string {
	root := ""
	if rec.Workspace != nil {
		root = rec.Workspace.Path
	}
	var ids []string
	for id, t := range e.threads {
		ref := slices.ContainsFunc(t.Refs, func(r core.Ref) bool { return r.ID == rec.ID })
		here := rec.Phase.InFlight() && t.ArchivedAt == nil && (id == observer || inFolder(t.Cwd, root))
		if ref || here {
			ids = append(ids, id)
		}
	}
	for id, r := range e.cold {
		if slices.ContainsFunc(r.t.Refs, func(x core.Ref) bool { return x.ID == rec.ID }) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// inFolder reports dir at or under root.
func inFolder(dir, root string) bool {
	return root != "" && dir != "" && (dir == root || strings.HasPrefix(dir, strings.TrimSuffix(root, "/")+"/"))
}

// shown are the changes a thread shows (core.ShownChanges) as views: each
// host record with the threads that reference it. Call it with e.mu held.
func (e *Engine) shown(t *core.Thread) []api.ChangeView {
	cs := core.ShownChanges(t, func(id string) *core.Change { return e.records[id] })
	out := make([]api.ChangeView, len(cs))
	for i, c := range cs {
		out[i].Change = c
		if i >= len(t.Changes) { // a record
			out[i].Threads = e.referencing(c.ID)
		}
	}
	return out
}

// referencing are the live threads that reference the record id, sorted,
// or nil. Call it with e.mu held. It reads refIdx, which it builds once
// for every record: a scan of every thread for each
// record a DTO shows made a Snapshot cost threads times records.
func (e *Engine) referencing(id string) []string {
	if e.refIdx == nil {
		idx := map[string][]string{}
		add := func(tid string, x *core.Thread) {
			if x.ArchivedAt != nil {
				return
			}
			for i, r := range x.Refs {
				if !slices.ContainsFunc(x.Refs[:i], func(o core.Ref) bool { return o.ID == r.ID }) {
					idx[r.ID] = append(idx[r.ID], tid)
				}
			}
		}
		for tid, x := range e.threads {
			add(tid, x)
		}
		for tid, r := range e.cold { // a row keeps its refs
			add(tid, r.t)
		}
		for _, ids := range idx {
			sort.Strings(ids)
		}
		e.refIdx = idx
	}
	return slices.Clone(e.refIdx[id])
}

// putThread makes t the record of its thread. Call it with e.mu held.
func (e *Engine) putThread(t *core.Thread) {
	if old := e.threads[t.ID]; old == nil && len(t.Refs) > 0 || old != nil && refsMoved(old, t) {
		e.refIdx = nil
	}
	e.threads[t.ID] = t
}

// dropThread removes thread id's record. Call it with e.mu held.
func (e *Engine) dropThread(id string) {
	if t := e.threads[id]; t != nil && len(t.Refs) > 0 {
		e.refIdx = nil
	}
	delete(e.threads, id)
}

// refsMoved reports a change of what referencing reads: the records a
// thread references, or whether it is archived.
func refsMoved(a, b *core.Thread) bool {
	return (a.ArchivedAt == nil) != (b.ArchivedAt == nil) ||
		!slices.EqualFunc(a.Refs, b.Refs, func(x, y core.Ref) bool { return x.ID == y.ID })
}

// Shown returns a copy of a thread with the changes it shows: its own and
// the host records it references (change_list, fyr_state), and those
// changes as views, in the same order.
//
// A cold thread is read whole from the store and not kept.
func (e *Engine) Shown(id string) (core.Thread, []api.ChangeView, bool) {
	st, _, live, ok := e.whole(id)
	if !ok {
		return core.Thread{}, nil, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.threads[id]
	if t == nil {
		if live { // gone since
			return core.Thread{}, nil, false
		}
		t = st
	}
	c := core.CloneThread(t)
	views := e.shown(t)
	c.Changes = api.Records(views)
	return *c, views, true
}

// observeGit is the git observer after a run (EffectGit, #35). It checks
// whether the branches of the in-flight records the thread references
// merged or went, and those of its own changes that no record follows
// (V0.landed-by-proof), then lands the facts of the thread's folder (read by
// the agent manager) and of each workspace of its in-flight changes. A folder
// that is not a checkout yields nothing. A cold thread (the git pass) is read
// from the store, and warms only when a fact moves it. It returns the
// branches that are still there and not merged, for the git pass (endLeft).
func (e *Engine) observeGit(threadID string, folder *core.GitFacts) (open []openBranch) {
	type check struct {
		id, path, alt, repo, branch, base, head string
		since                                   time.Time
		held                                    bool
	}
	e.mu.Lock()
	t := e.threads[threadID]
	if t == nil {
		cold := e.cold[threadID] != nil
		e.mu.Unlock()
		if !cold {
			return nil
		}
		st, _, _, ok := e.whole(threadID)
		if !ok {
			return nil
		}
		e.mu.Lock()
		t = st // read only
	}
	cwd := t.Cwd
	var paths []string
	for _, c := range t.Changes {
		if c.Workspace != nil && c.Workspace.Path != "" && c.Phase.InFlight() && !isTryWorktree(c.Workspace.Path) {
			paths = append(paths, c.Workspace.Path)
		}
	}
	var checks []check
	var late []*core.Change
	merged := map[string]bool{}
	for _, ref := range t.Refs {
		rec := e.records[ref.ID]
		if rec != nil && core.LateFollows(t, rec) {
			late = append(late, rec)
		}
		if ref.Ended || rec == nil || !rec.Phase.InFlight() || rec.Workspace == nil || rec.Workspace.Path == "" {
			continue
		}
		k := check{id: rec.ID, path: rec.Workspace.Path, branch: rec.Branch, base: rec.Workspace.Base, since: rec.CreatedAt}
		// the head Fyr saw ahead of the base, not
		// the checkout's head: a branch never ahead has nothing to merge.
		if n := len(rec.Revisions); n > 0 {
			k.head = rec.Revisions[n-1].ID
		}
		// Fyr removes a worktree once it is
		// pushed; its branch stays in the repo, so the thread's folder, a
		// checkout of the same repo, can still read it.
		k.repo = core.RecordRepo(rec)
		if folder != nil && folder.Repo != "" && folder.Repo == k.repo {
			k.alt = folder.Path
			if k.alt == "" {
				k.alt = cwd
			}
		}
		checks = append(checks, k)
		merged[rec.ID] = e.prMerged(rec)
	}
	// the thread's own changes that no record follows: read in their
	// worktree, else in the thread's folder when it is a checkout of the
	// same repo.
	var own []check
	endsGone := core.EndsGone(t)
	for i := range t.Changes {
		c := &t.Changes[i]
		if !core.BranchEndable(t, c) {
			continue
		}
		k := check{id: c.ID, branch: c.Branch, since: c.CreatedAt, held: core.HoldsRead(c)}
		if w := c.Workspace; w != nil {
			k.path, k.base, k.repo = w.Path, w.Base, w.Repo
		}
		if n := len(c.Revisions); n > 0 {
			k.head = c.Revisions[n-1].ID
		}
		k.alt = cwd
		own = append(own, k)
	}
	e.mu.Unlock()
	git, src := e.git(), core.Observer(core.ObsGit)
	land := func(kind string, args any) {
		if _, err := e.Apply(core.Input{Source: src, Kind: kind, Thread: threadID, Args: args}); err != nil {
			log.Printf("thread %s: %s: %v", threadID, kind, err)
		}
	}
	// Without the folder's facts (a Refresh, the goal pass) the thread's
	// folder is read only when a worktree is gone, once.
	var cwdFacts *core.GitFacts
	for _, rec := range late {
		land(core.KindChangeObserved, core.ChangeObservedArgs{Before: rec, After: *rec})
	}
	for _, k := range checks {
		at := k.path
		gone, isMerged, known := git.End(k.path, k.branch, k.base, k.head, k.since)
		if !known && folder == nil && k.repo != "" {
			if cwdFacts == nil {
				f := git.Facts(cwd)
				cwdFacts = &f
			}
			if cwdFacts.Repo == k.repo {
				k.alt = cmp.Or(cwdFacts.Path, cwd)
			}
		}
		if !known && k.alt != "" && k.alt != k.path {
			at = k.alt
			gone, isMerged, known = git.End(k.alt, k.branch, k.base, k.head, k.since)
		}
		if !known {
			continue
		}
		if m := isMerged || merged[k.id]; m || gone {
			land(core.KindGitEnded, core.GitEnd{Change: k.id, Merged: m})
			continue
		}
		open = append(open, openBranch{thread: threadID, change: k.id, record: true, dir: at, worktree: k.path, branch: k.branch, base: k.base, repo: k.repo})
	}
	for _, k := range own {
		if !endsGone && k.held {
			// what a pass read while the thread was settled is old once it works again.
			land(core.KindChangeBranchHeld, core.BranchHeld{Change: k.id, Clear: true})
		}
		at := k.path
		gone, isMerged, known := false, false, false
		if k.path != "" {
			gone, isMerged, known = git.End(k.path, k.branch, k.base, k.head, k.since)
		}
		if !known && k.alt != "" && k.alt != k.path && sameRepoAt(git, k.alt, k.repo) {
			at = k.alt
			gone, isMerged, known = git.End(k.alt, k.branch, k.base, k.head, k.since)
		}
		if known && (isMerged || gone && endsGone) {
			land(core.KindChangeBranchEnded, core.BranchEnd{Change: k.id, Merged: isMerged})
		} else if known && !gone {
			open = append(open, openBranch{thread: threadID, change: k.id, dir: at, worktree: k.path, branch: k.branch, base: k.base, repo: k.repo})
		}
	}
	seen := map[string]bool{cwd: true}
	if folder != nil && folder.Branch != "" && !isTryWorktree(folder.Path) && !isTryWorktree(cwd) {
		f := *folder
		if f.Path == "" {
			f.Path = cwd
		}
		if !isTryWorktree(f.Path) {
			seen[f.Path] = true
			land(core.KindGitObserved, f)
		}
	}
	for _, p := range paths {
		if seen[p] || isTryWorktree(p) {
			continue
		}
		seen[p] = true
		g := git.Facts(p)
		if g.Path == "" {
			g.Path = p
		}
		if isTryWorktree(g.Path) {
			continue
		}
		land(core.KindGitObserved, g)
	}
	return open
}

// prMerged reports a merged PR of a thread's change that follows rec,
// or is on its branch in its repo: a squash merge leaves the branch's head
// outside the base. Call it with e.mu held.
func (e *Engine) prMerged(rec *core.Change) bool {
	repo := core.RecordRepo(rec)
	covers := func(t *core.Thread) bool {
		for _, c := range t.Changes {
			if !core.MergedPRCovers(c.PR, rec) {
				continue
			}
			if c.Observed == rec.ID || (c.Branch != "" && c.Branch == rec.Branch && repo == "github.com/"+c.PR.Repo) {
				return true
			}
		}
		return false
	}
	for _, t := range e.threads {
		if covers(t) {
			return true
		}
	}
	for _, r := range e.cold { // a row keeps its changes' PRs
		if covers(r.t) {
			return true
		}
	}
	return false
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// GoalGitEvery is how often the goal pass reads git again for the members of
// the goals that are not finished.
var GoalGitEvery = 5 * time.Minute

// sweepGoalGit is the git pass: git is read only after a thread's run, so a
// thread that stopped before its branch merged or went is never read again.
// A member of a goal that is not finished may have settled before its branch
// merged (by the lead, or a Run card); a settled thread's changes stayed
// working for good (V0.landed-by-proof). At most every GoalGitEvery it reads
// git for each goal member and each settled thread that is not archived,
// cold ones included, that references a host record still in flight with a
// folder or has a change of its own only git can end. A cold thread warms
// only when a fact moves it. Tick runs it off its own goroutine, one pass at
// a time. The branches of settled threads that are still there then end by
// what they hold (endLeft, V0.settled-open-changes).
func (e *Engine) sweepGoalGit() {
	e.mu.Lock()
	now := e.Now()
	if !e.goalGitAt.IsZero() && now.Sub(e.goalGitAt) < GoalGitEvery {
		e.mu.Unlock()
		return
	}
	e.goalGitAt = now
	var ids []string
	add := func(id string, t *core.Thread) {
		if t != nil && t.ArchivedAt == nil && !slices.Contains(ids, id) && e.awaitsGitLocked(t) {
			ids = append(ids, id)
		}
	}
	for _, g := range e.goals {
		if g.FinishedAt != nil {
			continue
		}
		for _, id := range g.Threads {
			add(id, e.threads[id])
		}
	}
	for id, t := range e.threads {
		if core.EndsGone(t) {
			add(id, t)
		}
	}
	for id, r := range e.cold { // a row keeps its changes and references
		if core.EndsGone(r.t) {
			add(id, r.t)
		}
	}
	e.mu.Unlock()
	sort.Strings(ids)
	var open []openBranch
	for _, id := range ids {
		open = append(open, e.observeGit(id, nil)...)
	}
	e.goalGit.endLeft(e, open)
}

// sameRepoAt reports that the checkout at dir is of repo: its remote's name,
// or its folder when the repo had no remote (change_open names it so).
func sameRepoAt(git GitReader, dir, repo string) bool {
	if repo == "" {
		return false
	}
	f := git.Facts(dir)
	return f.Repo == repo || strings.TrimSuffix(cmp.Or(f.Path, dir), "/") == strings.TrimSuffix(repo, "/")
}

// awaitsGitLocked reports a reference of t to a host record still in flight
// whose branch git can read, or a change of t's own that only git can end
// (core.BranchEndable). Call it with e.mu held.
func (e *Engine) awaitsGitLocked(t *core.Thread) bool {
	for i := range t.Changes {
		if core.BranchEndable(t, &t.Changes[i]) {
			return true
		}
	}
	return slices.ContainsFunc(t.Refs, func(ref core.Ref) bool {
		rec := e.records[ref.ID]
		return !ref.Ended && rec != nil && rec.Phase.InFlight() && rec.Workspace != nil && rec.Workspace.Path != ""
	})
}
