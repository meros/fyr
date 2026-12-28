package engine

import (
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/stream"
)

// quietUntil is the end of the quiet hours project id is in at now, in the
// host's time zone, or nil (decision 0047). Call with e.mu held.
func (e *Engine) quietUntil(id string, now time.Time) *time.Time {
	if u, ok := e.resolveProjectByIDLocked(id).QuietAt(now.In(time.Local)); ok { // decision 0047
		return &u
	}
	return nil
}

// scratchDir is where Fyr makes scratch folders.
func (e *Engine) scratchDir() string {
	if e.ScratchDir != "" {
		return e.ScratchDir
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "fyr", "scratch")
}

// scratchRoots are the folders whose children are throwaway places: ScratchRoots when set, plus Fyr's own scratch folder.
func (e *Engine) scratchRoots() []string {
	roots := e.ScratchRoots
	if d := e.scratchDir(); d != "" {
		for _, r := range roots {
			if filepath.Clean(r) == d {
				return roots
			}
		}
		roots = append(append([]string{}, roots...), d)
	}
	return roots
}

// scratchSlug is a folder-name slug from the first words of text.
func scratchSlug(text string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(text) {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if !ok {
			if b.Len() > 0 {
				dash = true
			}
			continue
		}
		if dash {
			if b.Len() >= 34 {
				break
			}
			b.WriteByte('-')
			dash = false
		}
		b.WriteRune(r)
		if b.Len() >= 40 {
			break
		}
	}
	if b.Len() == 0 {
		return "thread"
	}
	return strings.TrimSuffix(b.String(), "-")
}

// makeScratch makes a fresh scratch folder for a thread.
func (e *Engine) makeScratch(text string, now time.Time) (string, error) {
	root := e.scratchDir()
	if root == "" {
		return "", fmt.Errorf("no home folder for a scratch folder")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	base := filepath.Join(root, now.Local().Format("20060102-150405")+"-"+scratchSlug(text))
	dir := base
	for i := 2; ; i++ {
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, nil
		}
		if !os.IsExist(err) || i > 99 {
			return "", err
		}
		dir = fmt.Sprintf("%s-%d", base, i)
	}
}

// RecentFolders are the thread folders on this host, newest first.
func (e *Engine) RecentFolders() []string {
	e.mu.Lock()
	ts := make([]*core.Thread, 0, len(e.threads)+len(e.cold))
	for _, t := range e.threads {
		if t.Cwd != "" {
			ts = append(ts, t)
		}
	}
	for _, r := range e.cold {
		if r.t.Cwd != "" {
			ts = append(ts, r.t)
		}
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].UpdatedAt.After(ts[j].UpdatedAt) })
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.Cwd)
	}
	e.mu.Unlock()
	return out
}

// ProjectFolders are the folders of the projects.
func (e *Engine) ProjectFolders() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, p := range e.projects {
		if p.Folder != "" {
			out = append(out, p.Folder)
		}
	}
	return out
}

// projectName is the name of the thread's project, or "" (#33: derived for
// the DTO, never stored). Call with e.mu held.
func (e *Engine) projectName(t *core.Thread) string {
	if p := e.projects[t.ProjectID]; p != nil {
		return p.Name
	}
	return ""
}

// draft is the thread's NewProject, or nil for a scratch folder, the home
// folder, / and a folder that a project already has. Call with e.mu held.
func (e *Engine) draft(t *core.Thread) *api.NewProject {
	if t.Cwd == "" {
		return nil
	}
	dir := filepath.Clean(t.Cwd)
	if home, _ := os.UserHomeDir(); dir == "/" || (home != "" && dir == filepath.Clean(home)) {
		return nil
	}
	for _, r := range e.scratchRoots() {
		if core.Covers(r, dir) {
			return nil
		}
	}
	for _, p := range e.projects {
		if p.Folder != "" && filepath.Clean(p.Folder) == dir {
			return nil
		}
	}
	return &api.NewProject{Name: filepath.Base(dir), Folder: dir}
}

