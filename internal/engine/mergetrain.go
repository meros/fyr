package engine

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/gitwt"
	"github.com/meros/fyr/internal/mergetrain"
	"github.com/meros/fyr/internal/stream"
)

// V0.merge-train (SPEC 8.4): when PRs pile up on one repo, Fyr tests them in
// one merge train with the repo's gate script, bisects a red train, tells each
// member's thread through the train condition, cancels the redundant runner
// jobs only after a green local/test, and lets auto-merge follow train order.

// TrainEvery is how often the host looks for a pile-up.
const TrainEvery = time.Minute

// TrainMainRedHold is how long a repo forms no train after its gate failed on
// main alone (V0.train-main-baseline).
const TrainMainRedHold = 30 * time.Minute

// TrainGateTimeout bounds one run of the gate script.
const TrainGateTimeout = 90 * time.Minute

// Train is a train's state, as the fronts show it.
type Train struct {
	Repo    string              `json:"repo"`
	Name    string              `json:"name"`
	Members []mergetrain.Member `json:"members"`
	// State: waiting (for a heavy slot), testing, bisecting, passed, broke
	// or error.
	State string `json:"state"`
	// Passed are the PRs with a green local/test from this train, in the
	// order they merge; Left the ones it left out for a conflict.
	Passed  []int `json:"passed,omitempty"`
	Left    []int `json:"left,omitempty"`
	Culprit int   `json:"culprit,omitempty"`
	// Main is the origin/main the gate built the train on (V0.fresh-ci).
	Main    string    `json:"main,omitempty"`
	Note    string    `json:"note,omitempty"`
	Runs    int       `json:"runs"`
	Started time.Time `json:"started"`
	Updated time.Time `json:"updated"`
}

// The train states.
const (
	TrainWaiting   = "waiting"
	TrainTesting   = "testing"
	TrainBisecting = "bisecting"
	TrainPassed    = "passed"
	TrainBroke     = "broke"
	TrainError     = "error"
)

// trainHost is the engine's train state. Its mu is never taken under e.mu;
// order is read under e.mu through the atomic pointer.
type trainHost struct {
	mu    sync.Mutex
	cur   *Train            // the train running now
	last  map[string]*Train // by repo: the newest that ended
	seen  map[string]bool   // members a train decided, by Member.Key
	repos map[string]string // folder → owner/name, "" for none
	// hold is, by repo, when trains may start again after the gate failed
	// on main alone (V0.train-main-baseline): no member was decided, so
	// without it the same train would run again each TrainEvery.
	hold map[string]time.Time
	// order is, by repo, the passed members of the newest train, in merge
	// order (auto-merge follows it), and the main it tested them on.
	order atomic.Pointer[map[string]trainOrder]
}

// trainOrder is a passed train's merge order and the main it was built on.
type trainOrder struct {
	Main    string
	Members []mergetrain.Member
}

// TrainGateFunc runs the gate on prs in dir; tests replace it.
type TrainGateFunc func(ctx context.Context, dir string, prs []int) mergetrain.Result

// runTrainScript is the default gate: the repo's scripts/merge-queue.sh. No
// PRs runs it on main alone (--main, V0.train-main-baseline).
func runTrainScript(ctx context.Context, dir string, prs []int) mergetrain.Result {
	ctx, cancel := context.WithTimeout(ctx, TrainGateTimeout)
	defer cancel()
	args := make([]string, len(prs))
	for i, n := range prs {
		args[i] = strconv.Itoa(n)
	}
	if len(prs) == 0 {
		args = []string{"--main"}
	}
	script, err := mainScript(ctx, dir)
	if err != nil {
		return mergetrain.Result{Err: err}
	}
	defer os.Remove(script)
	// bash runs the script; the temp file is never exec'd itself. A fork
	// fyrd makes while the file's write fd is open keeps that fd until its
	// child execs, and exec of the file then fails with "text file busy"
	// (golang/go#22315, V0.train-script-etxtbsy). bash only opens it to read.
	cmd := exec.CommandContext(ctx, "bash", append([]string{script}, args...)...)
	cmd.Dir = dir
	cmd.WaitDelay = 30 * time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok || ctx.Err() != nil {
			r := mergetrain.Parse(out.String(), -1)
			r.Err = fmt.Errorf("the gate did not finish: %v", err)
			return r
		}
		exit = ee.ExitCode()
	}
	return mergetrain.Parse(out.String(), exit)
}

