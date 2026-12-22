// Package engine is the host's one path for state (SPEC 5, 0.5 V0.2,
// decision 0020): every change to a thread record is a core.Input, reduced
// by core.Reduce and stored, broadcast and acted on in apply. Command builds
// the owner's Inputs; the agent's tools, the agent manager and the pollers
// call Apply. The effect runner (effects.go) runs what a reduce returns.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/attach"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/lockwatch"
	"github.com/meros/fyr/internal/projicon"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/slots"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/stream"
)

// Agents runs agent effects. *agent.Manager implements it.
type Agents interface {
	Do(threadID string, e core.Effect) error
}

// Providers runs a provider command. *provider.Registry implements it.
type Providers = provider.Runner

// EffectRunner performs an approved async effect (SPEC 5.10), e.g. pr.merge.
type EffectRunner interface {
	Run(ctx context.Context, threadID string, req core.EffectReq) (string, error)
}

type Engine struct {
	deploy  *deployState     // V0.39
	stallMu sync.Mutex       // V0.stall-mu: guards stall only, never with e.mu
	stall   *lockwatch.Stall // V0.147, under stallMu
	train   trainHost        // V0.merge-train: its own lock, never taken under mu
	// mu is the core lock (V0.147: watched; held past lockwatch.ExitAfter,
	// fyrd dumps and exits). Under it the engine calls no other package's
	// locking method and no callback field: read them before or after.
	mu lockwatch.Mutex
	// press serializes the kinds whose reply waits for their effects
	// (await), so the receipt check, the work and the receipt are one step.
	// Everything else is one step under mu in apply.
	press sync.Mutex
	st    *store.Store
	// threads are the thread records. A record is never changed in place:
	// a reduce works on a clone and commit puts the new record in its place
	// (V0.settled-lock-cost), so a reader may keep a record and read it
	// without e.mu. Write it only with putThread or dropThread.
	threads map[string]*core.Thread
	// refIdx is the live threads that reference each host record, sorted
	// (V0.settled-lock-cost); nil until referencing builds it, and nil again
	// when putThread or dropThread changes who references what.
	refIdx map[string][]string
	// builds counts the DTOs built (V0.settled-lock-cost: its test).
	builds atomic.Int64
	// cold are the threads kept as their row only (V0.cold-threads-engine,
	// cold.go), by id: never in threads, views or stored, never staged.
	// thawedAt is when each cold thread last came back; coldPassAt is the
	// last cold pass. ColdAfter is how long a thread sleeps before it goes
	// cold; 0 keeps every thread whole.
	cold       map[string]*coldRow
	thawedAt   map[string]time.Time
	coldPassAt time.Time
	ColdAfter  time.Duration
	views      map[string]*core.View
	stored     map[string]*storedJSON   // V0.structure-cost (4): by thread id
	last       map[string]core.State    // last broadcast state, for time-driven changes
	lastWhy    map[string]string        // the words sent with it (attentionWhy)
	revs       map[string]int64         // per-thread rev (SPEC 0.5 V0.2)
	usage      map[string]*api.Usage    // V0.usage-ledger: each thread's token total, as the meter last said
	projects   map[string]*core.Project // V0.23
	// groups are the replicated project groups including tombstones (decision 0047).
	groups map[string]*core.ProjectGroup
	// goals are the host's goals by id (V0.goals-record); a goal is never
	// changed in place. goalSend orders the goals frames, goalSent is the
	// last one sent.
	goals    map[string]*core.Goal
	goalSend sync.Mutex
	goalSent string
	// goalGitAt is the last goal git pass, goalGitBusy holds one pass at a
	// time (V0.goal-git-pass).
	goalGitAt   time.Time
	goalGitBusy atomic.Bool
	// groupProviders are this host's host-local provider policies by group id (decision 0047).
	groupProviders map[string]*core.ProviderPolicy
	// records are the host change records (#35): observed branches.
	records map[string]*core.Change
	// autoMerge is the repos whose merge asks Fyr approves (V0.102), by
	// core.RepoKey.
	autoMerge map[string]bool
	// autoDeployOff is the owner's auto-deploy setting turned off (V0.111);
	// deploySeen is where each open deploy ask stands, by thread/decision,
	// and deploys counts the deploys between approval or press and their
	// end. deployMu makes one auto-deploy pass at a time.
	autoDeployOff bool
	// frozenAllSince is when the owner froze all work on this host, nil
	// when no freeze holds (V0.freeze-all).
	frozenAllSince *time.Time
	// hostOrder is the owner's host order (V0.132).
	hostOrder HostOrder
	// hostMarks are the owner's host icons and colours by install id (V0.171).
	hostMarks HostMarks
	// agentMark is this host's own agent's mark and last setup run (V0.208).
	agentMark AgentMark
	// systemAgents is the owner's system agents setting (V0.115).
	systemAgents core.SystemAgents
	deploySeen   map[string]string
	deploys      int
	deployMu     sync.Mutex
	// cmds are each thread's commands from its session (V0.79), under cmdMu.
	cmdMu sync.Mutex
	cmds  map[string][]core.Command

	// quietSent is the quiet hours the clients last got, per project (V0.46).
	quietSent map[string]string
	// repos caches each project folder's git origin (decision 0034).
	repos map[string]folderRepo
	// ScratchRoots are the scratch folders' roots (V0.28): their threads get
	// no "New project from this thread"; nil: the defaults.
	ScratchRoots []string
	// ScratchDir is where thread.create makes a scratch folder (V0.42);
	// "": ~/.local/share/fyr/scratch.
	ScratchDir string
	// Project setup (V0.116): the image icons, the fetch of an icon URL
	// (nil: projicon.Fetch), and whether a new project with a folder gets a
	// run by itself. The run's provider and model are SystemAgentResolve's
	// for core.JobSetup.
	Icons     *projicon.Store
	FetchIcon func(ctx context.Context, url string) ([]byte, error)
	AutoSetup bool
	// HostID names this host in folder sources (V0.23); default the hostname.
	HostID string
	// InstallID is this install's key id (V0.124), the key of its host mark.
	InstallID string
	// HostName names this host in the heavy-job answers (V0.163).
	HostName string
	lastRev  int64

	// The parts of the host the engine calls (deps.go): each group is set
	// once by the host's wiring, and called without e.mu.
	AgentDeps
	OutsideDeps
	DeployDeps
	SlotDeps
	UndeclaredDeps
	LeftoverDeps
	RerunDeps
	QuietDeps
	FreezeAllDeps // V0.freeze-all
	// Git reads checkouts for the git observer (#35); nil reads with git.
	Git GitReader
	// Scripts runs script actions of changes, the thread and its view (V0.60);
	// nil runs them with exec.
	Scripts ScriptRunner
	// LiveScripts runs them streaming their output (V0.149); nil runs them
	// with exec. Scripts, when set, wins (older tests).
	LiveScripts LiveScriptRunner
	// FolderEnv wraps a script so it runs in its folder's environment (the
	// folder's direnv, V0.run-folder-env); nil runs it with fyrd's own.
	FolderEnv func(dir string, argv []string) []string
	// RunProbe runs a stage probe's script in dir and returns what it printed
	// and its exit code (V0.project-playbook); nil runs it with sh in the
	// folder's environment. Probes run several at a time.
	RunProbe func(ctx context.Context, dir, script string) (string, int, error)
	probes   probes
	// RootPrompt is why a root run request cannot ask for a password here,
	// or ""; nil reads this host's processes (V0.149 (4)).
	RootPrompt func() string
	// RootWrap is what starts pkexec in the owner's user scope, or nil;
	// nil reads this host (readRootScope, V0.root-user-scope).
	RootWrap func() []string
	// RootSocket is the root helper's socket (V0.root-run); empty is
	// roothelper.DefaultSocket.
	RootSocket string
	// RootOffers is the file of the keys that wait to be added to the
	// helper (V0.root-any-host); RootBin and RootPkexec replace fyr-root and
	// pkexec in tests.
	RootOffers string
	RootBin    string
	RootPkexec string
	rootSet    rootSetup
	rootMu     sync.Mutex
	rootOpen   map[string]*rootPending
	// LongRunAfter is when a pressed run request that still runs tells the
	// agent it started; 0 is core.LongRunAfter (V0.run-long-notice).
	LongRunAfter time.Duration
	pressMu      sync.Mutex
	presses      map[string]*pressRun
	rootWhy      string
	rootAt       time.Time
	// rootShown is the last rootPrompt read (V0.root-prompt-off-lock), what
	// a thread's DTO shows: build runs under e.mu and reads only this.
	rootShown atomic.Pointer[string]
	Hub       *stream.Hub
	// clock is what Now reads; SetNow swaps it. Effects read the clock on
	// their own goroutines, so a swap is atomic (V0.engine-tests-race-free).
	clock atomic.Pointer[func() time.Time]
	// Logf overrides log.Printf for guard log lines when set (so tests can capture
	// logs per engine without mutating the global logger).
	Logf func(format string, args ...any)
	// ProbeTimeout overrides probeTimeout for stage probes when positive.
	ProbeTimeout time.Duration
	// Attach stores files for the show tool (V0.19); Shooter takes screenshots.
	Attach  *attach.Store
	Shooter Shooter
	// Limits for agent tools live on the engine, not on one tool registration.
	shotLimit window
	newLimit  window
	sendLimit window
	// Slots is the host's pool of slots for heavy jobs (V0.86); set it with
	// UseSlots. nil: the slot tools say there are none.
	Slots *slots.Pool
	// TrainGate runs a merge train's gate (V0.merge-train); nil runs the
	// repo's scripts/merge-queue.sh. The train reads a head's statuses and
	// cancels its redundant runner jobs through Forge.
	TrainGate TrainGateFunc
	// Kept: the threads whose processes the launcher's runner kept across
	// the restart (V0.90); set before Load.
	Kept map[string]bool
	// restartFx: the effects the host.restarted reduces of Load returned
	// that are not durable (an agent.feed of a wake the restart queued,
	// V0.restart-feed). Load runs before the agents are wired, so
	// ResumeEffects starts them; under mu.
	restartFx map[string][]core.Effect
	// HeavyHoldCap: how long a held call waits before the gate falls back to
	// a deny; 0 is DefaultHeavyHoldCap.
	HeavyHoldCap time.Duration
	// SubagentLive says whether a subagent of the thread's process still runs
	// (the agent manager knows; V0.subagent-admission). Optional: without it
	// every subagent counts as ended.
	SubagentLive func(thread, agent string) bool
	// load is the heavy gate's, the freeze guard's, the slots', the
	// subagent admission's, the reruns' and the quiet waits' state
	// (loadrt.go, V0.engine-loadrt). Each field says its lock: e.mu or
	// load.heavyMu.
	load        loadRT
	ranks       atomic.Pointer[map[string]int] // V0.project-priority: thread id → its project's rank, the non-zero ones
	inv         invariants                     // V0.load-invariants: under its own lock
	titleMu     sync.Mutex
	titling     map[string]bool
	searchSlots chan struct{} // V0.ai-search: the searches at once
	// V0.quota-reset-wake: exhausted quota windows observed (profile\x00window
	// -> resetsAt) and reset frames already sent (thread\x00profile\x00window -> resetsAt), under mu.
	quotaWindows   map[string]time.Time
	quotaResetSent map[string]time.Time
	// Decision 0046 §5 (V0.auto-quota-fallback): serialized per-host worker for
	// automatic mid-thread quota fallback; has its own lock, never taken under e.mu.
	fallback fallbackQueue

	// Lifecycle: bgCtx is cancelled by Close() and bgWG tracks background
	// goroutines spawned by the engine (start, autoTitle, readMergeText,
	// LeftoverSweep). bgMu serializes Close() against new spawns.
	bgMu     sync.Mutex
	bgClosed bool
	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup

	// prunePassAt is when the periodic store retention pass last ran, under mu.
	prunePassAt time.Time
}

