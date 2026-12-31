// Package agent runs one `claude` process per thread. It turns the stream into observations on the host and
// turns permission requests into Decisions.
package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/attach"
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/adapters"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/approval"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/runner"
	"github.com/meros/fyr/internal/usage"
)

// authOf is the profile's auth; a legacy profile is a cli-login in its
// configDir (the CLI's default when empty).
func authOf(p provider.Profile) cli.Auth {
	if p.Auth.Kind != "" {
		return p.Auth
	}
	return cli.Auth{Kind: cli.CLILogin, ConfigDir: p.ConfigDir}
}

// cliID normalizes a profile's CLI adapter id ("" is claude).
func cliID(id string) string { return adapters.ID(id) }

// adapter is the CLI adapter a profile runs on.
func (m *Manager) adapter(p provider.Profile) (cli.Adapter, error) {
	return m.adapterFor(p.CLI)
}

// adapterFor is the CLI adapter for a CLI id: the test hook cfg.Adapters
// first, then the built-in registry. An unknown id is an error.
func (m *Manager) adapterFor(id string) (cli.Adapter, error) {
	id = cliID(id)
	if a, ok := m.cfg.Adapters[id]; ok {
		return a, nil
	}
	return adapters.Get(id)
}

// observe reports what the manager saw of a thread's process as an Input
// from the process observer.
func (m *Manager) observe(threadID, kind string, args any) {
	m.host.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: kind, Thread: threadID, Args: args})
}

// Host is what the agent needs from the engine.
type Host interface {
	// Apply sends one Input down the engine's one path (decision 0020):
	// the agent manager observes the process and reports what it saw.
	Apply(in core.Input) (any, error)
	Thread(id string) (core.Thread, bool)
}

type Config struct {
	Profile  func(id string) provider.Profile
	IdleStop time.Duration // default 10 min
	MCPURL   string        // Fyr's MCP endpoint; empty disables the binding
	LogDir   string        // raw protocol logs, optional
	// RunDir holds each starting CLI's MCP config: a 0600 file,
	// removed once the CLI has started. Empty is the system's temp folder.
	RunDir string
	// Prompt is the appended system prompt: "" builds the Fyr block from the
	// setup the agent starts in, "-" is none.
	Prompt string
	// Setup reads that setup for a folder; nil is HostSetup.
	Setup func(dir string) Setup
	// ProjectPrompt is what the prompt says about a thread's project: one or more lines, "" for none; optional.
	ProjectPrompt func(thread string) string
	// Attachments resolves stored files by id.
	Attachments func(id string) (attach.Meta, error)
	// Meter records each result's token usage; nil keeps
	// none. Account names a provider's account (the quota identity, hashed)
	// and its billing: subscription, api-key, endpoint or none.
	Meter   *usage.Meter
	Account func(profile string) (account, billing string)
	// ThreadSource names a thread whose turns are Fyr's own job (a
	// project's setup run: "job:setup"), "" for an ordinary thread; optional.
	ThreadSource func(thread string) string
	// OnRateLimit gets a session's rate-limit report with its profile id; optional.
	OnRateLimit func(profile string, r cli.RateLimit)
	// OnCommands gets the commands of a session's initialize answer with
	// its thread, profile id and folder; optional.
	OnCommands func(thread, profile, cwd string, cmds []core.Command)
	// HandoverDir holds the files a handover starts from; empty
	// means a folder in the system temp dir.
	HandoverDir string
	// Adapters by id; claude is built in.
	Adapters map[string]cli.Adapter
	// Cgroups gives each thread's process a cgroup; optional.
	Cgroups Cgroups
	// OnBash hears each Bash command a thread's agent (or its subagent)
	// runs, at the gate hook (decision 0029 S1, #185); Deny refuses it
	// (a heavy job the host has no room for), else it runs, with
	// Note as context. It may block until the command is admitted: the hook answers on its own goroutine, and
	// BashCall.Ctx ends the wait. Optional.
	OnBash func(BashCall) BashAnswer
	// OnToolDone hears that a thread's tool call ended. Optional.
	OnToolDone func(thread, toolUse string)
	// SubagentNote is the line for a tool call of a thread's subagent: what
	// waits for it, such as its heavy job's admission; "" for none.
	// OnSubagentEnd hears that a subagent stopped.
	// Optional.
	SubagentNote  func(thread, agent string) string
	OnSubagentEnd func(thread, agent string)
	// JobEnv is what a CLI's environment gets so the tools its jobs run size
	// themselves; JobHint is the gate hook's notice for a Bash
	// command of a thread: a runner that ignores its cgroup, the containers it
	// started; "" for none. Optional.
	JobEnv  func() []string
	JobHint func(thread, command string) string
	// FolderEnv reads the thread folder's allowed direnv environment: set is KEY=VALUE entries to add, unset is names
	// to drop from fyrd's environment before the folder, job and profile
	// variables are applied. Optional.
	FolderEnv func(dir string) (set, unset []string)
	// Runner starts the processes in the launcher's runner, so they outlive
	// fyrd; nil starts them as fyrd's children.
	Runner *runner.Client
	// the system agents. HostName names this host; ProfileExists
	// tells a provider of the host from Profile's fallback; SystemAgents
	// reads the owner's setting (nil: the default, Haiku on the host's
	// default provider).
	HostName      string
	ProfileExists func(id string) bool
	SystemAgents  func() core.SystemAgents
	// ApprovalContext reads the project/thread/owner
	// context for a tool approval request; ApprovalTimeout bounds one judge
	// call (default 15 s).
	ApprovalContext func(threadID string) approval.Context
	ApprovalTimeout time.Duration
	// the watchdog. AckTimeout: how long a written message may
	// wait for the CLI's command_lifecycle report (default 60 s);
	// ControlTimeout: the same for a control request, a Stop (default
	// 20 s); RestartAfter: how long Fyr leaves a process unresponsive
	// before it restarts it itself (default 10 min).
	AckTimeout     time.Duration
	ControlTimeout time.Duration
	RestartAfter   time.Duration
	// SilentAfter: how long a live turn with no
	// open tool, task, ask or judge may say nothing before the process is
	// called unresponsive (default 10 min, below the 15 min of the
	// thread-run-silent-stuck invariant).
	SilentAfter time.Duration
	// SilentPressureWait: how much longer the
	// silence may last while the host thrashes before the turn is marked
	// anyway (default 4 min, so SilentAfter plus it stays below the
	// invariant's 15 min). The restart it arms is still held under pressure.
	SilentPressureWait time.Duration
	// the machine. InitTimeout: the initialize deadline on a calm
	// host (default 60 s). Pressure says whether the host thrashes (memory
	// stall critical, or new jobs run far slower) and why; while it does,
	// Fyr stretches InitTimeout and the watchdog's limits by up to
	// PressureMaxWait (default 15 min), retries a failed start with
	// backoff, and kills no process for being slow. Nil: never pressured.
	InitTimeout     time.Duration
	PressureMaxWait time.Duration
	Pressure        func() (bool, string)
	// Tools is this build's MCP tool hash and ToolsCurrent
	// whether the process with a token has read this build's tools
	// (mcp.Server). Build names the build in the thread's line. An adopted
	// process that started with other tools and has not read the new ones
	// after ToolsGrace (default 5 min: the CLI reconnects with backoff)
	// ends at its next idle point; the next message resumes the session.
	// Nil Tools: no check.
	Tools        func() string
	ToolsCurrent func(token string) bool
	ToolsGrace   time.Duration
	Build        string
	// BackgroundAfter: how long a foreground command runs before the
	// owner's message moves it to the background (default
	// DefaultBackgroundAfter).
	BackgroundAfter time.Duration
	// TaskEndGrace: how long a task_updated terminal status waits for a
	// following task_notification before logging a summary-less ended event
	// (default DefaultTaskEndGrace).
	TaskEndGrace time.Duration
}