// mainScript writes the gate script as it is on origin/main to a temp file
// and returns its path. The file is not executable: runTrainScript runs it
// through bash. The project folder's checkout may be on an older
// commit (detached, or a branch the owner works on), and its copy of the
// script would then miss the fixes main has (V0.train-script-from-main).
// A failed fetch falls back to the origin/main this clone already has.
func mainScript(ctx context.Context, dir string) (string, error) {
	fetch := exec.CommandContext(ctx, "git", "fetch", "-q", "origin", "main")
	fetch.Dir = dir
	if out, err := fetch.CombinedOutput(); err != nil {
		log.Printf("merge train: fetch origin main in %s: %v: %s (using the origin/main it has)", dir, err, bytes.TrimSpace(out))
	}
	show := exec.CommandContext(ctx, "git", "show", "origin/main:"+mergetrain.Script)
	show.Dir = dir
	var stderr bytes.Buffer
	show.Stderr = &stderr
	body, err := show.Output()
	if err != nil {
		return "", fmt.Errorf("read %s from origin/main: %v: %s", mergetrain.Script, err, bytes.TrimSpace(stderr.Bytes()))
	}
	f, err := os.CreateTemp("", "fyr-merge-queue-*.sh")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(body); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// TrainLoop looks for a pile-up every TrainEvery and runs one train at a
// time; between, it lets auto-merge follow the passed trains' order.
func (e *Engine) TrainLoop(ctx context.Context) {
	t := time.NewTicker(TrainEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.TrainOnce(ctx)
		}
	}
}

// TrainOnce runs the first pile-up it finds as a train, to its end.
func (e *Engine) TrainOnce(ctx context.Context) {
	if e.allFrozen() { // V0.freeze-all: no train starts; one that runs ends as it would
		return
	}
	e.nudgeTrainOrder()
	cands, dirs := e.trainCandidates()
	e.train.mu.Lock()
	seen := maps.Clone(e.train.seen)
	hold := maps.Clone(e.train.hold)
	e.train.mu.Unlock()
	for _, repo := range slices.Sorted(maps.Keys(cands)) {
		dir := dirs[repo]
		if dir == "" || time.Now().Before(hold[repo]) {
			continue
		}
		ms := mergetrain.Form(cands[repo], func(m mergetrain.Member) bool { return seen[m.Key()] })
		if ms == nil {
			continue
		}
		e.runTrain(ctx, repo, dir, ms)
		return
	}
}

// trainCandidates are, by repo, the open PRs with an open merge ask on
// their current head and pending checks, and each repo's checkout that
// holds the gate script.
func (e *Engine) trainCandidates() (map[string][]mergetrain.Member, map[string]string) {
	cands := map[string][]mergetrain.Member{}
	var folders []string
	e.mu.Lock()
	for _, p := range e.projects {
		if p.Folder != "" {
			folders = append(folders, p.Folder)
		}
	}
	for _, t := range e.threads {
		if t.ArchivedAt != nil {
			continue
		}
		// A merge ask whose checks are pending is held (V0.112, HeldAsks).
		for _, d := range slices.Concat(t.HeldAsks, t.Decisions) {
			if d.Kind != core.DecisionEffect || d.Effect == nil || d.Effect.Action != core.FyrMerge {
				continue
			}
			url, _ := d.Effect.Args["pr"].(string)
			head, _ := d.Effect.Args["head"].(string)
			for i := range t.Changes {
				c := &t.Changes[i]
				// A stacked PR lands on its parent, not main: the train's
				// status would not hold for it (V0.merge-queue (4)).
				if c.PR == nil || c.PR.URL != url || c.Phase.Ended() || c.PR.State != core.PROpen || c.PR.Stacked ||
					!core.SameHead(c.PR.Head, head) {
					continue
				}
				repo := core.RepoKey(c.PR.Repo)
				if repo == "" {
					continue
				}
				m := mergetrain.Member{PR: url, Number: c.PR.Number, Head: c.PR.Head, Thread: t.ID, AskedAt: d.CreatedAt}
				switch {
				case c.PR.Checks == core.ChecksPending:
				case e.autoMerge[repo] && core.CIStale(c) != "" && core.SensitiveWhy(c) == "" && e.trainVouchLocked(c) == "":
					// V0.fresh-ci: green on an older main; auto-merge waits for
					// a green on current main, which the next train gives it.
					m.Main = c.PR.Main
					if m.Main == "" {
						m.Main = "unread"
					}
				default:
					continue
				}
				cands[repo] = append(cands[repo], m)
			}
		}
	}
	e.mu.Unlock()
	dirs := map[string]string{}
	for _, f := range folders {
		if repo := e.trainRepoOf(f); repo != "" && dirs[repo] == "" {
			dirs[repo] = f
		}
	}
	return cands, dirs
}