// Now is the engine's clock: the wall clock unless SetNow gave another.
func (e *Engine) Now() time.Time {
	if f := e.clock.Load(); f != nil {
		return (*f)()
	}
	return time.Now()
}

// SetNow replaces the clock (a sim's or a test's fake clock); nil puts the
// wall clock back. Safe while effects read the clock on other goroutines.
func (e *Engine) SetNow(f func() time.Time) {
	if f == nil {
		e.clock.Store(nil)
		return
	}
	e.clock.Store(&f)
}

func New(st *store.Store) *Engine {
	ctx, cancel := context.WithCancel(context.Background())
	return &Engine{mu: lockwatch.Mutex{Critical: true, Name: "engine.mu"}, st: st, searchSlots: make(chan struct{}, searchCalls), threads: map[string]*core.Thread{}, views: map[string]*core.View{}, cold: map[string]*coldRow{}, thawedAt: map[string]time.Time{},
		last: map[string]core.State{}, lastWhy: map[string]string{}, revs: map[string]int64{}, usage: map[string]*api.Usage{}, projects: map[string]*core.Project{}, groups: map[string]*core.ProjectGroup{}, goals: map[string]*core.Goal{}, groupProviders: map[string]*core.ProviderPolicy{}, stored: map[string]*storedJSON{}, records: map[string]*core.Change{}, deploySeen: map[string]string{}, cmds: map[string][]core.Command{}, quietSent: map[string]string{},
		quotaWindows: map[string]time.Time{}, quotaResetSent: map[string]time.Time{}, HostID: hostname(), Hub: stream.NewHub(),
		bgCtx: ctx, bgCancel: cancel,
		shotLimit: window{max: 10, span: time.Minute},
		newLimit:  window{max: 12, span: time.Hour, st: st, key: "engine.newLimit"},
		sendLimit: window{max: 30, span: time.Hour, st: st, key: "engine.sendLimit"}}
}

