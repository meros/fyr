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
	"github.com/meros/fyr/internal/mergetrain"
	"github.com/meros/fyr/internal/proc"
	"github.com/meros/fyr/internal/stream"
)

// SPEC 8.4: when PRs pile up on one repo, Fyr tests them in
// one merge train with the repo's gate script, bisects a red train, tells each
// member's thread through the train condition, cancels the redundant runner
// jobs only after a green local/test, and lets auto-merge follow train order.

// TrainEvery is how often the host looks for a pile-up.
const TrainEvery = time.Minute

// TrainMainRedHold is how long a repo forms no train after its gate failed on
// main alone.
const TrainMainRedHold = 30 * time.Minute

// TrainGateTimeout bounds one run of the gate script.
const TrainGateTimeout = 90 * time.Minute

// TrainRepoNegativeTTL is how long trainRepoOf caches that a project folder's
// origin/main has no scripts/merge-queue.sh before re-checking, so a repo that
// adds the script is discovered without restarting fyrd.
const TrainRepoNegativeTTL = 10 * time.Minute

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
	// Main is the origin/main the gate built the train on.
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

// MergeTrain is the host's merge-train component: it
// owns its state, settings, and lock (trainMu) separately from Engine.mu, and
// reaches Engine only through trainHost. trainMu is never taken under Engine.mu
// and Engine.mu is never taken under trainMu; auto-merge reads trainOrder
// lock-free through the atomic pointer.
type MergeTrain struct {
	trainEngine trainHost
	// TrainGate runs a merge train's gate; nil runs the
	// repo's scripts/merge-queue.sh. The train reads a head's statuses and
	// cancels its redundant runner jobs through Forge.
	TrainGate TrainGateFunc

	trainMu       sync.Mutex
	trainCur      *Train               // the train running now
	trainLast     map[string]*Train    // by repo: the newest that ended
	trainSeen     map[string]bool      // members a train decided, by Member.Key
	trainRepos    map[string]string    // folder → owner/name (positive cache)
	trainRepoMiss map[string]time.Time // folder → when origin/main last lacked scripts/merge-queue.sh
	// trainHold is, by repo, when trains may start again after the gate failed
	// on main alone: no member was decided, so
	// without it the same train would run again each TrainEvery.
	trainHold map[string]time.Time
	// trainOrder is, by repo, the passed members of the newest train, in merge
	// order (auto-merge follows it), and the main it tested them on.
	trainOrder atomic.Pointer[map[string]trainOrder]

	// Stale-green branch updater for auto-merge repos without scripts/merge-queue.sh
	// (SPEC 8.4). branchMu never nests with Engine.mu or trainMu.
	branchMu    sync.Mutex
	branchSkip  map[string]bool // "pr@head@main": do not retry on this head and main
	branchTries map[string]int  // "pr@head@main": transient error count
	branchNudge chan struct{}
}

// trainHost is what MergeTrain asks of the engine. engineTrainHost adapts
// *Engine to it so MergeTrain never touches Engine.mu or Engine's maps
// directly.
type trainHost interface {
	allFrozen() bool
	updateComing() bool
	autoApprove(id string)
	Apply(in core.Input) (any, error)
	threadLocked(id string) *core.Thread
	candidates(vouch func(*core.Change) string) (cands map[string][]mergetrain.Member, folders []string)
	filterOpenEnded(ended []Train) []Train
	waitSlot(ctx context.Context, owner, class string) (func(), error)
	forge() Forge
	placed(ctx context.Context) context.Context
	sendTrains(trains []Train)
	branchUpdateState() (repos map[string]*branchRepoState, folders []string)
	kickPR(threadID string)
	now() time.Time
}

type engineTrainHost struct{ e *Engine }

func newMergeTrain(e *Engine) *MergeTrain {
	return &MergeTrain{
		trainEngine: engineTrainHost{e: e},
		branchNudge: make(chan struct{}, 1),
	}
}

func (h engineTrainHost) now() time.Time { return h.e.Now() }

func (h engineTrainHost) kickPR(threadID string) {
	if h.e.OnPR != nil {
		h.e.OnPR(threadID)
	}
}