// DefaultTaskEndGrace is how long task_updated waits for task_notification
// before falling back to a summary-less ended timeline event.
const DefaultTaskEndGrace = 2 * time.Second

type pendingTaskEnd struct {
	ev    core.Event
	timer *time.Timer
}

// Cgroups is what the agent needs from the cgroup tree (*cgroup.Tree):
// Launch returns the directory a thread's process starts in ("" for the
// daemon's), or the command line that starts it in a scope of its own; Hold takes the hold of a process a previous fyrd started.
// Each Launch or Hold is matched by one Release.
type Cgroups interface {
	Launch(id string) (dir string, wrap []string)
	Hold(id string)
	Release(id string)
}

type Manager struct {
	host Host
	cfg  Config

	// quit is closed by StopAll: a wait for the machine (startOrWait) ends
	// then instead of outliving the shutdown.
	quit     chan struct{}
	quitOnce sync.Once
	// stopTimeout bounds graceful Stop before Kill (default 5s; overridden in tests).
	stopTimeout time.Duration

	mu       sync.Mutex
	stopping bool
	// closing is set as soon as fyrd begins to stop (Closing), while the
	// servers still drain and before StopAll.
	closing bool
	// handing counts the deliveries under way (handOver), and handed, while
	// StopAll waits for them, is closed when there is none left.
	handing  int
	handed   chan struct{}
	sessions map[string]*session
	starting map[string]*starting // thread id → its start in flight (#40)
	tokens   map[string]string    // MCP token → thread id
	// loops are the threads the owner ran /loop in:
	// their processes keep the CLI's own timers.
	loops map[string]bool
	// restoreDir makes again a worktree Fyr removed.
	restoreDir atomic.Pointer[func(dir string) (bool, error)]
	// approvalSlots bounds concurrent approval judge calls on this host.
	approvalSlots chan struct{}
	// fz is the owner's freeze of all work (freeze.go).
	fz freezeState
}

// SetRestoreDir sets what makes again a thread's folder that Fyr removed.
func (m *Manager) SetRestoreDir(f func(dir string) (bool, error)) { m.restoreDir.Store(&f) }