// context returns the engine's lifecycle context, cancelled by Close.
func (e *Engine) context() context.Context {
	if e.bgCtx != nil {
		return e.bgCtx
	}
	return context.Background()
}

// goBG runs fn in a tracked background goroutine unless Close has already been
// called.
func (e *Engine) goBG(fn func()) bool {
	e.bgMu.Lock()
	if e.bgClosed {
		e.bgMu.Unlock()
		return false
	}
	e.bgWG.Add(1)
	e.bgMu.Unlock()
	go func() {
		defer e.bgWG.Done()
		fn()
	}()
	return true
}

// Close cancels the engine's background context and waits for tracked
// background goroutines (effect runners, autoTitle, readMergeText,
// LeftoverSweep) to exit. Safe to call more than once.
func (e *Engine) Close() {
	e.bgMu.Lock()
	already := e.bgClosed
	e.bgClosed = true
	cancel := e.bgCancel
	e.bgMu.Unlock()
	if !already && cancel != nil {
		cancel()
	}
	e.bgWG.Wait()
}

func NewID(prefix string) string {
	b := make([]byte, 8)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// NewMessageID is a random UUID; the CLI takes it as a user message's uuid
// (SPEC 0.5 V0.33).
func NewMessageID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Load reads the projections and repairs live work that the last run of the
// host left behind (SPEC 0.5 V0.6): it becomes failed with class restart.
func (e *Engine) Load() error {
	ts, err := e.st.Threads()
	if err != nil {
		return err
	}
	vs, err := e.st.Views(core.Owner)
	if err != nil {
		return err
	}
	ps, err := e.st.Projects()
	if err != nil {
		return err
	}
	ids, err := e.loadInitialState(ts, vs, ps)
	if err != nil {
		return err
	}
	// V0.6, V0.33, V0.45: repair what the last run left, through the path
	// (no broadcast: no client is connected yet).
	for _, id := range ids {
		in := core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindHostRestarted, Thread: id, Args: core.RestartArgs{Kept: e.Kept[id]}}
		p, err := e.apply(in, nil)
		if err != nil {
			return err
		}
		// V0.restart-feed: a durable effect was stored with the reduce and
		// ResumeEffects runs it; the rest would be lost here.
		if p != nil {
			if fx := slices.DeleteFunc(slices.Clone(p.res.Effects), core.Effect.Durable); len(fx) > 0 {
				e.keepRestartFx(id, fx)
			}
		}
	}
	e.initPostLoadState()
	e.checkThreadLoad() // V0.thread-invariants: verify post-restart state
	e.coldPass()        // V0.cold-threads-engine: the long-settled threads as their rows
	return nil
}

