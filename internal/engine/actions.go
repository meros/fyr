package engine

import (
	"context"
	"errors"

	"github.com/meros/fyr/internal/core"
)

// Actions (SPEC 0.5 V0.60, #31; the model is in core/actionspec.go): the agent
// declares them on a change, the thread or its live view; the owner presses
// them (the Input action.run, core/kinds.go); Fyr runs them as effects
// (effects.go). Three ways: a Fyr effect, an exact script, or a prompt for an
// agent. Every Fyr effect runs through runFyr, whoever started it.

// ScriptRunner runs a script action; tests replace it.
type ScriptRunner func(ctx context.Context, dir string, argv []string) (out string, exit int, err error)

// canonicalArgs puts a PR URL in the one form gh is given; the reducer
// checks the rest of the args.
func canonicalArgs(args map[string]any) error {
	if pr, ok := args["pr"].(string); ok && pr != "" {
		canon, ok := core.CanonicalPR(pr)
		if !ok {
			return errors.New("args.pr must be a GitHub pull request URL")
		}
		args["pr"] = canon
	}
	return nil
}
