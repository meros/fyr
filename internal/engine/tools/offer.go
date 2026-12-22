package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// offer_action (SPEC 0.5 V0.60, #31; V0.next-step-chips): the agent declares an
// optional next step on the thread or its live view.

type offerArgs struct {
	On         string   `json:"on" mcp:"required" desc:"\"thread\": a chip under your newest message, gone when the next turn starts. \"view\": your live view runs it from an element with data-action=\"<id>\" or fyr.run(\"<id>\")."`
	ID         string   `json:"id" mcp:"required" desc:"A short id, unique where it shows, for example \"fix-test\"."`
	Label      string   `json:"label" desc:"The chip's text, a verb first: \"Fix the failing test\"."`
	Run        string   `json:"run" desc:"agent (default): the press sends prompt. script: only on \"view\"; on the thread a command is run_request {optional: true}."`
	Prompt     string   `json:"prompt" desc:"agent: what the agent does when the owner presses it."`
	In         string   `json:"in" enum:"this|new" desc:"agent: this thread's agent (default) or a new thread in the same folder."`
	Settle     bool     `json:"settle" desc:"agent, with in: \"new\" on the thread only: true when the chip is your last step. When the owner's press starts the thread, Fyr acts as if you called settle_request and does not wake you; a failed start still does."`
	Argv       []string `json:"argv" desc:"script, on the view only: the program and its arguments."`
	Cwd        string   `json:"cwd" desc:"script, on the view only: the folder to run in."`
	TimeoutSec int      `json:"timeoutSec" desc:"script, on the view only: the time limit, default 600, at most 3600."`
	Remove     bool     `json:"remove"`
	// Keys offer_action no longer takes, refused with the way now.
	Bind    json.RawMessage `json:"bind" mcp:"hidden"`
	OnOk    json.RawMessage `json:"onOk" mcp:"hidden"`
	When    json.RawMessage `json:"when" mcp:"hidden"`
	Primary json.RawMessage `json:"primary" mcp:"hidden"`
}

func offerTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.OfferAction, OfferActionDesc, func(_ context.Context, th string, a offerArgs) (string, error) {
		if err := offerAllowed(a); err != nil {
			return "", err
		}
		o := core.ActionSpec{ID: a.ID, Label: a.Label, Run: core.RunKind(a.Run), Argv: a.Argv, Cwd: a.Cwd, Prompt: a.Prompt, In: a.In, TimeoutSec: a.TimeoutSec}
		if a.Settle { // V0.offer-new-settle: the project's setting, read now as for a merge ask
			o.Settle, o.SettleAuto = true, h.SettlesOnRequest(th)
		}
		if o.Run == "" {
			o.Run = core.RunAgent
		}
		out, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindActionOffer, Thread: th, Args: core.OfferArgs{On: a.On, Spec: o, Remove: a.Remove}})
		if err != nil {
			return "", err
		}
		r := out.(core.OfferReply)
		if r.Removed {
			return fmt.Sprintf("Removed %q from %s.", o.ID, r.Where), nil
		}
		if r.Where == core.OnThread {
			return fmt.Sprintf("The owner sees %q as a chip under your newest message, until the next turn starts. When they press it, its prompt arrives as a message.", r.Label), nil
		}
		return fmt.Sprintf("The owner sees %q on %s in Fyr. When they press it, the result arrives as a message starting with [Fyr].", r.Label, r.Where), nil
	}, mcp.Enum("on", core.OnThread, core.OnView), mcp.Enum("run", core.RunAgent, core.RunScript))
}

// OfferActionDesc is offer_action's description (V0.next-step-chips).
const OfferActionDesc = "Offer the owner an optional next step: a chip under your newest message that sends a prompt when pressed, to you (in: \"this\") or to a new thread in the same folder (in: \"new\"; add settle: true when handing the work to that thread is your last step, and its start settles this thread as settle_request would). Use it for an obvious next move the owner may want (fix the failing test, write the release notes); it never puts the thread in the owner's Your move, and it goes when the next turn starts. For a command use run_request (with optional: true when nothing waits on it); when you are blocked on the owner use ask or run_request. on: \"view\" declares an action your live view runs (data-action=\"<id>\" or fyr.run(\"<id>\")), a prompt or a script. The same id again replaces it; remove: true removes it. Fyr adds Merge, Re-run failed checks, Fix CI, Address review and Rebase to PRs itself."

// offerAllowed refuses what offer_action no longer takes (V0.next-step-chips
// (5)), each with the line that names the way now.
func offerAllowed(a offerArgs) error {
	if a.On != core.OnThread && a.On != core.OnView {
		return errors.New(`on is "thread" or "view": an action on a change is Fyr's own (Merge, Fix CI, …); for a command use run_request`)
	}
	for _, k := range []struct {
		name string
		v    json.RawMessage
	}{{"bind", a.Bind}, {"onOk", a.OnOk}, {"when", a.When}, {"primary", a.Primary}} {
		if k.v != nil && !a.Remove {
			return fmt.Errorf("offer_action no longer takes %s: a chip is a prompt; a command is run_request", k.name)
		}
	}
	if a.On == core.OnThread && a.Run == string(core.RunScript) && !a.Remove {
		return errors.New("a command on the thread is a Run card: call run_request {command, why, optional: true} instead of a script action")
	}
	return nil
}