type session struct {
	thread string
	// proc names the process (its id in the runner); Decision ids
	// derive from it.
	proc    string
	profile string
	cwd     string
	token   string
	c       cli.Session
	effort  string // the --effort it started with
	// model is the main agent's model as the CLI's init
	// names it; trigger is what started the current turn, and trigs what
	// each queued message starts when the CLI starts it.
	model   string
	trigger string
	trigs   map[string]string
	// the tracker of Fyr's overhead in this process's
	// context, and the CLI tools its launch took away.
	ov         *overhead
	disallowed []string
	// sendMu keeps the owner's messages in order: send holds
	// it from the turn's first-message decision to the write, so a second
	// message sent while the first is between its record and its write
	// cannot reach the CLI before it.
	sendMu sync.Mutex
	// live is true from the start of a turn until its result. A turn starts
	// on a send or on its own (the CLI resumes after a background task), so
	// the stream decides, not a count of sends (SPEC 6.2). everLive is true
	// once the session has started at least one turn (or was adopted), so a
	// late Stop on an already-idle session does not poison a future turn,
	// while a Stop arriving right after ensureAs inserts a brand-new session
	// still aborts its first send.
	live      bool
	everLive  bool
	interrupt bool
	// stopAt: when Fyr last sent the CLI an interrupt (the owner's Stop).
	// The CLI's interrupt also kills every background task; a task that
	// ends as stopped within stopWindow of it was ended by that Stop.
	stopAt time.Time
	asks   map[string]chan core.Effect // decision id → answer
	// adopted: Decisions an adopted process had open, whose
	// request the runner has not asked again yet.
	adopted map[string]bool
	// reqs: the permission requests not answered yet, by control request
	// id, from the moment the reader saw them (V0.cancel-wins).
	reqs map[string]*permRequest
	// detached: closed because fyrd stops while the process lives on; its
	// open cards wait for the next fyrd.
	detached bool
	// subs: the subagents seen in a hook that have not stopped, by agent id; under Manager.mu.
	subs map[string]bool
	// in-flight approval judge calls by control
	// request id (so cancelRequest / exit aborts them), and exact-match
	// per-session auto-approval cache (canonical tool+input hash → reason).
	judging  map[string]context.CancelFunc
	approved map[string]string
	// out holds unread messages: id → "sent", "queued" or "accepted" (decision 0048);
	// cancelling marks the ones a cancel request is out for.
	out        map[string]string
	cancelling map[string]bool
	// lifecycle is true once the CLI reported command_lifecycle; without
	// it a message counts as read when its turn ends.
	lifecycle bool
	// viewTools: the process has the view tools. Every process with Fyr's MCP
	// tools has them, so a view the owner turns on during a run gets the
	// feed's upkeep in that run; the view's prompt still comes only with a
	// process started with the view on.
	viewTools bool
	// changeTools: this process has Fyr's MCP tools, the change tools
	// among them, and the feed's hooks.
	changeTools bool
	// stopBlocked: the Stop hook blocked once this run with the feed's stop
	// notices; summary is the thread's summary before that forced turn, and
	// forcedWork is true when the forced turn called a tool other than the
	// upkeep tools. The hook runs on the client's reader, ahead of the
	// stream messages still queued for handle, so the summary comes from the
	// hook's input and the forced turn counts from the synthetic message
	// onward.
	stopBlocked bool
	summary     string
	// lastText is the main agent's latest assistant text after the last tool
	// call in the current turn, so a mid-turn provider
	// quota notice is recognized even when the CLI's result concatenates
	// earlier prose from the same turn.
	lastText string
	// answered: the main agent's last output in this turn is its reply
	// text, after its last tool call and after the owner's last message. The silence watchdog does not read the
	// quiet that follows as a deaf process: agy holds a prompt open after
	// it answered while a command it started runs.
	answered   bool
	inForced   bool
	forcedWork bool
	// refresh: end the process after this run, so the next one starts
	// with the current flag. reloadWhy: the refresh loads the new tools; the thread gets this line when the process ends.
	refresh   bool
	reloadWhy string
	// toolsHash: the MCP tool list of the build that started the process.
	toolsHash string
	// timers: the process has the CLI's own timers (CronCreate, CronDelete,
	// ScheduleWakeup): it runs without Fyr's tools, or the owner ran /loop.
	timers bool
	// bg: the background tasks (Bash, Monitor, agents) the CLI reports
	// running (background_tasks_changed). Fyr never closes the
	// input while bg > 0; the CLI would live on for them and refuse every
	// tool call of the turn it then starts by itself.
	bg int
	// bgIDs: the ids behind bg; a task that ends leaves it before the CLI
	// says so.
	bgIDs map[string]bool
	// bgEnded: ids whose end was seen; a later list that still names one
	// does not count it.
	bgEnded map[string]bool
	// pendingTaskEnd holds a task_updated terminal log event
	// until task_notification arrives (or TaskEndGrace / stream EOF), and
	// taskEndLogged records ids whose ended event was already emitted for the
	// current run of that task.
	pendingTaskEnd map[string]*pendingTaskEnd
	taskEndLogged  map[string]bool
	// inputClosed: Fyr closed the process's stdin (closeInput).
	inputClosed bool
	// tools: tool_use id → tool name, until its result.
	tools map[string]string
	// calls: the open top-level tool calls of the turn, the main agent's
	// only.
	calls map[string]openCall
	// openTools: count of currently open top-level tool calls in the active turn
	// (mirrored from digest.openTools under m.mu for Inspect).
	openTools int
	// holds: the gate hooks that hold a heavy command until it is admitted; holdsGone: the process ended, so a later one
	// ends at once.
	holds     map[*context.CancelCauseFunc]bool
	holdsGone bool
	// heldTools: the tool_use ids the gate holds, or denied, until their
	// result: none runs a command to move to the background.
	heldTools map[string]bool
	// the watchdog. lastOut: the process's last output;
	// unresponsive: Fyr reported it unresponsive; restartAt restarts it;
	// sentAt: when each unread message was written; held: messages Fyr
	// kept back because the input is closed; restarting: why Fyr ends it
	// to start it again; gone closes when its reader ended.
	lastOut      time.Time
	unresponsive bool
	// told is held while unresponsive changes and the host is told of it, so
	// the host hears the changes in their order (V0.late-silence-mark). Taken
	// before m.mu.
	told       sync.Mutex
	restartAt  *time.Timer
	sentAt     map[string]time.Time
	held       map[string]bool
	restarting string
	gone       chan struct{}
	// results wait for turn results (a handover waits on the source's
	// turn).
	results      []waiter
	digest       *digest
	idle         *time.Timer
	refreshTimer *time.Timer
	// closed is set under Manager.mu when the session ends; ctx is cancelled
	// and every timer in afterTimers is stopped so no post-exit timer can fire
	// or pin a dead *session in the runtime timer heap.
	closed      bool
	ctx         context.Context
	cancel      context.CancelFunc
	afterTimers map[*time.Timer]struct{}
	log         io.Closer
	// cgroup: the process took its thread's cgroup; released when
	// it ends.
	cgroup bool
}

