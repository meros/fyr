package engine

import (
	"context"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
)

// The engine's dependencies on the rest of the host. The host's
// wiring (cmd/fyrd) sets each group once, as one value, before it serves;
// tests set the fields they need. Every group is embedded in Engine, or in
// its Guard (SlotDeps, UndeclaredDeps, RerunDeps), so its fields read as e.X.
//
// The lock rule: the engine calls every func and method in these
// groups without e.mu. They take their own locks (the agent manager's, the
// pool's, the job tracker's, the sampler's) and may call back into the
// engine; under e.mu that is the cycle that hung fyrd on 17 Nov (#206).
// guardDeps (deps_test.go) checks every func field, and the hooks set on
// Engine and its Guard themselves (SubagentLive, FolderEnv, RunProbe,
// RootPrompt, FetchIcon).
//
// A field left nil turns its feature off, as each one says.

// AgentState is a snapshot of one thread's agent process state for
// thread-state invariant checks.
type AgentState struct {
	Live      bool
	Starting  bool
	TurnLive  bool
	Asks      []string
	Outbox    []string
	BG        int
	LastOut   time.Time
	OpenTools int
	Judging   int
	// Answered: the turn's last output is the agent's reply; its silence is not a stuck run.
	Answered bool
}

// WorkPlace gives a context whose commands start outside fyrd's own cgroup,
// in the agents' slice: for each command that runs a project's code
// (V0.work-out-of-fyrd). nil starts them where fyrd runs.
type WorkPlace func(context.Context) context.Context

// In is ctx at the place.
func (p WorkPlace) In(ctx context.Context) context.Context {
	if p == nil {
		return ctx
	}
	return p(ctx)
}

// AgentDeps are the agents and what the owner's thread commands check.
type AgentDeps struct {
	// Agents runs agent effects (*agent.Manager).
	Agents Agents
	// Place is where a project's code that the engine starts runs.
	Place WorkPlace
	// AgentInspect snapshots live agent processes and starts in flight, with
	// no I/O. Optional.
	AgentInspect func() map[string]AgentState
	// Titler makes a thread title from its conversation; nil: this
	// host makes none.
	Titler Titler
	// Searcher picks threads for the owner's words; nil: this
	// host has no AI search.
	Searcher Searcher
	// Providers runs the provider commands' effect (3.16); nil: this host
	// has no providers.
	Providers Providers
	// AttachmentExists checks ids in thread.create and thread.send.
	AttachmentExists func(id string) bool
	// ProfileExists checks the target of thread.handover; nil
	// accepts any.
	ProfileExists func(id string) bool
	// ProfileList returns the host's configured profiles (decision 0046) for server-side provider isolation and policy
	// resolution; nil skips provider-list checks.
	ProfileList func() []provider.Profile
	// HandoverIn starts the session of a thread handed in from another host
	// (the agent manager's 3-rung ladder); HandIn
	// calls it. nil: this host takes no hand-ins.
	HandoverIn func(threadID string, req core.HandoverInReq) (core.HandoverInResult, error)
	// AccountOf names the account a profile runs on, as its quota identity
	// (two profiles on one login give one); nil or "" takes the profile id.
	AccountOf func(profile string) string
	// SystemAgentResolve names the provider and the model a system job runs
	// on now, or why it cannot run; nil: Settings shows the
	// setting only.
	SystemAgentResolve func(job string) (profile, model string, err error)
	// SystemAgentProviders lists the providers the setting can pick.
	SystemAgentProviders func() []SystemProvider
	// QuotaReset resolves a provider's quota window reset time; nil refuses quota watches.
	QuotaReset func(ctx context.Context, provider, window string) (resolvedWindow string, resetsAt time.Time, err error)
	// QuotaSnapshot reads the cached quota statuses without network I/O.
	QuotaSnapshot func() []quota.Status
}