// Projects lists projects with their thread counts, all stamped with one new
// rev (built under e.mu, so a later copy is never older).
func (e *Engine) Projects() []api.Project {
	e.mu.Lock()
	defer e.mu.Unlock()
	counts := map[string]int{}
	last := map[string]time.Time{}
	count := func(t *core.Thread) {
		if t.ArchivedAt == nil {
			counts[t.ProjectID]++
		}
		if t.UpdatedAt.After(last[t.ProjectID]) {
			last[t.ProjectID] = t.UpdatedAt
		}
	}
	for _, t := range e.threads {
		count(t)
	}
	for _, r := range e.cold {
		count(r.t)
	}
	out := make([]api.Project, 0, len(e.projects))
	now := e.Now()
	rev := e.nextRev()
	for _, p := range e.projects {
		var eff *core.ResolvedProject
		if p.GroupID != "" {
			r := e.resolveProjectLocked(p)
			eff = &r
		}
		first := p.EffectiveProviders().First()
		out = append(out, api.Project{Project: *p, Profile: first.Profile, Model: first.Model, Effort: first.Effort, Rev: rev, Threads: counts[p.ID], LastUsed: last[p.ID], QuietUntil: e.quietUntil(p.ID, now), Repo: e.projectRepo(p.Folder, now), Effective: eff})
	}
	return out
}

// folderRepo is a folder's git origin as last read.
type folderRepo struct {
	repo string
	at   time.Time
}

// projectRepo is the normalised origin of a project's folder, read at most
// every five minutes. Call with e.mu held: it reads one small file and runs
// no git.
func (e *Engine) projectRepo(dir string, now time.Time) string {
	if dir == "" {
		return ""
	}
	if c, ok := e.repos[dir]; ok && now.Sub(c.at) < 5*time.Minute {
		return c.repo
	}
	if e.repos == nil {
		e.repos = map[string]folderRepo{}
	}
	c := folderRepo{repo: originOf(filepath.Join(dir, ".git", "config")), at: now}
	e.repos[dir] = c
	return c.repo
}

// originOf reads the origin URL from a git config file; "" without one.
func originOf(config string) string {
	b, err := os.ReadFile(config)
	if err != nil {
		return ""
	}
	in := false
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == `[remote "origin"]`
			continue
		}
		if k, v, ok := strings.Cut(l, "="); in && ok && strings.TrimSpace(k) == "url" {
			return normalizeRemote(strings.TrimSpace(v))
		}
	}
	return ""
}

// checkFolder cleans a project folder and refuses one that cannot match: it
// must be a full path to a folder that exists on this host. "" stays "" (no folder).
func checkFolder(dir string) (string, error) {
	p := strings.TrimSpace(dir)
	if p == "" {
		return "", nil
	}
	p = hostfs.ExpandHome(p, "")
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("the folder must be a full path, like /home/you/src/app")
	}
	p = filepath.Clean(p)
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("there is no folder %s on this host", p)
	}
	return p, nil
}