// closeSessionLocked marks s closed, cancels its context, and stops every
// session-scoped timer. Caller holds m.mu.
func (m *Manager) closeSessionLocked(s *session) {
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	for t := range s.afterTimers {
		t.Stop()
		delete(s.afterTimers, t)
	}
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.restartAt != nil {
		s.restartAt.Stop()
		s.restartAt = nil
	}
	if s.refreshTimer != nil {
		s.refreshTimer.Stop()
		s.refreshTimer = nil
	}
}

// afterSessionLocked schedules fn after d, tied to s's lifetime: if s closes
// before d elapses, the timer is stopped immediately and fn never runs.
// Caller holds m.mu.
func (m *Manager) afterSessionLocked(s *session, d time.Duration, fn func()) *time.Timer {
	if s.closed {
		return nil
	}
	if s.afterTimers == nil {
		s.afterTimers = map[*time.Timer]struct{}{}
	}
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		m.mu.Lock()
		delete(s.afterTimers, t)
		dead := s.closed
		m.mu.Unlock()
		if dead {
			return
		}
		fn()
	})
	s.afterTimers[t] = struct{}{}
	return t
}

// afterSession acquires m.mu and schedules fn tied to s's lifetime.
func (m *Manager) afterSession(s *session, d time.Duration, fn func()) *time.Timer {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.afterSessionLocked(s, d, fn)
}

// stopSessionTimerLocked stops t and removes it from s.afterTimers.
// Caller holds m.mu.
func (m *Manager) stopSessionTimerLocked(s *session, t *time.Timer) {
	if t != nil {
		t.Stop()
		delete(s.afterTimers, t)
	}
}

func (m *Manager) stopGrace() time.Duration {
	if m.stopTimeout > 0 {
		return m.stopTimeout
	}
	return 5 * time.Second
}

// releaseCgroup gives back the thread's cgroup once the process is gone.
func (m *Manager) releaseCgroup(s *session) {
	if s.cgroup {
		s.cgroup = false
		m.cfg.Cgroups.Release(s.thread)
	}
}

// waiter gets the result of the turn that read message msg (#40): a
// result that ends a turn while msg still waits in the CLI's queue is
// another turn's. An empty msg takes the next result.
type waiter struct {
	msg string
	ch  chan cli.TurnEnded
}

func New(host Host, cfg Config) *Manager {
	if cfg.ToolsGrace == 0 {
		cfg.ToolsGrace = 5 * time.Minute
	}
	if cfg.IdleStop == 0 {
		cfg.IdleStop = 10 * time.Minute
	}
	if cfg.AckTimeout == 0 {
		cfg.AckTimeout = time.Minute
	}
	if cfg.ControlTimeout == 0 {
		cfg.ControlTimeout = 20 * time.Second
	}
	if cfg.RestartAfter == 0 {
		cfg.RestartAfter = 10 * time.Minute
	}
	if cfg.SilentAfter == 0 {
		cfg.SilentAfter = 10 * time.Minute
	}
	if cfg.SilentPressureWait == 0 {
		cfg.SilentPressureWait = 4 * time.Minute
	}
	if cfg.InitTimeout == 0 {
		cfg.InitTimeout = time.Minute
	}
	if cfg.PressureMaxWait == 0 {
		cfg.PressureMaxWait = 15 * time.Minute
	}
	if cfg.ApprovalTimeout == 0 {
		cfg.ApprovalTimeout = 15 * time.Second
	}
	if cfg.BackgroundAfter == 0 {
		cfg.BackgroundAfter = DefaultBackgroundAfter
	}
	if cfg.TaskEndGrace == 0 {
		cfg.TaskEndGrace = DefaultTaskEndGrace
	}
	if cfg.Setup == nil {
		cfg.Setup = HostSetup
	}
	// a config left by a start that a crash cut short holds a
	// dead token; nothing is starting yet, so every one goes.
	if cfg.RunDir != "" {
		old, _ := filepath.Glob(filepath.Join(cfg.RunDir, "mcp-*.json"))
		for _, f := range old {
			os.Remove(f)
		}
	}
	return &Manager{host: host, cfg: cfg, sessions: map[string]*session{}, starting: map[string]*starting{}, tokens: map[string]string{}, loops: map[string]bool{}, approvalSlots: make(chan struct{}, 4), quit: make(chan struct{})}
}