// trainRepoOf is the GitHub repo (owner/name) of a project folder that is a
// clone whose origin/main holds the gate script, else "". Cached per folder.
// It checks origin/main, not the working tree, because origin/main's script
// is what runTrainScript runs (V0.train-script-from-main): a checkout on an
// old commit or another branch neither hides nor adds a repo's train.
func (e *Engine) trainRepoOf(folder string) string {
	e.train.mu.Lock()
	repo, ok := e.train.repos[folder]
	e.train.mu.Unlock()
	if ok {
		return repo
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "git", "-C", folder, "cat-file", "-e", "origin/main:"+mergetrain.Script).Run() == nil {
		out, err := exec.CommandContext(ctx, "git", "-C", folder, "remote", "get-url", "origin").Output()
		if r, ok := strings.CutPrefix(gitwt.NormalizeRemote(string(out)), "github.com/"); err == nil && ok {
			repo = core.RepoKey(r)
		}
	}
	e.train.mu.Lock()
	if e.train.repos == nil {
		e.train.repos = map[string]string{}
	}
	e.train.repos[folder] = repo
	e.train.mu.Unlock()
	return repo
}

// runTrain runs one train to its end: the whole train, then halves of a red
// one until the member that breaks it is found.
func (e *Engine) runTrain(ctx context.Context, repo, dir string, ms []mergetrain.Member) {
	now := time.Now()
	tr := &Train{Repo: repo, Name: mergetrain.Name(ms), Members: ms, State: TrainWaiting, Started: now, Updated: now}
	e.setTrain(tr, false)
	defer e.setTrain(tr, true)
	edit := func(f func()) { e.editTrain(f) }
	list := mergetrain.List(mergetrain.Numbers(ms))
	e.tellTrain(ms, core.CondPending, fmt.Sprintf("in merge train %s (%s): do not push to catch up with main. Fyr posts this PR's CI (local/test) when the train passes, and tells you if it breaks", tr.Name, list))

	// One heavy slot for the whole train (SPEC 8.2); the script also holds
	// the host's gate lock.
	if e.Slots != nil {
		release, err := e.Slots.Wait(ctx, "train:"+repo, "test")
		if err != nil {
			e.trainError(tr, ms, "stopped while waiting for a heavy slot", "")
			return
		}
		defer release()
	}
	gate := e.TrainGate
	if gate == nil {
		gate = runTrainScript
	}
	run := func(part []mergetrain.Member) mergetrain.Result {
		edit(func() { tr.Runs++ })
		r := gate(ctx, dir, mergetrain.Numbers(part))
		what := mergetrain.List(mergetrain.Numbers(part))
		if len(part) == 0 {
			what = "main alone"
		}
		log.Printf("merge train %s: %s → ok=%v left=%v err=%v", tr.Name, what, r.OK, r.Left, r.Err)
		if !r.OK || r.Err != nil {
			// The reason, so a red run is not a bare ok=false (V0.train-main-baseline).
			log.Printf("merge train %s: %s: the gate's last lines:\n%s", tr.Name, what, lastLines(r.Tail, 20))
		}
		return r
	}

	edit(func() { tr.State = TrainTesting })
	res := run(ms)
	edit(func() { tr.Main = res.Main })
	if res.Err != nil {
		e.trainError(tr, ms, res.Err.Error(), res.Tail)
		return
	}
	var in []mergetrain.Member
	for _, m := range ms {
		if _, skip := res.Skipped[m.Number]; skip {
			e.tellTrain([]mergetrain.Member{m}, "", "") // not tested, not to blame
			continue
		}
		if slices.Contains(res.Left, m.Number) {
			edit(func() { tr.Left = append(tr.Left, m.Number) })
			if m.Main != "" {
				e.markSeen(m) // V0.fresh-ci: a stale green that conflicts waits for a push or a new main
			}
			e.tellTrainConflict(m, fmt.Sprintf("conflicts with main or with an earlier PR of merge train %s, so the train left it out: rebase on main after %s lands", tr.Name, tr.Name))
			continue
		}
		in = append(in, m)
	}
	if res.NoneMerged || len(in) == 0 {
		edit(func() { tr.State, tr.Note = TrainBroke, "no PR merged cleanly" })
		return
	}
	if res.OK {
		e.trainPassed(ctx, tr, in)
		edit(func() { tr.State = TrainPassed })
		return
	}

	edit(func() { tr.State = TrainBisecting })
	b := mergetrain.NewBisect(len(in))
	for !b.Done() {
		k := b.Next()
		r := run(in[:k])
		if r.Err != nil {
			e.trainError(tr, in, r.Err.Error(), r.Tail)
			return
		}
		b.Record(k, r.OK)
		if r.Main != "" {
			edit(func() { tr.Main = r.Main })
		}
		if r.OK {
			e.trainPassed(ctx, tr, in[:k])
		}
	}
	// Bisect takes main alone to pass. When even the first member alone
	// fails, test that, or a gate that is red on main (or cannot run on this
	// host) would be blamed on the first PR (V0.train-main-baseline).
	if b.Culprit() == 0 {
		r := run(nil)
		if r.Err != nil {
			e.trainError(tr, in, r.Err.Error(), r.Tail)
			return
		}
		if !r.OK {
			e.train.mu.Lock()
			if e.train.hold == nil {
				e.train.hold = map[string]time.Time{}
			}
			e.train.hold[repo] = time.Now().Add(TrainMainRedHold)
			e.train.mu.Unlock()
			e.trainError(tr, in, fmt.Sprintf("the gate fails on main itself, or could not run on this host: no PR is to blame. No train for %v", TrainMainRedHold), r.Tail)
			return
		}
	}
	bad := in[b.Culprit()]
	prefix := mergetrain.List(mergetrain.Numbers(in[:b.Culprit()+1]))
	edit(func() { tr.State, tr.Culprit, tr.Note = TrainBroke, bad.Number, "main + "+prefix+" fails the gate" })
	e.markSeen(bad)
	e.tellTrain([]mergetrain.Member{bad}, core.CondFail, fmt.Sprintf("breaks merge train %s: main + %s fails the gate, and the train without this PR passes. Run the gate on your branch rebased on main, and fix it", tr.Name, prefix))
	// The members after it were not tested: they join the next train.
	e.tellTrain(in[b.Culprit()+1:], "", "")
}