// OutsideDeps are the effects outside the host and who hears of changes.
type OutsideDeps struct {
	// Effects performs approved async effects (SPEC 5.10), e.g. pr.merge.
	Effects EffectRunner
	// OnPR is called when a thread gets a new PR, so the poller looks now.
	OnPR func(threadID string)
	// OwnerPR is OnPR for a thread the owner looks at (change.refresh): the
	// read also runs while the budget holds the polls back. nil: OnPR.
	OwnerPR func(threadID string)
	// RefreshPR reads the thread's PRs now and returns when Fyr has them, or
	// when ctx ends. nil: Fyr goes by its last read.
	RefreshPR func(ctx context.Context, threadID string)
	// Forge is the code host: it opens PRs, reads a
	// PR's files at a merge ask and serves the merge
	// train. nil: this host cannot open PRs via MCP, the merge card shows
	// only the agent's brief, and the train cancels no runner job.
	Forge Forge
	// OnAttention is called when a thread's attention state changes (push). prev is "" for a new thread.
	OnAttention func(d api.Thread, prev core.State)
}

// Forge is the code host the engine reaches past the host, by what the
// engine does with it; GitHub (*github.Client) is fyrd's. It takes its own
// locks: the engine calls it without e.mu.
type Forge interface {
	// MergeChecked reads the PR at url again and merges it with method
	// unless the host would refuse, or its head is not head.
	MergeChecked(ctx context.Context, url, method, head string) (string, error)
	// RerunFailed re-runs the failed runs of the PR's head.
	RerunFailed(ctx context.Context, url string) (string, error)
	// CreatePR opens a pull request from the checkout req.Dir and returns
	// its URL.
	CreatePR(ctx context.Context, req PRCreate) (string, error)
	// MergeFacts reads a PR's files, and its diff when diff.
	MergeFacts(ctx context.Context, url string, diff bool) (core.MergeFacts, string, error)
	// CommitStatus is the state of the newest commit status name on sha.
	CommitStatus(ctx context.Context, repo, sha, name string) (string, error)
	// ActiveRuns are the ids of sha's pull_request runs still going.
	ActiveRuns(ctx context.Context, repo, sha string) ([]string, error)
	// CancelRun cancels the run id of repo.
	CancelRun(ctx context.Context, repo, id string) error
	// UpdateBranch merges the PR's base branch into its head branch on GitHub,
	// bound to expectedHead, and returns the resulting head commit SHA.
	UpdateBranch(ctx context.Context, url, expectedHead string) (string, error)
	// MergedHeads are those of cs that are the head of a merged PR of their
	// repo, read in one call.
	MergedHeads(ctx context.Context, cs []core.RepoCommit) (map[core.RepoCommit]bool, error)
}

// DeployDeps are the deployer's; nil: this host
// deploys nothing.
type DeployDeps struct {
	// DeployGate checks a checkout before Fyr approves a deploy ask by
	// itself: its HEAD, or why the ask waits for the owner. nil:
	// no deploy ask is approved by itself.
	DeployGate func(ctx context.Context, dir string) (commit, why string)
	// DeployBusy: a deploy builds or a new build waits out its probation.
	DeployBusy func() bool
	// DeployNow runs host.deployNow's effect: the deployer stops its
	// drain.
	DeployNow func() error
	// UpdateNow runs host.updateNow's effect: install the newest
	// release now.
	UpdateNow func() error
	// SetupFix runs host.setupFix's effect (decision 0037): one setup wizard
	// fix action on this host.
	SetupFix func(action string, args map[string]any) (any, error)
}