// writeMCPConfig writes a CLI's MCP config to a new 0600 file in dir.
func writeMCPConfig(dir string, cfg []byte) (string, error) {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	f, err := os.CreateTemp(dir, "mcp-*.json") // mode 0600
	if err != nil {
		return "", err
	}
	if _, err := f.Write(cfg); err != nil {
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

// ThreadForToken maps an MCP bearer token to its thread (16.2 MCP binding).
// BashCall is a Bash command at the gate hook. ToolUse is its call's id ("" if
// the CLI gave none); Background: it was started with run_in_background;
// Subagent: a subagent of the thread's agent made it (the hook input names an
// agent_id), and no [Fyr] message reaches a subagent.
type BashCall struct {
	// Ctx ends a held call's wait; its cause is a HoldEnded.
	Ctx                      context.Context
	Thread, Command, ToolUse string
	Background, Subagent     bool
	// Agent and AgentType name the subagent.
	Agent, AgentType string
}

// SetOnBash sets Config.OnBash and Config.OnToolDone after New (the slots come
// later in the wiring).
func (m *Manager) SetOnBash(f func(BashCall) BashAnswer, done func(thread, toolUse string)) {
	m.mu.Lock()
	m.cfg.OnBash, m.cfg.OnToolDone = f, done
	m.mu.Unlock()
}

// SetSubagentHooks sets Config.SubagentNote and Config.OnSubagentEnd after
// New.
func (m *Manager) SetSubagentHooks(note func(thread, agent string) string, end func(thread, agent string)) {
	m.mu.Lock()
	m.cfg.SubagentNote, m.cfg.OnSubagentEnd = note, end
	m.mu.Unlock()
}

// SubagentLive says whether a subagent of the thread's process still runs:
// a hook named it and its stop has not come, and the process lives.
func (m *Manager) SubagentLive(thread, agent string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[thread]
	return s != nil && s.subs[agent]
}

// SetJobHints sets Config.JobEnv and Config.JobHint after New.
func (m *Manager) SetJobHints(env func() []string, hint func(thread, command string) string) {
	m.mu.Lock()
	m.cfg.JobEnv, m.cfg.JobHint = env, hint
	m.mu.Unlock()
}

// toolDone reports the end of a tool call, once the CLI shows it.
func (m *Manager) toolDone(s *session, id string) {
	m.mu.Lock()
	f := m.cfg.OnToolDone
	m.mu.Unlock()
	if f != nil && s != nil && id != "" {
		f(s.thread, id)
	}
}

func (m *Manager) ThreadForToken(tok string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.tokens[tok]
	return id, ok
}

// Live reports whether a thread has a process.
func (m *Manager) Live(thread string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[thread] != nil
}

// SessionState is a snapshot of one thread's agent process state for
// thread-state invariant checking.
type SessionState struct {
	Live      bool
	Starting  bool
	TurnLive  bool
	Asks      []string
	Outbox    []string
	BG        int
	LastOut   time.Time
	OpenTools int
	Judging   int
	// Answered: the turn's last output is the agent's reply.
	Answered bool
}

// Inspect returns a lock-free-to-use snapshot of every thread with a live
// session or a start in flight. No I/O.
func (m *Manager) Inspect() map[string]SessionState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]SessionState, len(m.sessions)+len(m.starting))
	for th := range m.starting {
		out[th] = SessionState{Starting: true}
	}
	for th, s := range m.sessions {
		st := out[th]
		st.Live = true
		st.TurnLive = s.live
		st.BG = s.bg
		st.LastOut = s.lastOut
		st.OpenTools = s.openTools
		st.Answered = s.answered
		st.Judging = len(s.judging)
		if len(s.asks) > 0 {
			st.Asks = make([]string, 0, len(s.asks))
			for id := range s.asks {
				st.Asks = append(st.Asks, id)
			}
		}
		if len(s.out) > 0 {
			st.Outbox = make([]string, 0, len(s.out))
			for id := range s.out {
				st.Outbox = append(st.Outbox, id)
			}
		}
		out[th] = st
	}
	return out
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func newUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Do runs one effect of a command for a thread.
func (m *Manager) Do(threadID string, e core.Effect) error {
	switch e.Kind {
	case core.EffectSend:
		if msg := e.AsSend(); msg.Resend {
			return m.resend(threadID, msg)
		} else {
			return m.send(threadID, msg, nil)
		}
	case core.EffectFeed:
		return m.feed(threadID)
	case core.EffectAnswer:
		return m.answer(threadID, e)
	case core.EffectCancel: // the owner closed a question a run waits on
		return m.cancelAsk(threadID, e.AsAnswer().DecisionID)
	case core.EffectInterrupt:
		return m.doInterrupt(threadID)
	case core.EffectStop:
		m.Stop(threadID)
		return nil
	case core.EffectRefresh:
		m.refreshView(threadID)
		return nil
	case core.EffectCancelMessage:
		return m.cancelMessage(threadID, e.AsSend().MessageID)
	case core.EffectHandover:
		m.handover(threadID, e.AsModel(), e.AsHandover())
		return nil
	case core.EffectRestart:
		return m.restart(threadID, "the owner pressed Restart")
	case core.EffectSetModel:
		m.mu.Lock()
		s := m.sessions[threadID]
		m.mu.Unlock()
		if s != nil {
			// the CLI takes effort only at start; the process ends
			// when idle (or after its run) and the next message resumes
			// with the new effort.
			mc := e.AsModel()
			if mc.Effort != nil {
				t, _ := m.host.Thread(threadID)
				p := m.cfg.Profile(t.Profile)
				if cli.EffortFor(p.ModelCaps, mc.Model, *mc.Effort, p.DefaultEffort) != s.effort {
					m.refreshView(threadID)
					m.mu.Lock()
					gone := m.sessions[threadID] != s
					m.mu.Unlock()
					if gone {
						return nil // the next start passes --model and --effort
					}
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			return s.c.SetModel(ctx, mc.Model)
		}
		return nil // the next start passes --model and --effort
	}
	return fmt.Errorf("agent: unknown effect %q", e.Kind)
}

var mcpNameRe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// ensure returns the live session of a thread, starting the process if needed.
func (m *Manager) ensure(threadID string) (*session, error) {
	return m.ensureAs(threadID, nil)
}

// as starts a thread's process on another profile than its own: a
// handover starts its target before the thread moves.
type as struct {
	profile provider.Profile
	model   string
	effort  string
	session string
	resume  bool
	addDirs []string
}

// errStartInterrupted is returned by ensureAs when the owner presses Stop
// while a session is still starting. It is not a
// failure.
var errStartInterrupted = errors.New("start interrupted by owner")

// startInterruptedError wraps errStartInterrupted with a per-start sync.Once so
// multiple callers waiting on the same starting entry each cancel their own
// message while emitting run.ended once.
type startInterruptedError struct {
	once *sync.Once
}

func (e *startInterruptedError) Error() string { return errStartInterrupted.Error() }
func (e *startInterruptedError) Unwrap() error { return errStartInterrupted }

// starting is a process start in flight: every other caller for the same
// thread waits for it instead of starting a second process on the same
// session (#40).
type starting struct {
	done        chan struct{}
	cancel      context.CancelFunc
	interrupted bool
	endOnce     sync.Once
	s           *session
	err         error
}

// ensureAs returns the thread's live process, starting one if needed. With
// o (a handover) it always starts a new process on o and ends the one that
// runs. One start per thread runs at a time; the start takes up to 60 s, so
// it runs outside m.mu and the others wait on its done channel (#40).
func (m *Manager) ensureAs(threadID string, o *as) (*session, error) {
	m.mu.Lock()
	for {
		st := m.starting[threadID]
		if st == nil {
			break
		}
		m.mu.Unlock()
		<-st.done
		if o == nil {
			return st.s, st.err
		}
		m.mu.Lock()
	}
	if m.stopping {
		m.mu.Unlock()
		return nil, errors.New("agent manager is stopping")
	}
	old := m.sessions[threadID]
	if old != nil && o == nil {
		m.mu.Unlock()
		return old, nil
	}
	delete(m.sessions, threadID)
	startCtx, startCancel := context.WithCancel(context.Background())
	defer startCancel()
	st := &starting{done: make(chan struct{}), cancel: startCancel}
	m.starting[threadID] = st
	m.mu.Unlock()
	if old != nil {
		m.end(threadID, old)
	}
	s, err := m.startOrWait(startCtx, threadID, o)
	m.mu.Lock()
	delete(m.starting, threadID)
	stopping := m.stopping
	interrupted := st.interrupted
	aborted := false
	if err == nil && (stopping || interrupted) {
		// the owner's Stop goes before the shutdown's: a start cut by the
		// shutdown alone is taken up by the next fyrd.
		aborted = true
		if interrupted {
			err = &startInterruptedError{once: &st.endOnce}
		} else {
			err = errors.New("agent manager is stopping")
		}
	} else if err != nil && interrupted {
		err = &startInterruptedError{once: &st.endOnce}
	}
	if err == nil {
		m.sessions[threadID] = s
	}
	if aborted {
		st.s, st.err = nil, err
	} else {
		st.s, st.err = s, err
	}
	m.mu.Unlock()
	if aborted {
		m.mu.Lock()
		m.closeSessionLocked(s)
		delete(m.tokens, s.token)
		m.mu.Unlock()
		if p := pipeOf(s); p != nil && stopping {
			p.Detach()
		} else {
			s.c.Kill()
			select {
			case <-s.c.Done():
			case <-time.After(m.stopGrace()):
			}
			if p != nil {
				p.Forget()
			}
			m.releaseCgroup(s)
		}
		if s.log != nil {
			s.log.Close()
		}
		close(st.done)
		return nil, err
	}
	if err == nil {
		go m.read(s)
		m.watchSilence(s)
	}
	close(st.done)
	return s, err
}

// start launches and initializes a process; ensureAs makes it the thread's.
func (m *Manager) start(ctx context.Context, threadID string, o *as) (*session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t, ok := m.host.Thread(threadID)
	if !ok {
		return nil, fmt.Errorf("no thread %s", threadID)
	}
	handover := o != nil
	if o == nil {
		pr := m.cfg.Profile(t.Profile)
		o = &as{profile: pr, model: t.Model, session: t.SessionID, resume: t.SessionID != "",
			effort: cli.EffortFor(pr.ModelCaps, t.Model, t.Effort, pr.DefaultEffort)}
		if o.session == "" {
			o.session = newUUID()
		}
	}
	p := o.profile
	ad, err := m.adapter(p)
	if err != nil {
		return nil, err
	}
	l := cli.Launch{Binary: p.Binary, Dir: t.Cwd, Auth: authOf(p), Endpoint: p.Endpoint, Env: p.Env,
		Model: o.model, Effort: o.effort, Session: o.session, Resume: o.resume, AddDirs: o.addDirs, PermissionMode: p.PermissionMode}
	if p.Key != nil {
		k, kerr := p.Key()
		if kerr != nil || k == "" {
			if p.KeyRequired || l.Auth.Kind == cli.APIKey {
				what := "a key"
				if l.Auth.Kind == cli.CLILogin {
					what = "a login token"
				}
				return nil, fmt.Errorf("%s needs %s: add it in Settings → Providers", name(p), what)
			}
		}
		l.Key = k
	}
	sctx, scancel := context.WithCancel(context.Background())
	s := &session{thread: threadID, proc: threadID + "-" + randHex(6), profile: p.ID, cwd: t.Cwd, asks: map[string]chan core.Effect{}, reqs: map[string]*permRequest{}, digest: newDigest(),
		out: map[string]string{}, cancelling: map[string]bool{}, effort: l.Effort,
		lastOut: time.Now(), sentAt: map[string]time.Time{}, held: map[string]bool{}, gone: make(chan struct{}),
		ctx: sctx, cancel: scancel}
	started := false
	closeLog := func() {
		if s.log != nil {
			s.log.Close()
			s.log = nil
		}
	}
	defer func() {
		if !started {
			scancel()
			closeLog()
		}
	}()
	if m.cfg.MCPURL != "" {
		s.token = randHex(24)
		cfg, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{fyrMCPName: map[string]any{
			"type": "http", "url": m.cfg.MCPURL, "headers": map[string]string{"Authorization": "Bearer " + s.token}}}})
		// decision 0028: the token goes in a 0600 file, never on
		// the command line, where /proc shows it to every local user. The CLI
		// reads it while it starts, so it is removed when start returns.
		path, err := writeMCPConfig(m.cfg.RunDir, cfg)
		if err != nil {
			return nil, fmt.Errorf("mcp config: %w", err)
		}
		defer os.Remove(path)
		l.MCPConfigFile, l.AllowedTools = path, []string{fyrMCPTools}
		// the CLI's timers live in its process, which
		// Fyr ends when idle, so a wake-up set hours ahead was lost. Fyr's
		// timed watch outlives it; only /loop keeps the CLI's own.
		if !m.loopOn(threadID) {
			l.DisallowedTools = TimerTools
		}
		if m.cfg.Tools != nil {
			s.toolsHash = m.cfg.Tools()
		}
	}
	s.timers = len(l.DisallowedTools) == 0
	if m.cfg.LogDir != "" {
		os.MkdirAll(m.cfg.LogDir, 0o700)
		f, err := os.OpenFile(filepath.Join(m.cfg.LogDir, threadID+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			l.Log, s.log = f, f
		}
	}
	if _, err := os.Stat(t.Cwd); err != nil {
		// a worktree Fyr removed comes back first.
		if f := m.restoreDir.Load(); f != nil {
			if ok, rerr := (*f)(t.Cwd); rerr != nil {
				err = fmt.Errorf("%w (%v)", err, rerr)
			} else if ok {
				_, err = os.Stat(t.Cwd)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("working directory: %w", err)
		}
	}
	prompt, ghNotice := m.cfg.Prompt, ""
	switch prompt {
	case "-":
		prompt = ""
	case "":
		// the block fits this host and this folder,
		// read once the folder is back.
		st := m.cfg.Setup(t.Cwd)
		prompt = Prompt(st)
		if st.GitHub && st.GH != "" {
			ghNotice = GHNotice(st.GH)
		}
		if m.cfg.ProjectPrompt != nil {
			if pp := m.cfg.ProjectPrompt(threadID); pp != "" {
				prompt += "\n- " + pp
			}
		}
	}
	s.changeTools = m.cfg.MCPURL != ""
	s.viewTools = m.cfg.MCPURL != ""
	if t.ViewOn() && m.cfg.MCPURL != "" {
		prompt = strings.TrimSpace(prompt + "\n\n" + ViewPrompt)
	}
	l.SystemPrompt = prompt
	// what Fyr adds to each request of this process.
	s.ov, s.disallowed = newOverhead(), l.DisallowedTools
	if ad, err := m.adapter(p); err == nil {
		s.ov.staticKey = staticKey(ad.ID(), prompt, s.toolsHash, l.DisallowedTools)
	}
	s.ov.staticPrompt = prompt
	// The CLI connects its MCP servers while it starts, before initialize,
	// so the token must be valid before the process exists (SPEC 16.2).
	if s.token != "" {
		m.mu.Lock()
		m.tokens[s.token] = threadID
		m.mu.Unlock()
	}
	dropToken := func() {
		m.mu.Lock()
		delete(m.tokens, s.token)
		m.mu.Unlock()
	}
	// precedence from lowest to highest is
	// fyrd's env (minus launcher, credential and folder-unset vars), then the
	// folder's allowed direnv (minus launcher and provider credential vars so
	// Fyr's profile config still wins), then host job limits, then the
	// profile's own variables (and finally the adapter's auth/endpoint).
	var env []string
	if m.cfg.FolderEnv != nil {
		set, unset := m.cfg.FolderEnv(t.Cwd)
		drop := slices.Concat(launchenv.Names, ad.Caps().CredentialVars)
		env = append(env, launchenv.Without(set, drop)...)
		l.Unset = unset
	}
	m.mu.Lock()
	jobEnv := m.cfg.JobEnv
	m.mu.Unlock()
	if jobEnv != nil {
		env = append(env, jobEnv()...)
	}
	l.Env = append(env, p.Env...)
	if err := ctx.Err(); err != nil {
		dropToken()
		closeLog()
		return nil, err
	}
	// the CLI and everything it starts run in the thread's cgroup.
	if m.cfg.Cgroups != nil {
		l.Cgroup, l.Wrap = m.cfg.Cgroups.Launch(threadID)
		s.cgroup = l.Cgroup != "" || len(l.Wrap) > 0
	}
	if m.cfg.Runner != nil {
		// the runner holds the process; the note lets the next fyrd
		// adopt it.
		l.Runner, l.ProcID, l.RunnerKey = m.cfg.Runner, s.proc, threadID
		l.Meta, _ = json.Marshal(procMeta{Thread: threadID, CLI: ad.ID(), Token: s.token, Effort: l.Effort,
			ViewTools: s.viewTools, ChangeTools: s.changeTools, Cgroup: s.cgroup, Tools: s.toolsHash, Timers: s.timers,
			MCP: l.MCPConfigFile != ""})
	}
	c, err := ad.Start(l, m.handlers(s))
	if err != nil {
		dropToken()
		m.releaseCgroup(s)
		closeLog()
		// the runner holds a live process for this thread; link
		// to it instead of a second one. A handover needs its own process.
		var ex *runner.ExistsError
		if errors.As(err, &ex) && !handover {
			return m.adoptExisting(threadID, ex.ID)
		}
		return nil, err
	}
	s.c = c
	answer, err := m.initialize(ctx, threadID, c, checkpoints(s.viewTools || s.changeTools))
	if err != nil {
		c.Kill()
		<-c.Done()
		if p := pipeOf(s); p != nil {
			p.Forget()
		}
		dropToken()
		m.releaseCgroup(s)
		closeLog()
		if perr := c.Err(); perr != nil {
			// The CLI's own words, e.g. "No conversation found".
			return nil, fmt.Errorf("initialize: %w (%s)", err, strings.TrimSpace(perr.Error()))
		}
		return nil, fmt.Errorf("initialize: %w", err)
	}
	// the commands and skills the composer offers.
	if cmds := commandsOf(answer); cmds != nil && m.cfg.OnCommands != nil {
		m.cfg.OnCommands(threadID, p.ID, t.Cwd, cmds)
	}
	if ghNotice != "" && m.host != nil {
		// one [Fyr] line, said once while it holds;
		// not under the caller's locks.
		go m.host.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindSetup, Thread: threadID, Args: ghNotice})
	}
	started = true
	return s, nil
}

