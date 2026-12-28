package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/engine/tools"
)

// The project playbook on the host: the tool an agent
// writes it with, the lines an agent's prompt gets from it, the run that
// learns it from the repository, and the probes Fyr runs after a merge.

// ProjectPrompt is what the prompt of an agent in thread id says about its
// project and its goal: when to write the playbook, the playbook, and the
// goal it is in. "" for a thread with neither.
func (e *Engine) ProjectPrompt(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.threads[id]
	if t == nil {
		return ""
	}
	var out []string
	if p := e.projects[t.ProjectID]; p != nil {
		out = append(out, core.PlaybookLearnPromptFor(p))
		if pb := core.PlaybookPrompt(p); pb != "" {
			out = append(out, pb)
		}
	}
	g := core.GoalOf(e.goals, id)
	if dir := core.WorkspaceDirectoryPrompt(g, t.ProjectID, e.projects); dir != "" {
		out = append(out, dir)
	}
	if g != nil && g.StackID != "" {
		if sn := core.StackNotesPrompt(e.stacks[g.StackID]); sn != "" {
			out = append(out, sn)
		}
	}
	if gp := core.GoalPrompt(g, id); gp != "" {
		out = append(out, gp)
	}
	return strings.Join(out, "\n- ")
}

// playbookBrief is the first message of the run that learns a project's
// playbook from its repository.
func playbookBrief(p core.Project) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Fyr playbook run for the project %q (id %s), folder %s.\n\n", p.Name, p.ID, p.Folder)
	b.WriteString("Find out what this project does around and after a change lands (a PR merges, a branch is pushed), and record it with the tool project_learn {slot, name?, how, url?, probe?, live?, evidence}. ")
	b.WriteString("Do not ask the owner anything, change no file, deploy nothing, and finish in a few minutes. Record only what you can back with evidence (a file and what it says, a workflow, what the last merges did); leave a slot empty when the repository does not say. A library with no deploy has no stages: that is an answer.\n\n")
	b.WriteString("1. Read CLAUDE.md, AGENTS.md, the README, the CI and deploy workflows (.github/workflows, a Makefile, package.json scripts, deploy scripts, infrastructure folders), and what followed the last few merges to the default branch (gh run list, gh api repos/<owner>/<repo>/deployments, git tag).\n")
	b.WriteString("2. Stages (slot stage, name the environment: dev, staging, prod). For each environment a merged change reaches: how it gets there (automatic on merge and roughly how long, a command, a release tag, a schedule), its url, and live: true for the one that is production. ")
	b.WriteString("A stage GitHub Deployments already reports needs no probe: Fyr reads those itself. Otherwise give probe when a command can tell: a shell command where {sha} is the merge commit and exit 0 means the stage holds that commit, for example comparing a version endpoint with git (git merge-base --is-ancestor {sha} \"$(curl -fsS https://dev.example.com/version)\"). {repo} is the pull request's repository (owner/name), for a project of several repositories. It must only read, need no input and answer at once: it never waits for the deploy (no --wait, no sleep), because Fyr runs it again each minute and stops it after 30 s. Fyr runs it after each merge once the owner allowed it. A stage a change reaches only by hand gets deployCmd: the command that puts the merge commit there ({sha}); Fyr shows it to the owner on a Run card and never runs it itself. Set ownerChecks only when the docs say the owner looks at each change on that stage.\n")
	b.WriteString("3. The other slots, one or two sentences each: verify (where and how a change is looked at, with which login, and whether the owner or the agent checks), promote (the manual step to the next stage), issue (where issues live and how one is filed), run (how the app is started locally to show it), rollback (how a deploy is undone).\n")
	b.WriteString("4. Do not copy general advice or what a reader of CLAUDE.md already knows unless Fyr needs it (a stage's probe and url).\n\n")
	b.WriteString("End with a short list of what you recorded, what you left empty and why, and name each probe that waits for the owner's yes (Settings → Projects → this project → Playbook).")
	return b.String()
}

