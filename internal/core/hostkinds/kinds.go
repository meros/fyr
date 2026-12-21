// Package hostkinds names the owner's host commands (V0.core-hostkinds) and
// holds the rules of the host marks. A host command changes the host's own
// setup, outside the state of any record, and its reply waits for its run.
// Core never reads them: the engine declares each one, with its typed args,
// their check and its run, in internal/engine/hostcmd_*.go; the fronts and
// the tests send them by these names.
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