// Stop ends a thread's process; open questions die with it.
func (m *Manager) Stop(threadID string) {
	m.mu.Lock()
	s := m.sessions[threadID]
	if s != nil {
		// remove the session before closing its
		// input so a following send never attaches to the closing/exited
		// process while its reader goroutine is still draining.
		delete(m.sessions, threadID)
	}
	m.mu.Unlock()
	if s != nil {
		m.stopSession(s)
	}
}

func (m *Manager) stopSession(s *session) {
	m.endHolds(s, holdProcessGone) // a settle or archive drops its wait
	m.closeInput(s)
	select {
	case <-s.c.Done():
	case <-time.After(m.stopGrace()):
		s.c.Kill()
	}
}

// Closing says that fyrd began to stop. A process that dies
// from here on is the shutdown's (at a reboot the system ends fyrd and the
// agents together), and no notice starts an agent: it waits for the next fyrd.
func (m *Manager) Closing() {
	m.mu.Lock()
	m.closing = true
	m.mu.Unlock()
}

// StopAll ends every process, for shutdown. With a runner it ends none: it lets go of each, and the next fyrd adopts them.
//
// it returns once the reader of each process it ended
// is done too, so every observation of that process (the run's end, a lost
// message) has landed and been sent to the clients. Stop waits only for the
// process: its reader may still be applying what the process said last.
func (m *Manager) StopAll() {
	m.mu.Lock()
	// before quit closes: a start that quit ends must read as the shutdown's.
	m.stopping, m.closing = true, true
	m.quitOnce.Do(func() { close(m.quit) })
	inFlight := make([]*starting, 0, len(m.starting))
	for _, st := range m.starting {
		inFlight = append(inFlight, st)
	}
	type stopTarget struct {
		id   string
		s    *session
		gone chan struct{}
	}
	type waitGone struct {
		id   string
		gone chan struct{}
	}
	targets := make([]stopTarget, 0, len(m.sessions))
	var gone []waitGone
	var held []*runner.Conn
	for id, s := range m.sessions {
		gone = append(gone, waitGone{id: id, gone: s.gone})
		if p := pipeOf(s); p != nil {
			held = append(held, p)
			continue
		}
		targets = append(targets, stopTarget{id: id, s: s, gone: s.gone})
	}
	m.mu.Unlock()
	// V0.start-survives-update: a delivery under way ends first, so its
	// message is either with the process and recorded so, or still pending
	// for the next fyrd; so is the owner's Stop of a start.
	if !m.waitHanded(time.After(m.stopGrace())) {
		log.Printf("agent: a delivery did not end during shutdown")
	}
	for _, p := range held {
		p.Detach()
	}
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(s *session) {
			defer wg.Done()
			m.stopSession(s)
		}(t.s)
	}
	wg.Wait()
	deadline := time.After(m.stopGrace()) // never wait without a bound (#39)
	for _, st := range inFlight {
		select {
		case <-st.done:
		case <-deadline:
			log.Printf("agent: an in-flight start did not end during shutdown")
			return
		}
	}
	for _, g := range gone {
		select {
		case <-g.gone:
		case <-deadline:
			log.Printf("thread %s: the reader of its stopped process did not end", g.id)
			return
		}
	}
	// a reader that ended may have begun to deliver again what its process
	// never read.
	if !m.waitHanded(deadline) {
		log.Printf("agent: a delivery did not end during shutdown")
	}
}