// startPlaybookRun starts the run that learns project id's playbook: a
// thread in its folder, filed in it, as the owner's.
func (e *Engine) startPlaybookRun(id, cmdID string) api.Reply {
	e.mu.Lock()
	cur := e.projects[id]
	var p core.Project
	if cur != nil {
		p = *cur
	}
	e.mu.Unlock()
	if cur == nil {
		return api.Reply{Error: "no project " + id, Status: 404}
	}
	if p.Folder == "" {
		return api.Reply{Error: "a project needs a folder for Fyr to learn its playbook", Status: 400}
	}
	args := core.Args{"cwd": p.Folder, "projectId": id, "title": "Learn how " + p.Name + " works", "text": playbookBrief(p)}
	t := e.submit(core.Input{Source: core.FromOwner, Kind: "thread.create", Args: args, CmdID: cmdID + "/thread"})
	if !t.OK {
		return t
	}
	return api.Reply{OK: true, Status: 200, ThreadID: t.ThreadID, Result: map[string]any{"id": id, "thread": t.ThreadID}}
}

// playbookText is a project's playbook for a tool's answer.
func playbookText(p core.Project) string {
	if len(p.Playbook) == 0 {
		return fmt.Sprintf("The playbook of %q is empty.", p.Name)
	}
	var b strings.Builder
	b.WriteString(core.PlaybookPrompt(&p))
	for _, e := range p.Stages() {
		if e.Probe != "" {
			fmt.Fprintf(&b, "\n  Probe of %s: %s", e.Name, e.Probe)
			if l := e.Last; l != nil && e.Runs() {
				fmt.Fprintf(&b, "\n    its last answer, since %s: %s (exit %d)", l.At.Format("2006-01-02 15:04"), l.State, l.Exit)
				if l.Note != "" {
					fmt.Fprintf(&b, ": %s", l.Note)
				}
			}
		}
		if e.Deploy != "" {
			fmt.Fprintf(&b, "\n  Deploy command of %s: %s", e.Name, e.Deploy)
		}
	}
	// Pending suggestions are shown here, not in the prompt, so an agent sees
	// what already waits for the owner instead of duplicating it.
	for _, e := range p.Playbook {
		if e.Suggest == nil {
			continue
		}
		switch {
		case e.Slot == core.SlotLesson && e.How == "":
			fmt.Fprintf(&b, "\n  Lesson %s, suggested and waiting for the owner: %s", e.Name, e.Suggest.How)
		case e.Suggest.Remove:
			fmt.Fprintf(&b, "\n  %s, removal suggested and waiting for the owner", e.Key())
			if e.Suggest.Evidence != "" {
				fmt.Fprintf(&b, ": %s", e.Suggest.Evidence)
			}
		default:
			fmt.Fprintf(&b, "\n  %s, edit suggested and waiting for the owner: %s", e.Key(), e.Suggest.How)
		}
	}
	return b.String()
}

