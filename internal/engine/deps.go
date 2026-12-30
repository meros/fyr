package engine

import (
	"context"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
)

// The engine's dependencies on the rest of the host. The host's
// wiring (cmd/fyrd) sets each group once, as one value, before it serves;
// tests set the fields they need. Every group is embedded in Engine, or in
// its Guard (JobDeps, ClassDeps), so its fields read as e.X. What the guard
// reads and does on the host is one value, Guard.Mech.
//
// The lock rule: the engine calls every func and method in these
// groups without e.mu. They take their own locks (the agent manager's, the
// pool's, the job tracker's, the sampler's) and may call back into the
// engine; under e.mu that is the cycle that hung fyrd on 17 Nov (#206).
// guardDeps (deps_test.go) checks every func field, every method of
// Guard.Mech, and the hooks set on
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
	// ActiveRuns are the ids of sha's pull_request runs still going whose
	// workflow file is one of workflows.
	ActiveRuns(ctx context.Context, repo, sha string, workflows []string) ([]string, error)
	// CoverRuns records that a passed train stands in for the runs ids of
	// repo: cancelled or still going, their checks no longer count.
	CoverRuns(repo string, ids []string) error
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
	// UpdateComing: an update installs soon or now, so no merge train starts.
	UpdateComing func() bool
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

// JobDeps are what Fyr knows of the threads' heavy jobs beside the host: what
// it measured of a job since its admission, what admission predicts of a class
// and what a job is. The host itself is Guard.Mech. All optional.
type JobDeps struct {
	// SlotActive tells when a held slot last ran a heavy job (#174: the
	// job tracker's last heavy command or busy reading).
	SlotActive func(owner string) (time.Time, bool)
	// SlotGrowth is how much a holder's memory grew since its grant (decision
	// 0029 S2).
	SlotGrowth func(owner string) uint64
	// SlotOver says whether a holder's job is heavier than predicted (its
	// class, live and predicted cost; decision 0029 S3).
	SlotOver func(owner string) (class string, live, predicted float64, over bool)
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
	// RerunWall is the learned wall time (p90) of thread's admitted job's
	// class; false while unknown.
	RerunWall func(thread string) (time.Duration, bool)
	// RerunRaise raises the learned peak of thread's admitted job's class
	// (×1.2), before its admission goes back.
	RerunRaise func(thread string)
	// LateAdmitted hears that thread's flagged work was admitted late under
	// class: the job records and the job's cgroup take it
	// as a gate's admission, needle the text its processes are found by.
	LateAdmitted func(thread, class, needle string)
	// GuardService says thread's heavy job or flagged work is a service (a dev
	// stack, `docker compose up`): the guard never freezes it (decision 0036
	// (D), E4). Nil: nothing is a service.
	GuardService func(thread string) bool
	// JobElsewhere says thread's job is a client whose heavy work runs outside
	// the agents' slice (a nix build under nix-daemon): the guard does not
	// freeze it. Nil: no job is.
	JobElsewhere func(thread string) bool
}

// ClassDeps are the classes of heavy work, learned or named by the owner, and
// the owner's commands that change them. All optional.
type ClassDeps struct {
	// HeavySoft says a class is learned: it never waits.
	HeavySoft func(class string) bool
	// HeavyRefused counts a refusal of an added pattern.
	HeavyRefused func(class string)
	HeavyRemove  func(pattern string) bool
	// JobReset forgets a learned class (the owner's Reset).
	JobReset func(class string) bool
	// ServicePatterns adds or removes a service pattern.
	ServicePatterns func(add, remove string) error
	// UndeclaredSettings sets the detector of undeclared work.
	UndeclaredSettings func(args map[string]any) error
	// RerunMatch is the owner's entry that a job's heavy class or command
	// matches, "" for none. Nil: nothing is killed for a rerun.
	RerunMatch func(class, command string) string
	// RerunSet is the owner's add or remove (host.rerunClasses).
	RerunSet func(args map[string]any) error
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
