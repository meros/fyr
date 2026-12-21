package engine

import (
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

// The host's own setup: the provider registry (3.16), Restart now (V0.83),
// Update now (V0.126) and the setup wizard's fixes (decision 0037).
func init() {
	for _, name := range hostkinds.ProviderKinds {
		hostCommand(name, passArgs, func(e *Engine, in core.Input, a core.Args) api.Reply {
			if e.Providers == nil {
				return failed(404, "no providers on this host")
			}
			r := e.Providers.Run(api.Cmd{Action: in.Kind, Args: a})
			if r.Status == 0 {
				r.Status = 200
			}
			return r
		})
	}
	// V0.83: a deploy that waits for running threads switches at once.
	hostCommand(hostkinds.KindDeployNow, parseNoArgs, func(e *Engine, _ core.Input, _ noArgs) api.Reply {
		if e.DeployNow == nil {
			return failed(409, "This host runs no deploy")
		}
		if err := e.DeployNow(); err != nil {
			return failed(409, err.Error())
		}
		return done(nil)
	})
	// V0.126: install the newest CI release at once, ending a local build's
	// pause; an agent asks fyr.deploy instead.
	hostCommand(hostkinds.KindUpdateNow, parseNoArgs, func(e *Engine, _ core.Input, _ noArgs) api.Reply {
		if e.UpdateNow == nil {
			return failed(409, "This host has no release source")
		}
		if err := e.UpdateNow(); err != nil {
			return failed(409, err.Error())
		}
		return done(nil)
	})
	// Decision 0037: one setup wizard fix; the host reads its args.
	hostCommand(hostkinds.KindHostSetupFix, passArgs, func(e *Engine, _ core.Input, a core.Args) api.Reply {
		if e.SetupFix == nil {
			return failed(409, "This host does not run setup fixes")
		}
		res, err := e.SetupFix(a.Str("action"), a)
		if err != nil {
			return failed(400, err.Error())
		}
		return done(res)
	})
}