// applyProject is the one path of a project Input (#48): replay the
// receipt, reduce the project, file every thread by the new folders
// (project.matched) and send the reduce's Follow to their threads, store it
// all with the receipt in one transaction, then broadcast the project, the
// threads that moved and the threads that show its name or quiet hours. A
// folder must be a full path to a folder on this host; its
// clean path is the Input's.
func (e *Engine) applyProject(in core.Input) api.Reply {
	a := maps.Clone(in.Args.(core.Args))
	if _, set := a["folder"]; set {
		folder, err := checkFolder(a.Str("folder"))
		if err != nil {
			return api.Reply{Error: err.Error(), Status: 400}
		}
		a["folder"] = folder
	}
	in.Args = a
	// Pre-warm cold threads that this project change will follow or refile
	// outside e.mu so SQLite reads do not hold the core lock.
	e.prewarmProject(in)
	e.mu.Lock()
	if r, done := e.replay(in.CmdID); done {
		e.mu.Unlock()
		return r
	}
	now := e.Now()
	before, after, res, err := core.ReduceProjectIn(e.projects, e.projectEnvLocked(), &core.Project{ID: NewID("p_")}, in, now)
	if err != nil {
		e.mu.Unlock()
		return rejected(err)
	}
	// the project's threads are shelved or brought back
	// in the same write; one that cannot be shelved rejects the archive.
	// a cold row keeps what ArchiveFollows reads;
	// stage brings a followed one back whole.
	all := maps.Clone(e.threads)
	for id, r := range e.cold {
		all[id] = r.t
	}
	res.Follow = append(res.Follow, core.ArchiveFollows(in.Source, before, after, all)...)
	id := before
	if id == nil {
		id = after
	}
	old := e.projects
	e.projects = maps.Clone(old)
	if after != nil {
		e.projects[after.ID] = after
	} else {
		delete(e.projects, id.ID)
	}
	var ss []*staged
	stage := func(in core.Input) error {
		if _, err := e.warmLocked(in.Thread); err != nil {
			return err
		}
		t := e.threads[in.Thread]
		if t == nil {
			return &core.Rejection{Code: core.RejectNotFound, Reason: "no thread " + in.Thread}
		}
		s, err := e.stage(t, in, now, false)
		if err != nil {
			return err
		}
		ss = append(ss, s)
		return nil
	}
	followed := map[string]bool{}
	for _, f := range res.Follow {
		if err = stage(f); err != nil {
			break
		}
		followed[f.Thread] = true
	}
	// a cold row is filed by its slim record, and
	// comes back whole (in stage) only when its project changes.
	refile := map[string]string{}
	for tid, t := range e.threads {
		if pid, _ := core.Filed(t, e.projects); pid != t.ProjectID && !followed[tid] {
			refile[tid] = pid
		}
	}
	for tid, r := range e.cold {
		if pid, _ := core.Filed(r.t, e.projects); pid != r.t.ProjectID && !followed[tid] {
			refile[tid] = pid
		}
	}
	for _, tid := range slices.Sorted(maps.Keys(refile)) {
		if err != nil {
			break
		}
		err = stage(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindProjectMatched, Thread: tid, Args: core.ProjectMatch{ID: refile[tid]}})
	}
	if err != nil {
		e.projects = old
		e.mu.Unlock()
		return rejected(err)
	}
	var prunedGoals map[string]*core.Goal
	var prunedStacks map[string]*core.Stack
	if after == nil {
		prunedGoals = core.PruneGoalProject(e.goals, id.ID, now)
		prunedStacks = core.PruneStackProject(e.stacks, id.ID, now)
	}
	reply := api.Reply{OK: true, Status: 200, Result: res.Reply}
	if _, err := e.st.Write(func(tx *store.Tx) error {
		if after != nil {
			if err := tx.PutProject(after); err != nil {
				return err
			}
		} else if err := tx.DeleteProject(id.ID); err != nil {
			return err
		}
		for _, g := range prunedGoals {
			if err := tx.PutGoal(g); err != nil {
				return err
			}
		}
		for _, st := range prunedStacks {
			if err := tx.PutStack(st); err != nil {
				return err
			}
		}
		for _, ev := range res.Events {
			if err := tx.Append(id.ID, ev.Type, ev.Data, now); err != nil {
				return err
			}
		}
		for _, s := range ss {
			if err := s.persist(tx); err != nil {
				return err
			}
		}
		return tx.PutReceipt(in.CmdID, reply, now)
	}); err != nil {
		e.projects = old
		e.mu.Unlock()
		return api.Reply{Error: err.Error(), Status: 500}
	}
	if len(prunedGoals) > 0 {
		nextGoals := maps.Clone(e.goals)
		maps.Copy(nextGoals, prunedGoals)
		e.goals = nextGoals
	}
	if len(prunedStacks) > 0 {
		nextStacks := maps.Clone(e.stacks)
		maps.Copy(nextStacks, prunedStacks)
		e.stacks = nextStacks
	}
	// The counts of the projects that took or lost threads change; the
	// threads in it show its name and quiet hours.
	frames := map[string]bool{id.ID: true}
	staged := map[string]bool{}
	for _, s := range ss {
		e.commit(s, true)
		staged[s.threadID] = true
		frames[s.cur.ProjectID], frames[s.t.ProjectID] = true, true
	}
	e.publishRanksLocked()
	if after != nil {
		e.quietSent[after.ID] = quietKey(e.quietUntil(after.ID, now))
	} else {
		delete(e.quietSent, id.ID)
	}
	var shows []api.Thread
	beforeQuiet := e.resolveProjectLocked(before).Quiet
	afterQuiet := e.resolveProjectLocked(after).Quiet
	if after != nil && (before == nil || before.Name != after.Name || !sameJSON(beforeQuiet, afterQuiet) || !sameJSON(before.QuietNow, after.QuietNow) || !sameJSON(before.QuietLift, after.QuietLift)) {
		for tid, t := range e.threads {
			if t.ProjectID == after.ID && !staged[tid] {
				e.bump(tid)
				shows = append(shows, e.dto(t, now))
			}
		}
		for tid, r := range e.cold { // the row shows the name
			if r.t.ProjectID == after.ID {
				e.bump(tid)
				shows = append(shows, e.coldDTO(tid, r, now))
			}
		}
	}
	check := e.threadChecks(ss...)
	e.mu.Unlock()
	check()
	if after == nil {
		e.Hub.Send(stream.FrameProject, map[string]any{"id": id.ID, "deleted": true})
	}
	if len(prunedGoals) > 0 {
		e.sendGoals()
	}
	if len(prunedStacks) > 0 {
		e.sendStacks()
	}
	for _, d := range e.Projects() {
		if frames[d.ID] {
			e.Hub.Send(stream.FrameProject, d)
		}
	}
	for _, s := range ss {
		e.publish(s.applied)
	}
	for _, d := range shows {
		e.Hub.Send(stream.FrameThread, d)
	}
	return reply
}