// SlotDeps are the heavy-job measures and controls beside the pool
// (decision 0029). All optional.
type SlotDeps struct {
	// SlotActive tells when a held slot last ran a heavy job (#174: the
	// job tracker's last heavy command or busy reading).
	SlotActive func(owner string) (time.Time, bool)
	// SlotSignals and SlotGrowth feed decision 0029 S2's memory guard:
	// the host's measures and how much a holder's memory grew.
	SlotSignals func() resource.Signals
	SlotGrowth  func(owner string) uint64
	SlotPolicy  resource.Policy
	// Decision 0029 S3: SlotOver says whether a holder's job is heavier than predicted (its
	// class, live and predicted cost); JobReset forgets a learned class
	// (the owner's Reset).
	SlotOver func(owner string) (class string, live, predicted float64, over bool)
	JobReset func(class string) bool
	// SlotAIMD adapts the pool's budget at each tick (decision 0029 S4).
	SlotAIMD *guard.AIMD
	// SlotClassNeed is the need of thread's heavy command
	// of class, as admission predicts it (the gate admits a heavier second
	// command for the difference); SlotBaseline takes thread's job baseline at
	// the gate's grant (its memory and CPU so far, and memory.peak reset).
	SlotClassNeed func(thread, class string) resource.Need
	// SlotClassTiny says thread's heavy command of class
	// proves tiny memory (Learned.TinyMemory), so the memory gate skips
	// recovery draining and mild memory short for it.
	SlotClassTiny func(thread, class string) bool
	SlotBaseline  func(thread string)
	// Decision 0029 S5: freeze and thaw a holder's job (its own cgroup, not
	// its CLI).
	SlotFreeze func(owner string) bool
	SlotThaw   func(owner string)
	// SlotEmpty says the frozen job cgroup of owner holds no process any more
	// (its job ended): the freeze holds nothing and is released.
	SlotEmpty func(owner string) bool
	// decision 0036 E3, E6: SlotMem is a thread's memory now,
	// kept at a freeze for the wake rule; FrozenUsec is how long a thread's
	// job (or undeclared work) cgroup has been frozen in all (frozen_usec),
	// false where the kernel does not say.
	SlotMem    func(thread string) uint64
	FrozenUsec func(thread string, undeclared bool) (uint64, bool)
	// GuardService says thread's heavy job or flagged work is a service (a dev
	// stack, `docker compose up`): the guard never freezes it (decision 0036
	// (D), E4). Nil until the service class lands; then nothing is a service.
	GuardService func(thread string) bool
	// JobElsewhere says thread's job is a client whose heavy work runs outside
	// the agents' slice (a nix build under nix-daemon): the guard does not
	// freeze it. Nil: no job is.
	JobElsewhere func(thread string) bool
}

// UndeclaredDeps are for heavy work nobody declared. Undeclared lists
// the flagged threads (the detector's published view); UndeclaredFreeze and
// UndeclaredThaw move a thread's undeclared work in and out of its frozen
// cgroup; the others are the owner's commands. All optional.
type UndeclaredDeps struct {
	Undeclared       func() []resource.Undeclared
	UndeclaredFreeze func(thread string) bool
	UndeclaredThaw   func(thread string)
	// UndeclaredEmpty says the frozen cgroup of thread holds no process any
	// more (its work ended): the freeze holds nothing and is released.
	UndeclaredEmpty func(thread string) bool
	// UndeclaredRootsMem is the resident memory of the roots of thread's
	// episode and their descendants; false when thread is not flagged
	// (the work holds little of the thread's memory).
	UndeclaredRootsMem func(thread string) (uint64, bool)
	// UndeclaredFlagNow flags at once the thread whose work grew most over
	// the memory threshold, without the detector's window, and returns it
	// ("" for none).
	UndeclaredFlagNow func() string
	// Decision 0032 slice 2: UndeclaredUnits lists the parts of a thread's
	// undeclared work, UndeclaredRotate lets one run and freezes the others,
	// and UndeclaredFaults is what the thread has read back so far, in bytes.
	UndeclaredUnits    func(thread string) []resource.WorkUnit
	UndeclaredRotate   func(thread string, units []resource.WorkUnit, active int) bool
	UndeclaredFaults   func(thread string) uint64
	UndeclaredSettings func(args map[string]any) error
	HeavyRemove        func(pattern string) bool
	// ServicePatterns adds or removes a service pattern.
	ServicePatterns func(add, remove string) error
	HeavyRefused    func(class string)
	// HeavySoft says a class is learned: it never waits.
	HeavySoft func(class string) bool
	// LateAdmitted hears that thread's flagged work was admitted late under
	// class: the job records and the job's cgroup take it
	// as a gate's admission, needle the text its processes are found by.
	LateAdmitted func(thread, class, needle string)
}

// QuietDeps report the CPU time a thread and everything it started
// used so far (false without cgroups: no detection then), and whether its
// work is frozen. Optional.
type QuietDeps struct {
	ThreadCPUTime func(thread string) (time.Duration, bool)
	ThreadFrozen  func(thread string) bool
}

// LeftoverDeps track leftover processes and temporary files.
// LeftoverSweep looks now (a run ended, a thread settled); the others are
// the owner's commands and the agent's keep_process. All optional.
type LeftoverDeps struct {
	LeftoverSweep   func()
	LeftoverEnd     func(id string) error
	LeftoverKeep    func(id string, d time.Duration) error
	LeftoverDeclare func(thread string, pid int, match string, d time.Duration, why string) error
	TempRemove      func(path string) error
	// ThreadPorts is the TCP ports the thread's processes listen on; nil when the host cannot tell.
	ThreadPorts func(thread string) []int
}