// loadInitialState populates the engine's in-memory maps from stored projections
// under a single lock scope and returns the loaded thread IDs.
func (e *Engine) loadInitialState(ts []*core.Thread, vs map[string]*core.View, ps []*core.Project) ([]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range ts {
		e.putThread(t)
		e.bump(t.ID)
	}
	e.views = vs
	if err := e.loadRecords(); err != nil {
		return nil, err
	}
	for _, p := range ps {
		e.projects[p.ID] = p
	}
	if err := e.loadProjectGroups(); err != nil { // decision 0047
		return nil, err
	}
	if err := e.loadGoals(); err != nil { // V0.goals-record
		return nil, err
	}
	if err := e.loadGroupProviders(); err != nil { // decision 0047
		return nil, err
	}
	e.loadAutoMerge()
	e.loadAutoDeploy()   // V0.111
	e.loadFreezeAll()    // V0.freeze-all
	e.loadHostOrder()    // V0.132
	e.loadHostMarks()    // V0.171
	e.loadAgentMark()    // V0.208
	e.loadSystemAgents() // V0.115
	now := e.Now()
	e.newLimit.load(now)
	e.sendLimit.load(now)
	e.loadQuotaResetsLocked(now)
	e.loadRerunKillsLocked(now)
	e.loadRerunWaitLocked()
	// V0.55: threads land in the project whose folder covers theirs; a
	// thread whose project is gone loses it. The host.restarted reduce
	// files each thread (core.Filed in core.ReduceIn, V0.handover-filed).
	return slices.Collect(maps.Keys(e.threads)), nil
}