// trainPassed: the script posted local/test on each unmoved head. Each member
// is told, then (never before) its own redundant runner jobs are cancelled.
func (e *Engine) trainPassed(ctx context.Context, tr *Train, ms []mergetrain.Member) {
	var order string
	e.editTrain(func() {
		for _, m := range ms {
			if !slices.Contains(tr.Passed, m.Number) {
				tr.Passed = append(tr.Passed, m.Number)
			}
		}
		order = mergetrain.List(tr.Passed)
	})
	for _, m := range ms {
		e.markSeen(m)
	}
	e.setTrainOrder(tr)
	e.tellTrain(ms, core.CondOK, fmt.Sprintf("passed in merge train %s; its CI is the local/test the train posted. The PRs merge in train order: %s", tr.Name, order))
	for _, m := range ms {
		e.cancelRedundantRuns(ctx, tr.Repo, m)
	}
}

// cancelRedundantRuns cancels the runner jobs of m's head that are queued or
// running, only when Fyr reads a green local/test on that head (a cancelled
// test without one fails the PR, V0.merge-queue).
func (e *Engine) cancelRedundantRuns(ctx context.Context, repo string, m mergetrain.Member) {
	gh := e.TrainGh
	if gh == nil {
		return
	}
	out, err := gh(ctx, "api", fmt.Sprintf("repos/%s/commits/%s/status", repo, m.Head),
		"--jq", `.statuses[] | select(.context=="local/test") | .state`)
	if err != nil || strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]) != "success" {
		log.Printf("merge train: #%d %s has no green local/test; its runner jobs stay", m.Number, m.Head)
		return
	}
	out, err = gh(ctx, "api", fmt.Sprintf("repos/%s/actions/runs?head_sha=%s&event=pull_request&per_page=20", repo, m.Head),
		"--jq", `.workflow_runs[] | select(.status=="queued" or .status=="in_progress" or .status=="waiting" or .status=="pending" or .status=="requested") | .id`)
	if err != nil {
		log.Printf("merge train: #%d: list runs: %v", m.Number, err)
		return
	}
	for _, id := range strings.Fields(string(out)) {
		if _, err := gh(ctx, "api", "-X", "POST", fmt.Sprintf("repos/%s/actions/runs/%s/cancel", repo, id)); err != nil {
			log.Printf("merge train: #%d: cancel run %s: %v", m.Number, id, err)
		}
		select { // serialize writes (content-creation limits)
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// noteTail is the gate's last three non-empty lines on one line, at most
// 300 bytes from the end: the Note is shown as one line.
func noteTail(s string) string {
	var ls []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			ls = append(ls, l)
		}
	}
	t := strings.Join(ls[max(0, len(ls)-3):], " | ")
	if len(t) > 300 {
		t = "…" + strings.ToValidUTF8(t[len(t)-300:], "")
	}
	return t
}