// LearnProject is project_learn: it reads the
// playbook of the thread's project, or of a.Project, or writes one entry.
func (e *Engine) LearnProject(self string, a tools.ProjectLearnArgs) (string, error) {
	th, inThread := e.Thread(self)
	key := a.Project
	if key == "" && inThread {
		key = th.ProjectID
	}
	if key == "" {
		return "", errors.New("this thread has no project; name one with project")
	}
	p, ok := e.findProject(key)
	if !ok {
		return "", fmt.Errorf("no project %q on this host", key)
	}
	slot := a.Slot
	if slot == "" {
		return playbookText(p), nil
	}
	asked := a.OwnerAsked
	if asked && (!inThread || th.LastAsker == "") {
		return "", errors.New("ownerAsked needs the newest message in this thread to be the owner's own; it is not, so ask the owner")
	}
	in := core.Input{Source: core.FromAgent, Kind: core.KindProjectLearn, CmdID: NewID("agent_")}
	if asked {
		in.Source, in.Actor = core.FromOwner, th.LastAsker
	}
	args := core.Args{"id": p.ID, "slot": slot, "thread": self}
	if a.OwnerChecks {
		args["ownerChecks"] = true
	}
	for _, kv := range [][2]string{{"name", a.Name}, {"how", a.How}, {"url", a.URL}, {"probe", a.Probe}, {"deployCmd", a.DeployCmd}, {"evidence", a.Evidence}} {
		if kv[1] != "" {
			args[kv[0]] = kv[1]
		}
	}
	if a.Live {
		args["live"] = true
	}
	if a.Remove {
		args["remove"] = true
	}
	in.Args = args
	r := e.applyProject(in)
	if !r.OK {
		return "", errors.New(r.Error)
	}
	res, _ := r.Result.(map[string]any)
	what := "the " + slot + " entry"
	switch slot {
	case core.SlotStage:
		what = "the " + strings.ToLower(a.Name) + " stage"
	case core.SlotLesson:
		what = "the lesson " + strings.ToLower(a.Name)
	}
	if _, rm := args["remove"]; rm {
		if s, _ := res["suggested"].(bool); s {
			return fmt.Sprintf("Kept %s in the playbook of %q for now. Your removal suggestion waits for the owner in this thread and on the project's Playbook tab; tell them in a sentence why it is obsolete.", what, p.Name), nil
		}
		if removed, _ := res["removed"].(bool); !removed {
			return fmt.Sprintf("The playbook of %q has no such entry.", p.Name), nil
		}
		return fmt.Sprintf("Removed %s from the playbook of %q.", what, p.Name), nil
	}
	if s, _ := res["suggested"].(bool); s && slot == core.SlotLesson && !asked {
		return fmt.Sprintf("Suggested %s for the project %q. It waits for the owner to take or dismiss in this thread and on the project's Playbook tab; later agents here are told it once the owner took it. Tell the owner in a sentence what you suggested and why.", what, p.Name), nil
	}
	if s, _ := res["suggested"].(bool); s {
		if existing, _ := res["existing"].(string); existing != "" {
			return fmt.Sprintf("Kept %s in the playbook of %q (currently: %q). Your update waits beside it as a suggestion for the owner to take or dismiss; narrow tips usually belong in a lesson or CLAUDE.md.", what, p.Name, existing), nil
		}
		return fmt.Sprintf("The owner wrote %s in the playbook of %q, so it stands. What you found is kept beside it as a suggestion in this thread and on the project's Playbook tab, for the owner to take or dismiss; tell them in a sentence what differs.", what, p.Name), nil
	}
	out := fmt.Sprintf("Recorded %s in the playbook of %q.", what, p.Name)
	if needs, _ := res["needsAllow"].(bool); needs {
		if asked { // the owner asked for this entry: its probe is theirs
			k, _ := res["key"].(string)
			slot, name, _ := strings.Cut(k, ":")
			al := e.applyProject(core.Input{Source: core.FromOwner, Actor: th.LastAsker, Kind: core.KindProjectLearn, CmdID: NewID("agent_"),
				Args: core.Args{"id": p.ID, "slot": slot, "name": name, "allow": true}})
			if !al.OK {
				return "", errors.New(al.Error)
			}
			out += " Fyr runs its probe after each merge."
		} else {
			out += fmt.Sprintf(" Fyr does not run its probe until the owner allows it: tell them the command and that they can allow it from the card in this thread or in Settings → Projects → %s → Playbook, or by saying so here (then call project_learn again with the same values and ownerAsked: true).", p.Name)
		}
	} else if a.Probe != "" {
		out += " Fyr runs its probe after each merge."
	}
	if p.Link != "" {
		out += " This project is linked across hosts: its other hosts get the playbook when Fyr's front next hears from them."
	}
	return out, nil
}

// A stage probe: after a merge Fyr runs the probes of
// the project's stages for the merge commit, by itself and without a model,
// until each stage holds the commit or the deploy watch ends.

// probeTimeout is a probe's limit; a test shortens it.
var probeTimeout = 30 * time.Second

const (
	// ProbeEvery is how often the host looks for due probes; a watch older
	// than an hour is probed less often (github.DeployEvery).
	ProbeEvery = time.Minute
)

type probeJob struct {
	thread, change, sha, repo, dir, project string
	since                                   time.Time
	stage                                   core.PlaybookEntry
}

// probes keeps when each probe last ran.
type probes struct {
	mu sync.Mutex
	at map[string]time.Time
	// watched are the probes of the last pass: one that is gone without its
	// stage reached is a merge the probe missed.
	watched map[string]probeJob
}