func (e *Engine) keepRestartFx(id string, fx []core.Effect) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.restartFx == nil {
		e.restartFx = map[string][]core.Effect{}
	}
	e.restartFx[id] = fx
}

// initPostLoadState seeds the last-seen attention, quiet-hours keys, and
// project priority ranks after restart recovery completes.
func (e *Engine) initPostLoadState() {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Clients and push already know these states; only changes notify.
	now := e.Now()
	for id, t := range e.threads {
		att := core.ComputeWith(t, e.view(id), now, e.autoMergeOn)
		e.last[id], e.lastWhy[id] = att.State, attentionWhy(att)
	}
	for pid := range e.projects {
		e.quietSent[pid] = quietKey(e.quietUntil(pid, now))
	}
	e.publishRanksLocked()
}

// ProjectRank is thread's project priority as a number (V0.project-priority):
// 1 high, 0 normal, -1 low. It takes no lock: the slot pool and the cgroup
// tree call it under their own.
func (e *Engine) ProjectRank(thread string) int {
	if m := e.ranks.Load(); m != nil {
		return (*m)[thread]
	}
	return 0
}

// publishRanksLocked publishes every thread's project rank for ProjectRank.
// Call it with e.mu held, after a thread changes project or a project its
// priority.
func (e *Engine) publishRanksLocked() {
	m := map[string]int{}
	for id, t := range e.threads {
		if r := e.resolveProjectByIDLocked(t.ProjectID).Rank(); r != 0 {
			m[id] = r
		}
	}
	e.ranks.Store(&m)
}

// bump gives a thread a new rev. Call with e.mu held.
func (e *Engine) bump(id string) { e.revs[id] = e.nextRev() }

// nextRev is a new rev: the clock's nanoseconds (e.Now: a sim's fake clock
// drives it), strictly increasing, so on the wall clock it also increases
// across restarts. Call with e.mu held.
func (e *Engine) nextRev() int64 {
	r := e.Now().UnixNano()
	if r <= e.lastRev {
		r = e.lastRev + 1
	}
	e.lastRev = r
	return r
}

