// Package hostkinds names the owner's host commands (V0.core-hostkinds) and
// holds the rules of the host marks. A host command changes the host's own
// setup, outside the state of any record. Core never reads them: the engine
// declares each one, with its typed args, their check and its run, in
// internal/engine/hostcmd_*.go (host.setupRun and threads.handover in
// prepare.go); the fronts and the tests send them by these names.
package hostkinds

// The host's own setup.
const (
	// KindDeployNow is the owner's Restart now (V0.83): a deploy that
	// waits for running threads switches at once.
	KindDeployNow = "host.deployNow"
	// KindUpdateNow is the owner's Update now / Back to release (V0.126):
	// install the newest CI release at once, ending a local build's pause.
	KindUpdateNow = "host.updateNow"
	// KindHostSetupFix runs one setup wizard fix action on the host (decision 0037).
	KindHostSetupFix = "host.setupFix"
	// KindHostSetupRun starts this host's mark setup run (V0.208): a thread,
	// which the owner or the host starts.
	KindHostSetupRun = "host.setupRun"
	// KindThreadsHandover is the owner's one press that moves a set of
	// threads to one provider (V0.quota-account-out (3)): the engine applies
	// thread.handover to each, so each gets the handover it would get alone.
	// Its args are {profile, threads: [{id, model?, effort?}]}.
	KindThreadsHandover = "threads.handover"
)

// KindRefreshModels asks a provider for its models now (V0.120).
const KindRefreshModels = "provider.refreshModels"

// ProviderKinds are the provider registry's commands (3.16).
var ProviderKinds = []string{"provider.import", "provider.create", "provider.update", "provider.setKey",
	"provider.login", "provider.loginCode", "provider.loginCancel", "provider.delete", KindRefreshModels,
	// V0.provider-mcp: the provider's MCP servers.
	"provider.mcpList", "provider.mcpAdd", "provider.mcpRemove", "provider.mcpLogin", "provider.mcpLoginCode",
	"provider.mcpLoginCancel", "provider.mcpLogout"}

// The owner's values that every front writes to every host it follows.
const (
	// KindHostOrderSet is the owner's host order (V0.132, decision 0016):
	// which host is first, the default for anything that names none, on
	// every front. The newest (`at`) wins.
	KindHostOrderSet = "host.hostOrder"
	// KindProjectGroupsSet is the owner's project groups (decision 0047),
	// replicated across hosts, newest wins per group.
	KindProjectGroupsSet = "host.projectGroupsSet"
	// KindProjectGroupSetProviders is this host's own provider policy for a
	// project group (decision 0047).
	KindProjectGroupSetProviders = "projectGroup.setProviders"
)

// Heavy work on the host.
const (
	// KindJobReset is the owner's Reset of a learned job class (decision
	// 0029 S3): its cost goes back to the prior until it is learned again.
	KindJobReset = "host.jobReset"
	// KindHeavyQueue is the owner's Run now or Cancel of a waiting heavy job
	// (V0.heavy-queue), so no agent jumps the queue or drops another's job.
	KindHeavyQueue = "host.heavyQueue"
	// KindSlotOrderSet is the owner's order of the queue for heavy-job slots
	// (V0.137): which queued thread gets the next free slot.
	KindSlotOrderSet = "host.slotOrder"
	// KindHeavyRemove removes a learned heavy command (V0.164).
	KindHeavyRemove = "host.heavyRemove"
	// KindUndeclaredSettings sets the thresholds of undeclared heavy work
	// (V0.209).
	KindUndeclaredSettings = "host.undeclaredSettings"
	// KindServicePatterns adds or removes a service pattern (V0.services-not-jobs).
	KindServicePatterns = "host.servicePatterns"
	// KindRerunClasses adds or removes a class the guard may kill and rerun
	// (V0.rerun-classes).
	KindRerunClasses = "host.rerunClasses"
)

// The owner's presses on what the host found.
const (
	// KindInvariantFix is an invariant card's Fix it (V0.load-invariants,
	// V0.thread-invariants): a thread in the host's Fyr checkout with the
	// evidence. Fyr never starts the fix by itself.
	KindInvariantFix = "host.invariantFix"
	// KindInvariantDismiss closes an invariant's card; no card of it comes
	// for a day.
	KindInvariantDismiss = "host.invariantDismiss"
	// KindLeftoverEnd ends one leftover process (V0.176).
	KindLeftoverEnd = "host.leftoverEnd"
	// KindLeftoverKeep keeps one leftover process for some hours (V0.176).
	KindLeftoverKeep = "host.leftoverKeep"
	// KindTempRemove removes a listed temporary folder (V0.176).
	KindTempRemove = "host.tempRemove"
)

// The owner's settings of the host.
const (
	// KindAutoDeploySet switches auto-deploy (V0.111): Fyr approves an
	// agent's fyr.deploy ask itself once its gate passed the checkout.
	KindAutoDeploySet = "host.autoDeploy"
	// KindFreezeAllSet is the owner's freeze of all work on the host and its
	// thaw (V0.freeze-all).
	KindFreezeAllSet = "host.freezeAll"
	// KindSystemAgentsSet picks the provider and model of the calls Fyr
	// starts itself (V0.115), for all jobs or one.
	KindSystemAgentsSet = "host.systemAgents"
)
