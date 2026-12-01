// Package hostkinds holds the owner's host commands (V0.core-hostkinds):
// the provider registry, deploy and update now, the setup wizard's fixes,
// the host order and the host marks. They change no record of the state, only
// the host's own setup, through their effects. Core never reads them: they
// register their InputKinds with core.RegisterKind, and the engine imports
// this package for the effects it runs.
package hostkinds

import (
	"fmt"
	"time"

	"github.com/meros/fyr/internal/core"
)

// The host commands whose reply waits for their effect (#48,
// InputKind.Await): the provider commands (V0.50) and host setup commands
// change the host's own setup, outside the state, and report what they did.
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

// The effects of the host kinds; Request carries the command.
const (
	EffectProvider core.EffectKind = "provider"
	// EffectDeployNow stops a deploy's drain (V0.83).
	EffectDeployNow core.EffectKind = "deploy.now"
	// EffectUpdateNow starts the install of the newest release (V0.126).
	EffectUpdateNow core.EffectKind = "update.now"
	// EffectHostSetupFix runs a setup wizard fix action on the host (decision 0037).
	EffectHostSetupFix core.EffectKind = "host.setupFix"
)

// ownerOnly: only the owner sends these; no agent tool does.
var ownerOnly = []string{core.ByOwner}

// reject is core's rejection of an Input with code.
func reject(code core.RejectCode, format string, a ...any) *core.Rejection {
	return &core.Rejection{Code: code, Reason: fmt.Sprintf(format, a...)}
}

func init() {
	command := func(eff core.EffectKind) func(core.Rec, core.Input, time.Time) (core.Result, error) {
		return func(_ core.Rec, in core.Input, _ time.Time) (core.Result, error) {
			return core.Result{Effects: []core.Effect{{Kind: eff, Request: &core.EffectReq{Action: in.Kind, Args: core.MapArgs(in)}}}}, nil
		}
	}
	for _, name := range ProviderKinds {
		core.RegisterKind(&core.InputKind{Name: name, On: core.RecHost, From: ownerOnly, Await: true, Reduce: command(EffectProvider)})
	}
	// V0.83: only the owner forces a deploy; no agent tool sends it.
	core.RegisterKind(&core.InputKind{Name: KindDeployNow, On: core.RecHost, From: ownerOnly, Await: true, Reduce: func(core.Rec, core.Input, time.Time) (core.Result, error) {
		return core.Result{Effects: []core.Effect{{Kind: EffectDeployNow}}}, nil
	}})
	// V0.126: only the owner leaves a local build or updates outside the
	// quiet period; an agent asks fyr.deploy instead.
	core.RegisterKind(&core.InputKind{Name: KindUpdateNow, On: core.RecHost, From: ownerOnly, Await: true, Reduce: func(core.Rec, core.Input, time.Time) (core.Result, error) {
		return core.Result{Effects: []core.Effect{{Kind: EffectUpdateNow}}}, nil
	}})
	// Decision 0037: the setup wizard's fixes are owner-only host commands.
	core.RegisterKind(&core.InputKind{Name: KindHostSetupFix, On: core.RecHost, From: ownerOnly, Await: true, Reduce: command(EffectHostSetupFix)})
}