func (e *Engine) view(id string) *core.View {
	v := e.views[id]
	if v == nil {
		v = &core.View{User: core.Owner, Entity: id}
		e.views[id] = v
	}
	return v
}

// ChangesLook returns a copy of the owner's last look at the thread's
// Changes tab and the Viewed marks (V0.65), or nil.
func (e *Engine) ChangesLook(id string) *core.ChangesLook {
	_, v, _, _ := e.whole(id) // V0.cold-threads-engine: a cold thread's from the store
	e.mu.Lock()
	defer e.mu.Unlock()
	if lv, ok := e.views[id]; ok {
		v = lv
	}
	if v == nil || v.ChangesLook == nil {
		return nil
	}
	l := *v.ChangesLook
	l.Files = maps.Clone(l.Files)
	l.Viewed = maps.Clone(l.Viewed)
	return &l
}

// Thread returns a copy of one thread; a cold one is read whole from the
// store and not kept (V0.cold-threads-engine).
func (e *Engine) Thread(id string) (core.Thread, bool) {
	t, _, live, ok := e.whole(id)
	if !ok {
		return core.Thread{}, false
	}
	if live {
		return *core.CloneThread(t), true
	}
	return *t, true // read from the store for this call alone
}

// ThreadProject is the name of thread id's project, or "" (decision 0029:
// a job's class starts with it).
func (e *Engine) ThreadProject(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if t := e.threads[id]; t != nil {
		return e.projectName(t)
	}
	if r := e.cold[id]; r != nil {
		return e.projectName(r.t)
	}
	return ""
}

// ThreadLabel is a human-readable name for thread id in load wait reasons:
// its project name if it belongs to one, else its title, else "".
func (e *Engine) ThreadLabel(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var t *core.Thread
	if live := e.threads[id]; live != nil {
		t = live
	} else if r := e.cold[id]; r != nil {
		t = r.t
	}
	if t == nil {
		return ""
	}
	if p := e.projectName(t); p != "" {
		return p
	}
	return t.Title
}

// notify reports an attention change; call it without e.mu held.
func (e *Engine) notify(d api.Thread, prev core.State) {
	if e.OnAttention != nil && d.Attention.State != prev {
		e.OnAttention(d, prev)
	}
}

// Running lists the threads with a live run or a running background task;
// a deploy waits for all of them (SPEC 0.5 V0.13, V0.16).
func (e *Engine) Running() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for id, t := range e.threads {
		if t.Running || t.RunningTasks() > 0 {
			out = append(out, id)
		}
	}
	return out
}

// Continue sends "continue" to a thread whose turn a forced deploy cut
// (V0.83), as the owner's message on the one send path, so the run resumes
// the session. A thread settled or archived since gets nothing. One
// commandID sends once (I7). It reports whether the thread took it.
func (e *Engine) Continue(id, commandID string) bool {
	e.mu.Lock()
	t := e.threads[id]
	skip := t == nil || t.Asleep()
	e.mu.Unlock()
	if skip {
		return false
	}
	return e.submit(core.Input{Source: core.FromOwner, Kind: "thread.send", Thread: id, Args: core.Args{"text": "continue"}, CmdID: commandID}).OK
}

// quietKey is what the clients last got for a project's quiet hours.
func quietKey(u *time.Time) string {
	if u == nil {
		return ""
	}
	return u.UTC().Format(time.RFC3339)
}