// lastLines is the last n lines of s.
func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(ls[max(0, len(ls)-n):], "\n")
}

// trainError ends the train in error. The Note carries the gate's last lines
// (tail, its output), so the owner sees why without daemon.log
// (V0.train-script-from-main).
func (e *Engine) trainError(tr *Train, ms []mergetrain.Member, why, tail string) {
	if t := noteTail(tail); t != "" {
		why += ". The gate's last lines: " + t
	}
	e.editTrain(func() { tr.State, tr.Note = TrainError, why })
	e.tellTrain(ms, "", "")
}

func (e *Engine) markSeen(m mergetrain.Member) {
	e.train.mu.Lock()
	if e.train.seen == nil {
		e.train.seen = map[string]bool{}
	}
	e.train.seen[m.Key()] = true
	e.train.mu.Unlock()
}

// tellTrain sets the train condition of each member's change; status ""
// drops it.
func (e *Engine) tellTrain(ms []mergetrain.Member, st core.CondStatus, why string) {
	for _, m := range ms {
		in := core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindTrainObserved, Thread: m.Thread,
			Args: core.TrainObservedArgs{PR: m.PR, Head: m.Head, Status: st, Reason: why}}
		if _, err := e.Apply(in); err != nil {
			log.Printf("merge train: tell #%d: %v", m.Number, err)
		}
	}
}

// tellTrainConflict tells m's change that the train left it out for a
// conflict, which wakes its agent at most once per head (V0.train-notice-wake).
func (e *Engine) tellTrainConflict(m mergetrain.Member, why string) {
	in := core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindTrainObserved, Thread: m.Thread,
		Args: core.TrainObservedArgs{PR: m.PR, Head: m.Head, Status: core.CondFail, Reason: why, Conflict: true}}
	if _, err := e.Apply(in); err != nil {
		log.Printf("merge train: tell #%d: %v", m.Number, err)
	}
}

