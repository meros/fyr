package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

type runRequestArgs struct {
	Command    string `json:"command" mcp:"required" desc:"The shell text to run, exactly as the owner sees it. Several lines are one script; it stops at the first error."`
	Why        string `json:"why" mcp:"required" desc:"One line the owner reads before pressing Run: what it does and why you need it."`
	Root       bool   `json:"root" desc:"Run the whole script as root through pkexec (instead of sudo)."`
	Cwd        string `json:"cwd" desc:"The folder to run in; default this thread's folder."`
	TimeoutSec int    `json:"timeoutSec" desc:"The time limit, default 600, at most 3600."`
	ID         string `json:"id" desc:"Optional: the same id again replaces that request."`
	Optional   bool   `json:"optional" desc:"Nothing waits on it: a chip under your newest message instead of a card in the owner's dock and Your move, gone when the next turn starts if it did not run."`
	Settle     bool   `json:"settle" desc:"The command is your last step: when it exits 0 the thread's work is delivered, Fyr acts as if you called settle_request {kind: \"ran\"} and the result does not wake you; a failure still does."`
	Alongside  bool   `json:"alongside" desc:"Keep your earlier cards that the owner has not run yet. Without it this card replaces them, so the owner never runs a command you have moved past. Set it only when the owner must run both."`
}

// runRequestTool is run_request (SPEC V0.149).
func runRequestTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.RunRequest, RunRequestDesc, func(_ context.Context, th string, a runRequestArgs) (string, error) {
		req := core.RunRequestArgs{ID: a.ID, Command: a.Command, Why: a.Why, Cwd: a.Cwd, Root: a.Root, Optional: a.Optional, Alongside: a.Alongside, Settle: a.Settle, TimeoutSec: a.TimeoutSec}
		if req.Settle { // V0.delivered: the project's setting, read now as for a merge ask
			req.SettleAuto = h.SettlesOnRequest(th)
		}
		if req.Root {
			h.RootPromptWhy() // V0.root-prompt-off-lock: the DTO the Apply sends reads it
		}
		out, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindRunRequest, Thread: th, Args: req})
		if err != nil {
			return "", err
		}
		// V0.run-card-replaces: say which earlier cards this one replaced.
		replaced := ""
		if rep, ok := out.(core.OfferReply); ok && len(rep.Replaced) > 0 {
			qs := make([]string, len(rep.Replaced))
			for i, w := range rep.Replaced {
				qs[i] = fmt.Sprintf("%q", w)
			}
			replaced = fmt.Sprintf(" It replaced your earlier cards that the owner had not run (%s): they are gone, so put everything the owner must run now in this one.", strings.Join(qs, ", "))
		}
		how := "Run"
		if req.Root {
			how = "Run as root"
			if why := h.RootPromptWhy(); why != "" {
				how += fmt.Sprintf(" (it cannot run as root here now: %s; the card tells the owner to copy it)", why)
			}
		}
		if req.Optional {
			return fmt.Sprintf("The owner sees it as a chip under your newest message, with %s, until the next turn starts. If they run it, the exit code and the output arrive as a message starting with [Fyr].", how), nil
		}
		if req.Settle {
			return fmt.Sprintf("The owner sees a Run card with %s. When it exits 0 the thread's work is delivered and you are not woken; a failure or Not now arrives as a message starting with [Fyr].%s End your turn.", how, replaced), nil
		}
		return fmt.Sprintf("The owner sees a Run card with %s. When they run it, the exit code and the output arrive as a message starting with [Fyr] (a run that lasts over 10 s also tells you once when it started); if they choose Not now, you hear that too.%s End your turn or do other work meanwhile.", how, replaced), nil
	})
}

// RunRequestDesc is run_request's description (V0.149).
const RunRequestDesc = "Ask the owner to run a command: Fyr shows a Run card in this thread (and in Needs you) with the full command, this host, the folder and why. The owner presses Run (or Run as root), Copy or Not now; Fyr runs exactly the command shown with bash -euo pipefail -c on this host, streams the output into the card, and sends you the exit code and the output's tail as a [Fyr] message. Use it whenever you would otherwise write \"run this\" or a `! cmd` block. Put several commands in one command (one script). Never write sudo: pass root: true and Fyr runs the whole script as root through pkexec, whose password prompt shows on this host's screen."
