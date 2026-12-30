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

// toolsHost adapts *Engine to tools.Host without growing Engine's method count.
type toolsHost struct{ *Engine }

func (h toolsHost) ResolveWorkspaceChange(self, ref string, allowMissing bool) (core.ChangeRef, error) {
	return resolveWorkspaceChange(h.Engine, self, ref, allowMissing)
}

func (h toolsHost) ResolveDepWhen(thread string, w *core.When) ([]core.DepLandedFact, error) {
	return resolveDepWhen(h.Engine, thread, w)
}

func (h toolsHost) GiveBackQuiet(thread, rule string) (string, bool) {
	return h.Calm.GiveBack(thread, rule)
}

func (h toolsHost) CalmWaits(thread string) string { return h.Calm.Waits(thread) }

// Tools registers the agent MCP tools on an MCP server.
func (e *Engine) Tools(s *mcp.Server) {
	e.changeTools(s)                // change_open, change_update, change_request, pr_create
	tools.Register(s, toolsHost{e}) // every other tool, behind tools.Host

	for name, instead := range Retired {
		s.Retire(name, instead)
	}
}

// Retired are retired tool names, each with the line that names its
// replacement so an agent calling an old name is guided to the current one.
var Retired = map[string]string{
	"effect_request": `ask with change_request instead: {change: <the PR URL or the change>, ask: "merge", args?: {method, head}} to merge, or {ask: "fyr.deploy", args: {dir?, tests?}} to deploy Fyr from a thread on Fyr's own repo.`,
	"settle_when":    `arm watch with then "settle" instead: {when: {kind: "workDone"}} for done, {when: {kind: "changeReached", change, phase: "landed"}} for merged or a change's phase. When your work is done, call settle_request.`,
	"slot_acquire":   "nothing to call: Fyr admits a heavy command by itself when you run it.",
	"slot_release":   "nothing to call: an admission ends by itself when the work stops.",
	"pr_link":        "call change_open {pr} instead.",
}

// PinNote tells the agent that its settle waits: the owner pinned the
// thread, and only the owner settles a pinned thread.
func (e *Engine) PinNote(th string) string {
	if t, ok := e.Thread(th); ok && t.PinnedAt != nil {
		return " The owner pinned this thread: it does not settle while pinned, and unpin drops this condition."
	}
	return ""
}

// ResolveQuotaWhen resolves every WhenQuota node in w against the host's quota
// service (without e.mu), filling Provider, Window and At or refusing with the
// reason.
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

// SettlesOnRequest reports that the thread's project settles on the agent's
// request.
func (e *Engine) SettlesOnRequest(th string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.threads[th]
	return t != nil && e.resolveProjectByIDLocked(t.ProjectID).SettlesOnRequest()
}

// Clock is the engine's now, for tools.Host (Now is the field that sets it).
func (e *Engine) Clock() time.Time { return e.Now() }

// ReadMessages is the last want messages of a thread as thread_read shows
// them, and whether older events were left unread.
func (e *Engine) ReadMessages(id string, want int) (string, bool, error) {
	evs, more, err := e.lastMessages(id, want)
	if err != nil {
		return "", false, err
	}
	return threadText(evs), more, nil
}