// projectForChange resolves the host project for change c on thread t:
// first by longest project folder prefix matching c.Workspace.Path, then by
// matching c's repo (c.Workspace.Repo, repo target, or c.PR.Repo) against
// host project folders and origin remotes, falling back to e.projects[t.ProjectID]
// (V0.multi-repo-hygiene). Call with e.mu held.
func (e *Engine) projectForChange(t *core.Thread, c *core.Change) *core.Project {
	if c != nil {
		if c.Workspace != nil && c.Workspace.Path != "" {
			if pid := core.MatchFolder(e.projects, c.Workspace.Path); pid != "" {
				return e.projects[pid]
			}
		}
		repo := core.RecordRepo(c)
		if repo == "" && c.PR != nil && c.PR.Repo != "" {
			if strings.Count(c.PR.Repo, "/") == 1 {
				repo = "github.com/" + c.PR.Repo
			} else {
				repo = c.PR.Repo
			}
		}
		if repo != "" {
			if filepath.IsAbs(repo) {
				if pid := core.MatchFolder(e.projects, repo); pid != "" {
					return e.projects[pid]
				}
			}
			now := e.Now()
			var best *core.Project
			for _, p := range e.projects {
				if p.Folder == "" {
					continue
				}
				if pr := e.projectRepo(p.Folder, now); pr != "" && strings.EqualFold(pr, repo) {
					if best == nil || p.ID < best.ID {
						best = p
					}
				}
			}
			if best != nil {
				return best
			}
		}
	}
	if t != nil && t.ProjectID != "" {
		return e.projects[t.ProjectID]
	}
	return nil
}

// probeJobsOf are the probes of thread t, due or not: every stage Fyr may
// probe that a landed change of t has not reached. A thread with one never
// goes cold. Call it with e.mu held.
func (e *Engine) probeJobsOf(t *core.Thread, now time.Time) []probeJob {
	if t.ArchivedAt != nil {
		return nil
	}
	var jobs []probeJob
	for _, d := range core.ProbeWatches(t, now) {
		c := core.FindChange(t, d.Change)
		if c == nil || !core.ValidSHA(d.SHA) {
			continue
		}
		p := e.projectForChange(t, c)
		stages := p.ProbeStages()
		if len(stages) == 0 {
			continue
		}
		dir := p.Folder
		if dir == "" {
			dir = t.Cwd
		}
		for _, st := range stages {
			if !core.StageReached(c, st) {
				jobs = append(jobs, probeJob{project: p.ID, thread: t.ID, change: c.ID, sha: d.SHA, repo: d.Repo, dir: dir, since: d.Since, stage: st})
			}
		}
	}
	return jobs
}

// dueProbes are the probes to run now: every stage Fyr may probe that a
// landed change of a thread has not reached, by the watch's age.
func (e *Engine) dueProbes(now time.Time) []probeJob {
	e.mu.Lock()
	var jobs []probeJob
	for _, t := range e.threads {
		jobs = append(jobs, e.probeJobsOf(t, now)...)
	}
	e.mu.Unlock()
	sort.Slice(jobs, func(i, j int) bool {
		return jobs[i].thread+jobs[i].change+jobs[i].stage.Name < jobs[j].thread+jobs[j].change+jobs[j].stage.Name
	})
	e.probes.mu.Lock()
	defer e.probes.mu.Unlock()
	if e.probes.at == nil {
		e.probes.at = map[string]time.Time{}
	}
	live := map[string]bool{}
	var due []probeJob
	for _, j := range jobs {
		key := j.change + "/" + j.stage.Name
		live[key] = true
		if last, ok := e.probes.at[key]; ok && now.Sub(last) < max(forgeDeployEvery(now.Sub(j.since)), ProbeEvery/2) {
			continue
		}
		e.probes.at[key] = now
		due = append(due, j)
	}
	for k := range e.probes.at {
		if !live[k] {
			delete(e.probes.at, k)
		}
	}
	gone := e.probes.watched
	e.probes.watched = map[string]probeJob{}
	for _, j := range jobs {
		k := j.change + "/" + j.stage.Name
		e.probes.watched[k] = j
		delete(gone, k)
	}
	for _, j := range gone {
		go e.probeMissed(j, now)
	}
	return due
}