func (h engineTrainHost) allFrozen() bool                     { return h.e.allFrozen() }
func (h engineTrainHost) updateComing() bool                  { return h.e.UpdateComing != nil && h.e.UpdateComing() }
func (h engineTrainHost) autoApprove(id string)               { h.e.autoApprove(id) }
func (h engineTrainHost) Apply(in core.Input) (any, error)    { return h.e.Apply(in) }
func (h engineTrainHost) threadLocked(id string) *core.Thread { return h.e.threads[id] }
func (h engineTrainHost) forge() Forge                        { return h.e.Forge }

func (h engineTrainHost) placed(ctx context.Context) context.Context { return h.e.Place.In(ctx) }

func (h engineTrainHost) waitSlot(ctx context.Context, owner, class string) (func(), error) {
	if h.e.Slots == nil {
		return func() {}, nil
	}
	return h.e.Slots.Wait(ctx, owner, class)
}

func (h engineTrainHost) sendTrains(trains []Train) {
	if h.e.Hub != nil {
		h.e.Hub.Send(stream.FrameTrains, map[string]any{"trains": trains}) // an object: a front adds its host
	}
}

func (h engineTrainHost) candidates(vouch func(*core.Change) string) (map[string][]mergetrain.Member, []string) {
	cands := map[string][]mergetrain.Member{}
	var folders []string
	e := h.e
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
		// A merge ask whose checks are pending is held (HeldAsks).
		for _, d := range slices.Concat(t.HeldAsks, t.Decisions) {
			if d.Kind != core.DecisionEffect || d.Effect == nil || d.Effect.Action != core.FyrMerge {
				continue
			}
			url, _ := d.Effect.Args["pr"].(string)
			head, _ := d.Effect.Args["head"].(string)
			for i := range t.Changes {
				c := &t.Changes[i]
				// A stacked PR lands on its parent, not main: the train's
				// status would not hold for it.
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
				case e.autoMerge[repo] && core.CIStale(c) != "" && core.SensitiveWhy(c) == "" && vouch(c) == "":
					// green on an older main; auto-merge waits for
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
	return cands, folders
}

func (h engineTrainHost) filterOpenEnded(ended []Train) []Train {
	e := h.e
	var out []Train
	e.mu.Lock()
	for _, t := range ended {
		if slices.ContainsFunc(t.Members, func(m mergetrain.Member) bool { return memberOpenLocked(e.threads[m.Thread], m) }) {
			out = append(out, t)
		}
	}
	e.mu.Unlock()
	return out
}

// memberOpenLocked reports that m's PR is still open on the head the train
// tested. Call it with Engine.mu held.
func memberOpenLocked(t *core.Thread, m mergetrain.Member) bool {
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

// trainOrder is a passed train's merge order and the main it was built on.
type trainOrder struct {
	Main    string
	Members []mergetrain.Member
}

// TrainGateFunc runs the gate on prs in dir; tests replace it.
type TrainGateFunc func(ctx context.Context, dir string, prs []int) mergetrain.Result

// runTrainScript is the default gate: the repo's scripts/merge-queue.sh. No
// PRs runs it on main alone (--main).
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
	// (golang/go#22315). bash only opens it to read.
	cmd := proc.Command(ctx, "bash", append([]string{script}, args...)...) // the time limit ends the tests it started too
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
// script would then miss the fixes main has.
// A failed fetch falls back to the origin/main this clone already has.
func mainScript(ctx context.Context, dir string) (string, error) {
	if err := fetchOriginMain(ctx, dir); err != nil {
		log.Printf("merge train: fetch origin main in %s: %v (using the origin/main it has)", dir, err)
	}
	body, err := originMainFile(ctx, dir, mergetrain.Script)
	if err != nil {
		return "", fmt.Errorf("read %s from origin/main: %v", mergetrain.Script, err)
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
// time; between, it lets auto-merge follow the passed trains' order, and runs
// the stale-branch updater in its own goroutine so a long train never delays
// branch updates on other repos.
func (m *MergeTrain) TrainLoop(ctx context.Context) {
	go m.branchUpdateLoop(ctx)
	t := time.NewTicker(TrainEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.TrainOnce(ctx)
		}
	}
}

// TrainOnce runs the first pile-up it finds as a train, to its end, and runs
// one pass of stale-branch updates for auto-merge repos without a merge train.
func (m *MergeTrain) TrainOnce(ctx context.Context) {
	if m.trainEngine.allFrozen() { // no train starts; one that runs ends as it would
		return
	}
	m.nudgeTrainOrder()
	m.updateStaleBranches(ctx)
	if m.trainEngine.updateComing() { // the update goes first; the PRs join a train after it
		return
	}
	cands, dirs := m.trainCandidates()
	m.trainMu.Lock()
	seen := maps.Clone(m.trainSeen)
	hold := maps.Clone(m.trainHold)
	m.trainMu.Unlock()
	for _, repo := range slices.Sorted(maps.Keys(cands)) {
		dir := dirs[repo]
		if dir == "" || time.Now().Before(hold[repo]) {
			continue
		}
		ms := mergetrain.Form(cands[repo], func(mem mergetrain.Member) bool { return seen[mem.Key()] })
		if ms == nil {
			continue
		}
		m.runTrain(ctx, repo, dir, ms)
		return
	}
}

// trainCandidates are, by repo, the open PRs with an open merge ask on
// their current head and pending checks, and each repo's checkout that
// holds the gate script.
func (m *MergeTrain) trainCandidates() (map[string][]mergetrain.Member, map[string]string) {
	cands, folders := m.trainEngine.candidates(m.trainVouchLocked)
	dirs := map[string]string{}
	for _, f := range folders {
		if repo := m.trainRepoOf(f); repo != "" && dirs[repo] == "" {
			dirs[repo] = f
		}
	}
	return cands, dirs
}

func (m *MergeTrain) now() time.Time {
	if m.trainEngine != nil {
		return m.trainEngine.now()
	}
	return time.Now()
}

// trainRepoOf is the GitHub repo (owner/name) of a project folder that is a
// clone whose origin/main holds the gate script, else "". Positive results are
// cached per folder; negative results expire after TrainRepoNegativeTTL so a
// repo that adds scripts/merge-queue.sh is discovered without restarting fyrd.
// It checks origin/main, not the working tree, because origin/main's script
// is what runTrainScript runs: a checkout on an
// old commit or another branch neither hides nor adds a repo's train.
func (m *MergeTrain) trainRepoOf(folder string) string {
	now := m.now()
	m.trainMu.Lock()
	if repo, ok := m.trainRepos[folder]; ok && repo != "" {
		m.trainMu.Unlock()
		return repo
	}
	if at, ok := m.trainRepoMiss[folder]; ok && now.Sub(at) < TrainRepoNegativeTTL {
		m.trainMu.Unlock()
		return ""
	}
	m.trainMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var repo string
	if r, ok := strings.CutPrefix(originRepo(ctx, folder, mergetrain.Script), "github.com/"); ok {
		repo = core.RepoKey(r)
	}
	m.trainMu.Lock()
	if repo != "" {
		if m.trainRepos == nil {
			m.trainRepos = map[string]string{}
		}
		m.trainRepos[folder] = repo
		delete(m.trainRepoMiss, folder)
	} else {
		if m.trainRepoMiss == nil {
			m.trainRepoMiss = map[string]time.Time{}
		}
		m.trainRepoMiss[folder] = now
	}
	m.trainMu.Unlock()
	return repo
}

// runTrain runs one train to its end: the whole train, then halves of a red
// one until the member that breaks it is found.
func (m *MergeTrain) runTrain(ctx context.Context, repo, dir string, ms []mergetrain.Member) {
	now := time.Now()
	tr := &Train{Repo: repo, Name: mergetrain.Name(ms), Members: ms, State: TrainWaiting, Started: now, Updated: now}
	m.setTrain(tr, false)
	defer m.setTrain(tr, true)
	edit := func(f func()) { m.editTrain(f) }
	list := mergetrain.List(mergetrain.Numbers(ms))
	m.tellTrain(ms, core.CondPending, fmt.Sprintf("in merge train %s (%s): do not push to catch up with main. Fyr posts this PR's CI (local/test) when the train passes, and tells you if it breaks", tr.Name, list))

	// One heavy slot for the whole train (SPEC 8.2); the script also holds
	// the host's gate lock.
	release, err := m.trainEngine.waitSlot(ctx, "train:"+repo, "test")
	if err != nil {
		m.trainError(tr, ms, "stopped while waiting for a heavy slot", "")
		return
	}
	defer release()
	gate := m.TrainGate
	if gate == nil {
		gate = runTrainScript
	}
	run := func(part []mergetrain.Member) mergetrain.Result {
		edit(func() { tr.Runs++ })
		r := gate(m.trainEngine.placed(ctx), dir, mergetrain.Numbers(part))
		what := mergetrain.List(mergetrain.Numbers(part))
		if len(part) == 0 {
			what = "main alone"
		}
		log.Printf("merge train %s: %s → ok=%v left=%v err=%v", tr.Name, what, r.OK, r.Left, r.Err)
		if !r.OK || r.Err != nil {
			// The reason, so a red run is not a bare ok=false.
			log.Printf("merge train %s: %s: the gate's last lines:\n%s", tr.Name, what, lastLines(r.Tail, 20))
		}
		return r
	}

	edit(func() { tr.State = TrainTesting })
	res := run(ms)
	edit(func() { tr.Main = res.Main })
	if res.Err != nil {
		m.trainError(tr, ms, res.Err.Error(), res.Tail)
		return
	}
	var in []mergetrain.Member
	for _, mem := range ms {
		if _, skip := res.Skipped[mem.Number]; skip {
			m.tellTrain([]mergetrain.Member{mem}, "", "") // not tested, not to blame
			continue
		}
		if slices.Contains(res.Left, mem.Number) {
			edit(func() { tr.Left = append(tr.Left, mem.Number) })
			if mem.Main != "" {
				m.markSeen(mem) // a stale green that conflicts waits for a push or a new main
			}
			m.tellTrainConflict(mem, fmt.Sprintf("conflicts with main or with an earlier PR of merge train %s, so the train left it out: rebase on main after %s lands", tr.Name, tr.Name))
			continue
		}
		in = append(in, mem)
	}
	if res.NoneMerged || len(in) == 0 {
		edit(func() { tr.State, tr.Note = TrainBroke, "no PR merged cleanly" })
		return
	}
	if res.OK {
		m.trainPassed(ctx, tr, in, res.Covers)
		edit(func() { tr.State = TrainPassed })
		return
	}

	edit(func() { tr.State = TrainBisecting })
	b := mergetrain.NewBisect(len(in))
	for !b.Done() {
		k := b.Next()
		r := run(in[:k])
		if r.Err != nil {
			m.trainError(tr, in, r.Err.Error(), r.Tail)
			return
		}
		b.Record(k, r.OK)
		if r.Main != "" {
			edit(func() { tr.Main = r.Main })
		}
		if r.OK {
			m.trainPassed(ctx, tr, in[:k], r.Covers)
		}
	}
	// Bisect takes main alone to pass. When even the first member alone
	// fails, test that, or a gate that is red on main (or cannot run on this
	// host) would be blamed on the first PR.
	if b.Culprit() == 0 {
		r := run(nil)
		if r.Err != nil {
			m.trainError(tr, in, r.Err.Error(), r.Tail)
			return
		}
		if !r.OK {
			m.trainMu.Lock()
			if m.trainHold == nil {
				m.trainHold = map[string]time.Time{}
			}
			m.trainHold[repo] = time.Now().Add(TrainMainRedHold)
			m.trainMu.Unlock()
			m.trainError(tr, in, fmt.Sprintf("the gate fails on main itself, or could not run on this host: no PR is to blame. No train for %v", TrainMainRedHold), r.Tail)
			return
		}
	}
	bad := in[b.Culprit()]
	prefix := mergetrain.List(mergetrain.Numbers(in[:b.Culprit()+1]))
	edit(func() { tr.State, tr.Culprit, tr.Note = TrainBroke, bad.Number, "main + "+prefix+" fails the gate" })
	m.markSeen(bad)
	m.tellTrain([]mergetrain.Member{bad}, core.CondFail, fmt.Sprintf("breaks merge train %s: main + %s fails the gate, and the train without this PR passes. Run the gate on your branch rebased on main, and fix it", tr.Name, prefix))
	// The members after it were not tested: they join the next train.
	m.tellTrain(in[b.Culprit()+1:], "", "")
}

// trainPassed: the script posted local/test on each unmoved head. Each member
// is told, then (never before) its runs of the workflows the gate covers are
// cancelled.
func (m *MergeTrain) trainPassed(ctx context.Context, tr *Train, ms []mergetrain.Member, covers []string) {
	var order string
	m.editTrain(func() {
		for _, mem := range ms {
			if !slices.Contains(tr.Passed, mem.Number) {
				tr.Passed = append(tr.Passed, mem.Number)
			}
		}
		order = mergetrain.List(tr.Passed)
	})
	for _, mem := range ms {
		m.markSeen(mem)
	}
	m.setTrainOrder(tr)
	m.tellTrain(ms, core.CondOK, fmt.Sprintf("passed in merge train %s; its CI is the local/test the train posted. The PRs merge in train order: %s", tr.Name, order))
	for _, mem := range ms {
		m.cancelRedundantRuns(ctx, tr.Repo, mem, covers)
	}
}

// cancelRedundantRuns cancels the runs of mem's head that are queued or
// running and belong to a workflow the gate covers, only when Fyr reads a
// green local/test on that head. It records them first (CoverRuns), so what
// it cancels is what no longer counts, and no read of the checks between the
// two takes a cancel for a failure. A workflow the gate does not name keeps
// running and counts (V0.train-covered-runs).
func (m *MergeTrain) cancelRedundantRuns(ctx context.Context, repo string, mem mergetrain.Member, covers []string) {
	f := m.trainEngine.forge()
	if f == nil || len(covers) == 0 {
		return
	}
	if st, err := f.CommitStatus(ctx, repo, mem.Head, "local/test"); err != nil || st != "success" {
		log.Printf("merge train: #%d %s has no green local/test; its runner jobs stay", mem.Number, mem.Head)
		return
	}
	ids, err := f.ActiveRuns(ctx, repo, mem.Head, covers)
	if err != nil {
		log.Printf("merge train: #%d: list runs: %v", mem.Number, err)
		return
	}
	if len(ids) == 0 {
		return
	}
	if err := f.CoverRuns(repo, ids); err != nil {
		log.Printf("merge train: #%d: record runs %v: %v; they stay", mem.Number, ids, err)
		return
	}
	for _, id := range ids {
		if err := f.CancelRun(ctx, repo, id); err != nil {
			log.Printf("merge train: #%d: cancel run %s: %v", mem.Number, id, err)
		} else {
			log.Printf("merge train: #%d: cancelled run %s of %s: the train's local/test stands in for it", mem.Number, id, mem.Head)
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
// (tail, its output), so the owner sees why without daemon.log.
func (m *MergeTrain) trainError(tr *Train, ms []mergetrain.Member, why, tail string) {
	if t := noteTail(tail); t != "" {
		why += ". The gate's last lines: " + t
	}
	m.editTrain(func() { tr.State, tr.Note = TrainError, why })
	m.tellTrain(ms, "", "")
}

func (m *MergeTrain) markSeen(mem mergetrain.Member) {
	m.trainMu.Lock()
	if m.trainSeen == nil {
		m.trainSeen = map[string]bool{}
	}
	m.trainSeen[mem.Key()] = true
	m.trainMu.Unlock()
}

// tellTrain sets the train condition of each member's change; status ""
// drops it.
func (m *MergeTrain) tellTrain(ms []mergetrain.Member, st core.CondStatus, why string) {
	for _, mem := range ms {
		in := core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindTrainObserved, Thread: mem.Thread,
			Args: core.TrainObservedArgs{PR: mem.PR, Head: mem.Head, Status: st, Reason: why}}
		if _, err := m.trainEngine.Apply(in); err != nil {
			log.Printf("merge train: tell #%d: %v", mem.Number, err)
		}
	}
}

// tellTrainConflict tells mem's change that the train left it out for a
// conflict, which wakes its agent at most once per head.
func (m *MergeTrain) tellTrainConflict(mem mergetrain.Member, why string) {
	in := core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindTrainObserved, Thread: mem.Thread,
		Args: core.TrainObservedArgs{PR: mem.PR, Head: mem.Head, Status: core.CondFail, Reason: why, Conflict: true}}
	if _, err := m.trainEngine.Apply(in); err != nil {
		log.Printf("merge train: tell #%d: %v", mem.Number, err)
	}
}

// editTrain changes the running train under the train lock and sends it.
func (m *MergeTrain) editTrain(f func()) {
	m.trainMu.Lock()
	f()
	if m.trainCur != nil {
		m.trainCur.Updated = time.Now()
	}
	m.trainMu.Unlock()
	m.sendTrains()
}

func (m *MergeTrain) sendTrains() {
	m.trainEngine.sendTrains(m.TrainState())
}

// setTrain records tr as the running train, or as ended, and sends it.
func (m *MergeTrain) setTrain(tr *Train, ended bool) {
	m.trainMu.Lock()
	tr.Updated = time.Now()
	if ended {
		m.trainCur = nil
		if m.trainLast == nil {
			m.trainLast = map[string]*Train{}
		}
		m.trainLast[tr.Repo] = tr
	} else {
		m.trainCur = tr
	}
	m.trainMu.Unlock()
	m.sendTrains()
}

// TrainShown is how long an ended train stays on the fronts.
const TrainShown = 2 * time.Hour

// TrainState is what the fronts show: the running train, then the ended ones
// that ended within TrainShown and still have a member open on the head the
// train tested: once every member merged, closed or moved on,
// the train has nothing left to say.
func (m *MergeTrain) TrainState() []Train {
	m.trainMu.Lock()
	var out, ended []Train
	if m.trainCur != nil {
		out = append(out, cloneTrain(m.trainCur))
	}
	for _, repo := range slices.Sorted(maps.Keys(m.trainLast)) {
		t := m.trainLast[repo]
		if time.Since(t.Updated) < TrainShown && (m.trainCur == nil || m.trainCur.Repo != repo) {
			ended = append(ended, cloneTrain(t))
		}
	}
	m.trainMu.Unlock()
	if len(ended) == 0 || m.trainEngine == nil {
		return out
	}
	// Engine.mu after trainMu is released: trainMu is never taken under Engine.mu.
	return append(out, m.trainEngine.filterOpenEnded(ended)...)
}

func cloneTrain(t *Train) Train {
	c := *t
	c.Members, c.Passed, c.Left = slices.Clone(t.Members), slices.Clone(t.Passed), slices.Clone(t.Left)
	return c
}

// setTrainOrder publishes tr's passed members as its repo's merge order.
func (m *MergeTrain) setTrainOrder(tr *Train) {
	next := map[string]trainOrder{}
	if p := m.trainOrder.Load(); p != nil {
		next = maps.Clone(*p)
	}
	var ms []mergetrain.Member
	m.trainMu.Lock()
	defer m.trainMu.Unlock()
	for _, n := range tr.Passed {
		for _, mem := range tr.Members {
			if mem.Number == n {
				ms = append(ms, mem)
			}
		}
	}
	next[tr.Repo] = trainOrder{Main: tr.Main, Members: ms}
	m.trainOrder.Store(&next)
}

// trainHoldsLocked reports that auto-merge must wait with the merge ask d:
// its PR passed in a train and an earlier member of that train is still
// open on the head the train tested, with its merge ask open. Call it with
// Engine.mu held; it takes no other lock.
func (m *MergeTrain) trainHoldsLocked(repo string, d core.Decision) bool {
	p := m.trainOrder.Load()
	if p == nil || d.Effect == nil {
		return false
	}
	url, _ := d.Effect.Args["pr"].(string)
	order := (*p)[core.RepoKey(repo)].Members
	at := slices.IndexFunc(order, func(mem mergetrain.Member) bool { return mem.PR == url })
	for _, mem := range order[:max(at, 0)] {
		if m.mergeAskOpenLocked(mem) {
			return true
		}
	}
	return false
}

// mergeAskOpenLocked: mem's PR is open on the head the train tested and has
// an open merge ask. Call it with Engine.mu held.
func (m *MergeTrain) mergeAskOpenLocked(mem mergetrain.Member) bool {
	t := m.trainEngine.threadLocked(mem.Thread)
	if t == nil {
		return false
	}
	open := false
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.PR != nil && c.PR.URL == mem.PR {
			open = c.PR.State == core.PROpen && core.SameHead(c.PR.Head, mem.Head)
		}
	}
	if !open {
		return false
	}
	for _, d := range slices.Concat(t.HeldAsks, t.Decisions) {
		if d.Kind == core.DecisionEffect && d.Effect != nil && d.Effect.Action == core.FyrMerge && d.Effect.Args["pr"] == mem.PR {
			return true
		}
	}
	return false
}

// nudgeTrainOrder runs auto-merge again on the threads of the trains' passed
// members: a member it held may go now that the one before it merged.
func (m *MergeTrain) nudgeTrainOrder() {
	p := m.trainOrder.Load()
	if p == nil {
		return
	}
	var ids []string
	for _, o := range *p {
		for _, mem := range o.Members {
			if !slices.Contains(ids, mem.Thread) {
				ids = append(ids, mem.Thread)
			}
		}
	}
	for _, id := range ids {
		m.trainEngine.autoApprove(id)
	}
}

// trainVouchLocked is the main on which the newest passed train of c's repo
// vouches for c's head, or "": c passed in that train on its
// current head, and main has moved since the train's build only by the
// merges of the members before c, so main + c is the tree the gate tested.
// It walks back from main through those members' merge commits (each one's
// first parent is main before it) to the train's main. Call it with Engine.mu
// held.
func (m *MergeTrain) trainVouchLocked(c *core.Change) string {
	p := m.trainOrder.Load()
	if p == nil || c == nil || c.PR == nil || c.PR.Main == "" {
		return ""
	}
	o := (*p)[core.RepoKey(c.PR.Repo)]
	at := slices.IndexFunc(o.Members, func(mem mergetrain.Member) bool { return mem.PR == c.PR.URL })
	if o.Main == "" || at < 0 || !core.SameHead(c.PR.Head, o.Members[at].Head) {
		return ""
	}
	cur := c.PR.Main
	for range at + 1 {
		if core.SameHead(cur, o.Main) {
			return c.PR.Main
		}
		var parent string
		for _, mem := range o.Members[:at] {
			if x := m.mergedPRLocked(mem); x != nil && x.MergeSHA != "" && core.SameHead(cur, x.MergeSHA) {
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

// mergedPRLocked is mem's PR when it merged, else nil. Call it with Engine.mu held.
func (m *MergeTrain) mergedPRLocked(mem mergetrain.Member) *core.PR {
	t := m.trainEngine.threadLocked(mem.Thread)
	if t == nil {
		return nil
	}
	for i := range t.Changes {
		if x := t.Changes[i].PR; x != nil && x.URL == mem.PR && x.Merged() {
			return x
		}
	}
	return nil
}

// trainVouchesLocked are the train observations that vouch for the stale greens
// of t's merge asks. Call it with Engine.mu held.
func (m *MergeTrain) trainVouchesLocked(t *core.Thread) []core.Input {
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
			if main := m.trainVouchLocked(c); main != "" {
				out = append(out, core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindTrainObserved, Thread: t.ID,
					Args: core.TrainObservedArgs{PR: url, Head: c.PR.Head, Fresh: main}})
			}
		}
	}
	return out
}

// trainWork is the train whose gate runs, as work an update waits for
// (V0.update-waits-for-work).
func trainWork(m *MergeTrain) (core.HostWork, bool) {
	m.trainMu.Lock()
	defer m.trainMu.Unlock()
	tr := m.trainCur
	if tr == nil || tr.State == TrainWaiting {
		return core.HostWork{}, false
	}
	return core.HostWork{Kind: core.WorkTrain, What: mergetrain.List(mergetrain.Numbers(tr.Members))}, true
}
