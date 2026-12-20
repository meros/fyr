package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/meros/fyr/internal/engine/tools"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
)

// Tools registers the agent tools of SPEC 0.5 V0.12 on an MCP server.
func (e *Engine) Tools(s *mcp.Server) {
	e.changeTools(s) // V0.59
	s.Add(e.showTool())
	e.viewTools(s)
	e.threadTools(s)
	s.Add(e.goalTool()) // V0.goals-record
	e.setupTools(s)     // V0.116
	e.playbookTools(s)  // V0.project-playbook
	e.hostSetupTools(s) // V0.208
	e.leftoverTools(s)  // V0.176
	// V0.engine-tools: the tools that need only Apply, read queries and the
	// methods of tools.Host (ask, change_list, fyr_state, issue_link,
	// offer_action, run_request, settle_request, thread_read, threads, watch).
	tools.Register(s, e)
	for name, instead := range Retired {
		s.Retire(name, instead)
	}
}

// Retired are the tools V0.one-tool-vocabulary removed, each with the line
// that names its replacement: an agent that read the old list hears it when
// it calls one.
var Retired = map[string]string{
	"effect_request": `ask with change_request instead: {change: <the PR URL or the change>, ask: "merge", args?: {method, head}} to merge, or {ask: "fyr.deploy", args: {dir?, tests?}} to deploy Fyr from a thread on Fyr's own repo.`,
	"settle_when":    `arm watch with then "settle" instead: {when: {kind: "workDone"}} for done, {when: {kind: "changeReached", change, phase: "landed"}} for merged or a change's phase. When your work is done, call settle_request.`,
	"slot_acquire":   "nothing to call: Fyr admits a heavy command by itself when you run it.",
	"slot_release":   "nothing to call: an admission ends by itself when the work stops.",
	"pr_link":        "call change_open {pr} instead.",
}

// PinNote tells the agent that its settle waits: the owner pinned the
// thread, and only the owner settles a pinned thread (V0.106).
func (e *Engine) PinNote(th string) string {
	if t, ok := e.Thread(th); ok && t.PinnedAt != nil {
		return " The owner pinned this thread: it does not settle while pinned, and unpin drops this condition."
	}
	return ""
}

// ResolveQuotaWhen resolves every WhenQuota node in w against the host's quota
// service (without e.mu), filling Provider, Window and At or refusing with the
// reason (V0.quota-reset-wake).
func (e *Engine) ResolveQuotaWhen(ctx context.Context, th string, w *core.When) error {
	for i := range w.All {
		if err := e.ResolveQuotaWhen(ctx, th, &w.All[i]); err != nil {
			return err
		}
	}
	for i := range w.Any {
		if err := e.ResolveQuotaWhen(ctx, th, &w.Any[i]); err != nil {
			return err
		}
	}
	if w.Not != nil {
		if err := e.ResolveQuotaWhen(ctx, th, w.Not); err != nil {
			return err
		}
	}
	if w.Kind != core.WhenQuota {
		return nil
	}
	prov, win, at, err := e.resolveQuotaReset(ctx, th, w.Provider, w.Window)
	if err != nil {
		if errors.Is(err, core.ErrBadArgs) {
			return errors.New("quota needs a provider")
		}
		return fmt.Errorf("cannot arm quota watch: %w", err)
	}
	w.Provider, w.Window, w.At = prov, win, &at
	return nil
}

// obj, str and sArg are the schema and argument helpers of the tools that
// stay in the engine (tools.Obj, tools.Str, tools.SArg).
func obj(props map[string]any, required ...string) map[string]any {
	return tools.Obj(props, required...)
}

func str(desc string) map[string]any { return tools.Str(desc) }

func sArg(a map[string]any, k string) string { return tools.SArg(a, k) }

// SettlesOnRequest reports that the thread's project settles on the agent's
// request (V0.settle-request).
func (e *Engine) SettlesOnRequest(th string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.threads[th]
	return t != nil && e.resolveProjectByIDLocked(t.ProjectID).SettlesOnRequest()
}

// Clock is the engine's now, for tools.Host (Now is the field that sets it).
func (e *Engine) Clock() time.Time { return e.Now() }

// RootPromptWhy is rootPrompt for tools.Host (RootPrompt is the hook field).
func (e *Engine) RootPromptWhy() string { return e.rootPrompt() }

// ReadMessages is the last want messages of a thread as thread_read shows
// them, and whether older events were left unread (V0.thread-read-messages).
func (e *Engine) ReadMessages(id string, want int) (string, bool, error) {
	evs, more, err := e.lastMessages(id, want)
	if err != nil {
		return "", false, err
	}
	return threadText(evs), more, nil
}