// editTrain changes the running train under the train lock and sends it.
func (e *Engine) editTrain(f func()) {
	e.train.mu.Lock()
	f()
	if e.train.cur != nil {
		e.train.cur.Updated = time.Now()
	}
	e.train.mu.Unlock()
	e.sendTrains()
}

func (e *Engine) sendTrains() {
	if e.Hub != nil {
		e.Hub.Send(stream.FrameTrains, map[string]any{"trains": e.TrainState()}) // an object: a front adds its host
	}
}

// setTrain records tr as the running train, or as ended, and sends it.
func (e *Engine) setTrain(tr *Train, ended bool) {
	e.train.mu.Lock()
	tr.Updated = time.Now()
	if ended {
		e.train.cur = nil
		if e.train.last == nil {
			e.train.last = map[string]*Train{}
		}
		e.train.last[tr.Repo] = tr
	} else {
		e.train.cur = tr
	}
	e.train.mu.Unlock()
	e.sendTrains()
}

// TrainShown is how long an ended train stays on the fronts.
const TrainShown = 2 * time.Hour

// TrainState is what the fronts show: the running train, then the ended ones
// that ended within TrainShown and still have a member open on the head the
// train tested (V0.train-home): once every member merged, closed or moved on,
// the train has nothing left to say.
func (e *Engine) TrainState() []Train {
	e.train.mu.Lock()
	var out, ended []Train
	if e.train.cur != nil {
		out = append(out, cloneTrain(e.train.cur))
	}
	for _, repo := range slices.Sorted(maps.Keys(e.train.last)) {
		t := e.train.last[repo]
		if time.Since(t.Updated) < TrainShown && (e.train.cur == nil || e.train.cur.Repo != repo) {
			ended = append(ended, cloneTrain(t))
		}
	}
	e.train.mu.Unlock()
	if len(ended) == 0 {
		return out
	}
	// e.mu after the train lock is released: train.mu is never taken under e.mu.
	e.mu.Lock()
	for _, t := range ended {
		if slices.ContainsFunc(t.Members, e.memberOpenLocked) {
			out = append(out, t)
		}
	}
	e.mu.Unlock()
	return out
}

// memberOpenLocked reports that m's PR is still open on the head the train
// tested. Call it with e.mu held.
func (e *Engine) memberOpenLocked(m mergetrain.Member) bool {
	t := e.threads[m.Thread]
	if t == nil {
		return false
	}
	for i := range t.Changes {
		if x := t.Changes[i].PR; x != nil && x.URL == m.PR {
			return x.State == core.PROpen && core.SameHead(x.Head, m.Head)
		}
	}
	return false
}

func cloneTrain(t *Train) Train {
	c := *t
	c.Members, c.Passed, c.Left = slices.Clone(t.Members), slices.Clone(t.Passed), slices.Clone(t.Left)
	return c
}

// setTrainOrder publishes tr's passed members as its repo's merge order.
func (e *Engine) setTrainOrder(tr *Train) {
	next := map[string]trainOrder{}
	if p := e.train.order.Load(); p != nil {
		next = maps.Clone(*p)
	}
	var ms []mergetrain.Member
	e.train.mu.Lock()
	defer e.train.mu.Unlock()
	for _, n := range tr.Passed {
		for _, m := range tr.Members {
			if m.Number == n {
				ms = append(ms, m)
			}
		}
	}
	next[tr.Repo] = trainOrder{Main: tr.Main, Members: ms}
	e.train.order.Store(&next)
}

// trainHoldsLocked reports that auto-merge must wait with the merge ask d of
// t: its PR passed in a train and an earlier member of that train is still
// open on the head the train tested, with its merge ask open. Call it with
// e.mu held; it takes no other lock.
func (e *Engine) trainHoldsLocked(repo string, d core.Decision) bool {
	p := e.train.order.Load()
	if p == nil || d.Effect == nil {
		return false
	}
	url, _ := d.Effect.Args["pr"].(string)
	order := (*p)[core.RepoKey(repo)].Members
	at := slices.IndexFunc(order, func(m mergetrain.Member) bool { return m.PR == url })
	for _, m := range order[:max(at, 0)] {
		if e.mergeAskOpenLocked(m) {
			return true
		}
	}
	return false
}