// probeMissed counts a merge the probe of j's stage did not see: its watch
// ended (the day passed) while the change is still landed and not on the
// stage. A change that ended, or a probe that no longer runs, counts
// nothing.
func (e *Engine) probeMissed(j probeJob, now time.Time) {
	e.mu.Lock()
	t := e.threads[j.thread]
	missed := false
	var pid string
	if t != nil && t.ArchivedAt == nil {
		c := core.FindChange(t, j.change)
		if p := e.projectForChange(t, c); p != nil {
			pid = p.ID
			still := false
			for _, st := range p.ProbeStages() {
				still = still || (st.Name == j.stage.Name && st.Probe == j.stage.Probe)
			}
			watched := false
			for _, d := range core.ProbeWatches(t, now) {
				watched = watched || d.Change == j.change
			}
			missed = c != nil && still && !watched && c.Phase == core.PhaseLanded && !core.StageReached(c, j.stage)
		}
	}
	e.mu.Unlock()
	if missed {
		e.applyProject(core.Input{Source: core.Observer(core.ObsDeploy), Kind: core.KindProjectProbed, CmdID: NewID("probe_"), Args: core.Args{"id": pid, "name": j.stage.Name, "ok": false}})
	}
}

// stageMoments opens the moments that are due (core.StageMoments): the
// owner's check of a stage a change reached, and the Run card of a stage's
// deploy command. It returns how many it opened.
func (e *Engine) stageMoments(now time.Time) int {
	type due struct {
		thread string
		a      core.StageMomentArgs
	}
	var ms []due
	e.mu.Lock()
	for _, t := range e.threads {
		if t.ArchivedAt != nil {
			continue
		}
		for i := range t.Changes {
			c := &t.Changes[i]
			p := e.projectForChange(t, c)
			stages := p.Stages()
			if !slices.ContainsFunc(stages, func(s core.PlaybookEntry) bool { return s.OwnerChecks || s.Deploy != "" }) {
				continue
			}
			dir := p.Folder
			if dir == "" {
				dir = t.Cwd
			}
			for _, a := range core.StageMoments(t, c, stages, now) {
				a.Cwd = dir
				ms = append(ms, due{t.ID, a})
			}
		}
	}
	e.mu.Unlock()
	sort.Slice(ms, func(i, j int) bool {
		return ms[i].thread+ms[i].a.Change+ms[i].a.Stage < ms[j].thread+ms[j].a.Change+ms[j].a.Stage
	})
	for _, m := range ms {
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsDeploy), Kind: core.KindStageMoment, Thread: m.thread, Args: m.a}); err != nil {
			log.Printf("stage moment %s of %s: %v", m.a.Stage, m.a.Change, err)
		}
	}
	return len(ms)
}

// probeWorkers is how many probes run at once: a probe that sits until its
// limit holds back three others at most, not every stage of every project.
const probeWorkers = 4

// probeRan is one run of a probe: its state (core.ProbeState), the exit code
// and the last line it printed.
type probeRan struct {
	state, note string
	exit        int
}

// runProbe runs one probe and reads its answer.
func (e *Engine) runProbe(ctx context.Context, j probeJob) probeRan {
	script := core.ProbeScript(j.stage.Probe, j.sha, j.repo)
	if script == "" {
		return probeRan{state: core.ProbeError, exit: -1, note: "the command names {repo} and this change has no repository"}
	}
	run := e.RunProbe
	if run == nil {
		run = func(ctx context.Context, dir, script string) (string, int, error) {
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				return "", -1, fmt.Errorf("no folder %s", dir)
			}
			argv := []string{"sh", "-c", script}
			if e.FolderEnv != nil { // the folder's environment, as a Run card has
				argv = e.FolderEnv(dir, argv)
			}
			return runScriptLive(e.Place.In(ctx), dir, argv, nil)
		}
	}
	limit := e.ProbeTimeout
	if limit <= 0 {
		limit = probeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out, exit, err := run(ctx, j.dir, script)
	timedOut := ctx.Err() == context.DeadlineExceeded
	r := probeRan{state: core.ProbeState(exit, timedOut), exit: exit, note: lastLine(out)}
	if r.note == "" && exit < 0 && err != nil {
		r.note = err.Error()
	}
	return r
}

// lastLine is the last line a probe printed, without the lines Fyr's runner
// adds when it stops one.
func lastLine(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || l == "stopped after the time limit" || l == "signal: killed" {
			continue
		}
		if len(l) > 200 {
			l = l[:200]
		}
		return l
	}
	return ""
}

// probeRank orders the answers of one stage in one pass: a probe that cannot
// answer is what the owner must hear of, then that it saw a commit.
var probeRank = map[string]int{core.ProbeError: 3, core.ProbeTimeout: 3, core.ProbeReached: 2, core.ProbeWaiting: 1}