// Tick fires the Rules that are due (a snooze ends, a deploy watch's time
// limit passes), broadcasts threads whose attention changed with time alone,
// and the projects whose quiet hours started or ended with their
// threads (V0.46; not an attention change, so never a push). Call it every
// few seconds.
func (e *Engine) Tick() {
	var snap []quota.Status
	if e.QuotaSnapshot != nil {
		snap = e.QuotaSnapshot()
	}
	e.mu.Lock()
	now := e.Now()
	e.recordExhaustedQuotaLocked(snap, now)
	var due []string
	rootOffer := false
	for id, t := range e.threads {
		if at := core.NextCheck(t, e.view(id), now); at != nil && !at.After(now) {
			due = append(due, id)
		}
		rootOffer = rootOffer || hasRootOffer(t)
	}
	e.mu.Unlock()
	// V0.root-prompt-off-lock: read the host outside e.mu; a new answer
	// goes out with the threads that show it.
	rootChanged := false
	if rootOffer {
		old := e.rootShown.Load()
		rootChanged = old == nil || *old != e.rootPrompt()
	}
	// The one timer of the Rules and quota auto-continue (#46, V0.quota-auto-continue):
	// apply KindClock before computing time-driven attention diffs so due transitions
	// update state and e.last without broadcasting a transient pre-clock state.
	for _, id := range due {
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsClock), Kind: core.KindClock, Thread: id}); err != nil {
			log.Printf("thread %s: clock: %v", id, err)
		}
	}
	e.mu.Lock()
	now = e.Now()
	quiet := map[string]bool{}
	for pid := range e.projects {
		if k := quietKey(e.quietUntil(pid, now)); k != e.quietSent[pid] {
			e.quietSent[pid] = k
			quiet[pid] = true
		}
	}
	type change struct {
		d    api.Thread
		prev core.State
	}
	var changed []change
	for id, t := range e.threads {
		att := core.ComputeWith(t, e.view(id), now, e.autoMergeOn)
		if att.State != e.last[id] || attentionWhy(att) != e.lastWhy[id] || quiet[t.ProjectID] || (rootChanged && hasRootOffer(t)) {
			e.bump(id)
			d, prev := e.seen(t, now) // V0.settled-lock-cost: the record, never changed in place
			changed = append(changed, change{d, prev})
		}
	}
	if len(quiet) > 0 {
		for id, r := range e.cold { // V0.cold-threads-engine: the row shows its project's quiet hours
			if quiet[r.t.ProjectID] {
				e.bump(id)
				changed = append(changed, change{e.coldDTO(id, r, now), r.att.State})
			}
		}
	}
	qresets := e.dueQuotaResetsLocked(now)
	e.mu.Unlock()
	if len(quiet) > 0 {
		for _, p := range e.Projects() {
			if quiet[p.ID] {
				e.Hub.Send(stream.FrameProject, p)
			}
		}
	}
	for _, c := range changed {
		e.Hub.Send(stream.FrameThread, c.d)
		e.notify(c.d, c.prev)
	}
	for _, q := range qresets {
		e.Hub.Send(stream.FrameQuotaReset, q)
	}
	e.goalsMoved("")       // V0.goals-record
	e.refreezeAll()        // V0.freeze-all
	e.sweepSlots()         // V0.86
	e.sweepQuietWaits()    // V0.195
	e.checkThreadTick(now) // V0.thread-invariants
	// V0.goal-git-pass: git off the tick, one pass at a time.
	if e.goalGitBusy.CompareAndSwap(false, true) {
		go func() { defer e.goalGitBusy.Store(false); e.sweepGoalGit() }()
	}
	if e.Slots != nil {
		e.publishGuard(e.Now())
	}
	e.maybeColdPass()   // V0.cold-threads-engine
	e.maybePruneStore() // bounded retention for receipts, done effects, usage_seen
}

const storePruneEvery = 24 * time.Hour

// maybePruneStore runs bounded retention pruning once per day outside e.mu.
func (e *Engine) maybePruneStore() {
	if e.st == nil {
		return
	}
	now := e.Now()
	e.mu.Lock()
	due := e.prunePassAt.IsZero() || now.Sub(e.prunePassAt) >= storePruneEvery
	if due {
		e.prunePassAt = now
	}
	e.mu.Unlock()
	if !due {
		return
	}
	if _, err := e.st.Prune(now.Add(-store.DefaultRetention)); err != nil {
		log.Printf("store: prune: %v", err)
	}
}

// EventsBefore pages back: the newest limit events older than before.
func (e *Engine) EventsBefore(id string, before int64, limit int) ([]store.Event, error) {
	return e.st.EventsBefore(id, before, limit)
}

// Events reads the timeline of one thread; after == 0 gives the newest limit.
func (e *Engine) Events(id string, after int64, limit int) ([]store.Event, error) {
	return e.st.EventsFor(id, after, limit, after == 0)
}
