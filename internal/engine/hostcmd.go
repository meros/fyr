package engine

import (
	"fmt"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

// The owner's host commands: commands that change the host's own setup,
// outside the state of any record, and whose reply waits for their run
// (core.InputKind.Await on core.RecHost). hostCommand declares each one once,
// in the hostcmd_*.go files: its wire name (core/hostkinds), its typed args
// with their check, and its run. Only the owner sends them; no agent tool
// does. A command's access class is in internal/access's table, by name.

// hostCmd runs one declared host command with the args its kind's reduce
// parsed and checked (await, in submit.go).
type hostCmd func(e *Engine, in core.Input, args any) api.Reply

// hostCmds are the declared host commands by name.
var hostCmds = map[string]hostCmd{}

// hostCommand declares the owner's host command name. parse reads the
// command's args into A and checks them: its error rejects the command, as
// a reduce's does (badArgs is a 400). run does the work
// with the checked args; its reply is the command's, and its receipt is kept
// unless it is a 409 or a 5xx (A4).
func hostCommand[A any](name string, parse func(core.Args) (A, error), run func(e *Engine, in core.Input, a A) api.Reply) {
	if _, dup := hostCmds[name]; dup {
		panic("engine: host command declared twice: " + name)
	}
	core.RegisterKind(&core.InputKind{Name: name, On: core.RecHost, From: []string{core.ByOwner}, Await: true,
		Reduce: func(_ core.Rec, in core.Input, _ time.Time) (core.Result, error) {
			a, err := parse(core.MapArgs(in))
			if err != nil {
				return core.Result{}, err
			}
			return core.Result{Reply: a}, nil
		}})
	hostCmds[name] = func(e *Engine, in core.Input, args any) api.Reply { return run(e, in, args.(A)) }
}

// noArgs are the args of a host command that takes none.
type noArgs struct{}

func parseNoArgs(core.Args) (noArgs, error) { return noArgs{}, nil }

// passArgs hands a command's args to a host dependency that reads them
// itself (the provider registry, the setup wizard).
func passArgs(a core.Args) (core.Args, error) { return a, nil }

// badArgs rejects a command's args (a 400).
func badArgs(format string, a ...any) *core.Rejection {
	return &core.Rejection{Code: core.RejectBadArgs, Reason: fmt.Sprintf(format, a...)}
}

// done is a host command's reply with its result.
func done(result any) api.Reply { return api.Reply{OK: true, Status: 200, Result: result} }

// failed is a host command's reply when the host could not do it.
func failed(status int, msg string) api.Reply { return api.Reply{Error: msg, Status: status} }