// mergeAskOpenLocked: m's PR is open on the head the train tested and has
// an open merge ask. Call it with e.mu held.
func (e *Engine) mergeAskOpenLocked(m mergetrain.Member) bool {
	t := e.threads[m.Thread]
	if t == nil {
		return false
	}
	open := false
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.PR != nil && c.PR.URL == m.PR {
			open = c.PR.State == core.PROpen && core.SameHead(c.PR.Head, m.Head)
		}
	}
	if !open {
		return false
	}
	for _, d := range slices.Concat(t.HeldAsks, t.Decisions) {
		if d.Kind == core.DecisionEffect && d.Effect != nil && d.Effect.Action == core.FyrMerge && d.Effect.Args["pr"] == m.PR {
			return true
		}
	}
	return false
}

// nudgeTrainOrder runs auto-merge again on the threads of the trains' passed
// members: a member it held may go now that the one before it merged.
func (e *Engine) nudgeTrainOrder() {
	p := e.train.order.Load()
	if p == nil {
		return
	}
	var ids []string
	for _, o := range *p {
		for _, m := range o.Members {
			if !slices.Contains(ids, m.Thread) {
				ids = append(ids, m.Thread)
			}
		}
	}
	for _, id := range ids {
		e.autoApprove(id)
	}
}

// trainVouchLocked is the main on which the newest passed train of c's repo
// vouches for c's head (V0.fresh-ci), or "": c passed in that train on its
// current head, and main has moved since the train's build only by the
// merges of the members before c, so main + c is the tree the gate tested.
// It walks back from main through those members' merge commits (each one's
// first parent is main before it) to the train's main. Call it with e.mu
// held.
func (e *Engine) trainVouchLocked(c *core.Change) string {
	p := e.train.order.Load()
	if p == nil || c == nil || c.PR == nil || c.PR.Main == "" {
		return ""
	}
	o := (*p)[core.RepoKey(c.PR.Repo)]
	at := slices.IndexFunc(o.Members, func(m mergetrain.Member) bool { return m.PR == c.PR.URL })
	if o.Main == "" || at < 0 || !core.SameHead(c.PR.Head, o.Members[at].Head) {
		return ""
	}
	cur := c.PR.Main
	for range at + 1 {
		if core.SameHead(cur, o.Main) {
			return c.PR.Main
		}
		var parent string
		for _, m := range o.Members[:at] {
			if x := e.mergedPRLocked(m); x != nil && x.MergeSHA != "" && core.SameHead(cur, x.MergeSHA) {
				parent = x.MergeParent
			}
		}
		if parent == "" {
			return ""
		}
		cur = parent
	}
	if core.SameHead(cur, o.Main) {
		return c.PR.Main
	}
	return ""
}

// mergedPRLocked is m's PR when it merged, else nil. Call it with e.mu held.
func (e *Engine) mergedPRLocked(m mergetrain.Member) *core.PR {
	t := e.threads[m.Thread]
	if t == nil {
		return nil
	}
	for i := range t.Changes {
		if x := t.Changes[i].PR; x != nil && x.URL == m.PR && x.Merged() {
			return x
		}
	}
	return nil
}

// trainVouches are the train observations that vouch for the stale greens
// of t's merge asks (V0.fresh-ci). Call it with e.mu held.
func (e *Engine) trainVouchesLocked(t *core.Thread) []core.Input {
	var out []core.Input
	for _, d := range t.Decisions {
		if d.Effect == nil || d.Effect.Action != core.FyrMerge {
			continue
		}
		url, _ := d.Effect.Args["pr"].(string)
		for i := range t.Changes {
			c := &t.Changes[i]
			if c.PR == nil || c.PR.URL != url || c.Phase.Ended() || core.CIStale(c) == "" {
				continue
			}
			if main := e.trainVouchLocked(c); main != "" {
				out = append(out, core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindTrainObserved, Thread: t.ID,
					Args: core.TrainObservedArgs{PR: url, Head: c.PR.Head, Fresh: main}})
			}
		}
	}
	return out
}
