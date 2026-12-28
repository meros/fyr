package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// goal is the agent's one tool for its goal.

// goalHost is what goal reads and does on the engine.
type goalHost interface {
	// GoalOf is the id and title of the goal thread self is in.
	GoalOf(self string) (id, title string, ok bool)
	// ApplyGoal applies an agent's change of kind to the goal id.
	ApplyGoal(self, id, kind string, args core.Args) error
	// GoalText is the goal id as self reads it; false when it is gone.
	GoalText(self, id string) (string, bool)
	// ResolveWorkspaceChange resolves a change ref inside self's workspace.
	ResolveWorkspaceChange(self, ref string, allowMissing bool) (core.ChangeRef, error)
	// WorkspaceTry assembles _try-* for self's workspace and opens an owner Run card.
	WorkspaceTry(ctx context.Context, self string, allowDirtyHead bool, why string) (string, error)
}

type goalPoint struct {
	ID     string  `json:"id,omitempty" desc:"The point to change; leave it out for a new one."`
	Text   *string `json:"text,omitempty" desc:"One short line in the owner's terms: what is true when it is done."`
	Check  *bool   `json:"check,omitempty" desc:"Only the owner can judge it, for example how it feels on their phone."`
	Remove bool    `json:"remove,omitempty"`
	// Restore is the owner's (core.PointArg); an agent's is passed on.
	Restore bool `json:"restore,omitempty" mcp:"hidden"`
}

type goalDepArg struct {
	From   string `json:"from" mcp:"required" desc:"Downstream change that waits to merge: <thread>/<change>, <project>:<branch>, <owner/repo>#<N>, or a change id/key in this thread."`
	After  string `json:"after" mcp:"required" desc:"Upstream change that must land first: <thread>/<change>, <project>:<branch>, <owner/repo>#<N>, or a change id/key in this workspace."`
	Remove bool   `json:"remove,omitempty" desc:"true to remove this dependency."`
}

type goalArgs struct {
	Points []goalPoint  `json:"points"`
	Title  string       `json:"title" desc:"A short title for the workspace, when the owner gave none."`
	Point  string       `json:"point" desc:"The id of the point to link work to."`
	Change string       `json:"change" desc:"The change that serves the point: its id, key or PR URL."`
	Run    string       `json:"run" desc:"The id of an owner-approved Run card (e.g. run-1) that serves the point."`
	Thread string       `json:"thread" desc:"The thread the change, Run card or work is in. Default: this thread."`
	Deps   []goalDepArg `json:"deps" desc:"Add or remove enforced cross-thread/cross-repo merge dependencies [{from, after, remove?}]; cycles are rejected."`
}

func workspaceTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.Workspace, "The workspace this thread is in: its projects, member threads, observed changes across repos, enforced merge dependencies (deps), and optional \"done when\" points. Call with nothing to read the live workspace manifest. points writes the list: a new point is {text}, an edit is {id, text}. Link work to a point with point and a change, an owner-approved Run card (run), or a thread (default: this thread), because Fyr works out from observed facts when a point is done. deps adds or removes enforced cross-thread/cross-repo merge dependencies [{from, after, remove?}]. The owner's words and checks are kept, only the owner ticks a check, and only they make or finish a workspace.",
		func(_ context.Context, self string, a goalArgs) (string, error) {
			id, title, ok := h.GoalOf(self)
			if !ok {
				return "", errors.New("this thread is in no workspace; only the owner makes one or puts a thread in it")
			}
			if a.Points != nil {
				ps := make([]core.PointArg, len(a.Points))
				for i, p := range a.Points {
					ps[i] = core.PointArg(p)
				}
				if err := h.ApplyGoal(self, id, core.KindGoalPoints, core.Args{"points": ps}); err != nil {
					return "", err
				}
			}
			if a.Title != "" {
				if err := h.ApplyGoal(self, id, core.KindGoalUpdate, core.Args{"title": a.Title}); err != nil {
					return "", err
				}
			}
			for _, d := range a.Deps {
				fromRef, err := h.ResolveWorkspaceChange(self, d.From, d.Remove)
				if err != nil {
					return "", fmt.Errorf("dep from %q: %w", d.From, err)
				}
				afterRef, err := h.ResolveWorkspaceChange(self, d.After, d.Remove)
				if err != nil {
					return "", fmt.Errorf("dep after %q: %w", d.After, err)
				}
				if err := h.ApplyGoal(self, id, core.KindGoalDep, core.Args{
					"fromThread":  fromRef.Thread,
					"fromChange":  fromRef.Change,
					"afterThread": afterRef.Thread,
					"afterChange": afterRef.Change,
					"remove":      d.Remove,
				}); err != nil {
					return "", err
				}
			}
			th := a.Thread
			if a.Point != "" {
				if th == "" {
					th = self
				}
				if err := h.ApplyGoal(self, id, core.KindGoalLink, core.Args{"point": a.Point, "thread": th, "change": a.Change, "run": a.Run}); err != nil {
					return "", err
				}
			} else if th != "" || a.Change != "" || a.Run != "" {
				return "", errors.New("point says which point the work is for")
			}
			text, ok := h.GoalText(self, id)
			if !ok {
				return "", fmt.Errorf("the workspace %q is gone", title)
			}
			return text, nil
		})
}

type workspaceTryToolArgs struct {
	AllowDirtyHead bool   `json:"allowDirtyHead,omitempty" desc:"When a single branch has uncommitted edits, true confirms assembling its committed HEAD anyway. Ignored when combining 2+ branches."`
	Why            string `json:"why,omitempty" desc:"Optional short line explaining what this try build verifies."`
}

func workspaceTryTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.WorkspaceTry, "Assemble this workspace's active branches across its stack into detached ephemeral _try worktrees and open an owner-approved Run card with the stack's Try command and resolved FYR_WS_DIR_* environment paths. Dirty branches or merge conflicts are returned here before bothering the owner. Only the owner configures stack commands.",
		func(ctx context.Context, self string, a workspaceTryToolArgs) (string, error) {
			return h.WorkspaceTry(ctx, self, a.AllowDirtyHead, a.Why)
		})
}