// ProbeOnce runs the probes that are due, probeWorkers at a time, and writes
// each stage that holds its commit into the change, as an observation of the
// deploy observer. A stage whose probe answers differently than last time
// gets that answer on its entry. It returns how many probes ran.
func (e *Engine) ProbeOnce(ctx context.Context) int {
	due := e.dueProbes(e.Now())
	ran := make([]*probeRan, len(due))
	var wg sync.WaitGroup
	slots := make(chan struct{}, probeWorkers)
	for i, j := range due {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			r := e.runProbe(ctx, j)
			ran[i] = &r
		}()
	}
	wg.Wait()
	type key struct{ thread, change string }
	type stage struct{ project, name string }
	reached := map[key][]core.Deployment{}
	said := map[stage]probeJob{}
	answer := map[stage]probeRan{}
	var order []key
	for i, j := range due {
		r := ran[i]
		if r == nil || (ctx.Err() != nil && r.state != core.ProbeReached) { // Fyr is stopping: the run says nothing
			continue
		}
		st := stage{j.project, j.stage.Name}
		if old, ok := answer[st]; !ok || probeRank[r.state] > probeRank[old.state] {
			answer[st], said[st] = *r, j
		}
		if r.state != core.ProbeReached {
			continue
		}
		if j.stage.Missed > 0 { // the probe works again
			e.applyProject(core.Input{Source: core.Observer(core.ObsDeploy), Kind: core.KindProjectProbed, CmdID: NewID("probe_"), Args: core.Args{"id": j.project, "name": j.stage.Name, "ok": true}})
		}
		k := key{j.thread, j.change}
		if _, ok := reached[k]; !ok {
			order = append(order, k)
		}
		reached[k] = append(reached[k], core.Deployment{Env: j.stage.Name, Production: j.stage.IsLive(), State: "success", URL: j.stage.URL})
	}
	for st, r := range answer {
		j := said[st]
		if last := j.stage.Last; last != nil && last.State == r.state && last.Exit == r.exit {
			continue // the same answer: nothing is written, so a probe each minute costs no write
		}
		if r.state == core.ProbeTimeout || r.state == core.ProbeError {
			log.Printf("probe %s of project %s: %s (exit %d) %s", st.name, st.project, r.state, r.exit, r.note)
		}
		e.applyProject(core.Input{Source: core.Observer(core.ObsDeploy), Kind: core.KindProjectProbed, CmdID: NewID("probe_"),
			Args: core.Args{"id": st.project, "name": st.name, "probe": j.stage.Probe, "state": r.state, "exit": r.exit, "note": r.note}})
	}
	for _, k := range order {
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsDeploy), Kind: core.KindDeployObserved, Thread: k.thread,
			Args: core.DeployObservedArgs{Change: k.change, Obs: core.DeployObs{Probe: true, Deployments: reached[k]}, Probes: true}}); err != nil {
			log.Printf("probe: change %s: %v", k.change, err)
		}
	}
	now := e.Now()
	e.stageMoments(now)
	pruneExpiredSuggestions(e, now)
	return len(due)
}

// pruneExpiredSuggestions drops unreviewed playbook suggestions older than
// core.SuggestionMaxAge on any project that holds one.
func pruneExpiredSuggestions(e *Engine, now time.Time) int {
	var ids []string
	e.mu.Lock()
	for id, p := range e.projects {
		if core.HasExpiredSuggestions(p, now) {
			ids = append(ids, id)
		}
	}
	e.mu.Unlock()
	sort.Strings(ids)
	for _, id := range ids {
		e.applyProject(core.Input{Source: core.Observer(core.ObsDeploy), Kind: core.KindProjectPlaybookPrune, CmdID: NewID("prune_"), Args: core.Args{"id": id}})
	}
	return len(ids)
}

// ProbeLoop runs ProbeOnce every ProbeEvery until ctx ends.
func (e *Engine) ProbeLoop(ctx context.Context) {
	t := time.NewTicker(ProbeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.ProbeOnce(ctx)
		}
	}
}

// hasProbes reports that the project of changeRef (or of thread id) has a stage
// Fyr probes.
func hasProbes(e *Engine, id, changeRef string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.threads[id]
	if t == nil {
		return false
	}
	var c *core.Change
	if changeRef != "" {
		c = core.FindChange(t, changeRef)
	}
	return len(e.projectForChange(t, c).ProbeStages()) > 0
}