// handOver counts a delivery until done is called; StopAll waits for it.
func (m *Manager) handOver() (done func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handing++
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.handing--; m.handing == 0 && m.handed != nil {
			close(m.handed)
			m.handed = nil
		}
	}
}

// waitHanded waits until no delivery is under way; false when deadline came
// first.
func (m *Manager) waitHanded(deadline <-chan time.Time) bool {
	m.mu.Lock()
	if m.handing == 0 {
		m.mu.Unlock()
		return true
	}
	if m.handed == nil {
		m.handed = make(chan struct{})
	}
	ch := m.handed
	m.mu.Unlock()
	select {
	case <-ch:
		return true
	case <-deadline:
		return false
	}
}

// ending says that fyrd stops: a start that fails from here on is the
// shutdown's, as a process that dies is.
func (m *Manager) ending() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closing
}

// LeftoverCLIs are the CLIs the leftover tracker must never take for
// leftovers: each live session's pid, and 0 for a session whose pid
// is unknown or a CLI that is starting (the tracker then leaves that thread's
// cgroup alone).
func (m *Manager) LeftoverCLIs() map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]int{}
	for th := range m.starting {
		out[th] = 0
	}
	for th, s := range m.sessions {
		out[th] = 0
		if ls, ok := s.c.(cli.LinkedSession); ok && ls.Pid() > 0 {
			out[th] = ls.Pid()
		}
	}
	return out
}

// CLIs are the pids of the live agent CLIs by thread, for a host without the
// cgroup tree to read each thread's process tree; a
// session that does not know its pid is left out.
func (m *Manager) CLIs() map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]int{}
	for th, s := range m.sessions {
		if ls, ok := s.c.(cli.LinkedSession); ok && ls.Pid() > 0 {
			out[th] = ls.Pid()
		}
	}
	return out
}