// prewarmProject thaws cold threads that in is expected to follow or refile,
// reading them from SQLite outside e.mu.
func (e *Engine) prewarmProject(in core.Input) {
	e.mu.Lock()
	if len(e.cold) == 0 {
		e.mu.Unlock()
		return
	}
	now := e.Now()
	before, after, res, err := core.ReduceProjectIn(e.projects, e.projectEnvLocked(), &core.Project{ID: "p_prewarm"}, in, now)
	if err != nil {
		e.mu.Unlock()
		return
	}
	all := maps.Clone(e.threads)
	for id, r := range e.cold {
		all[id] = r.t
	}
	follows := append(res.Follow, core.ArchiveFollows(in.Source, before, after, all)...)
	nextProjects := maps.Clone(e.projects)
	id := before
	if id == nil {
		id = after
	}
	if after != nil {
		nextProjects[after.ID] = after
	} else if id != nil {
		delete(nextProjects, id.ID)
	}
	need := map[string]struct{}{}
	for _, f := range follows {
		if e.cold[f.Thread] != nil {
			need[f.Thread] = struct{}{}
		}
	}
	for tid, r := range e.cold {
		if pid, _ := core.Filed(r.t, nextProjects); pid != r.t.ProjectID {
			need[tid] = struct{}{}
		}
	}
	e.mu.Unlock()
	for _, tid := range slices.Sorted(maps.Keys(need)) {
		if err := e.warm(tid); err != nil {
			log.Printf("thread %s: prewarm project: %v", tid, err)
		}
	}
}

func hostname() string {
	h, _ := os.Hostname()
	return h
}
