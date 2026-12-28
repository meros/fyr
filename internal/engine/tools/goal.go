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
}

type goalPoint struct {
	ID     string  `json:"id,omitempty" desc:"The point to change; leave it out for a new one."`
	Text   *string `json:"text,omitempty" desc:"One short line in the owner's terms: what is true when it is done."`
	Check  *bool   `json:"check,omitempty" desc:"Only the owner can judge it, for example how it feels on their phone."`
	Remove bool    `json:"remove,omitempty"`
	// Restore is the owner's (core.PointArg); an agent's is passed on.
	Restore bool `json:"restore,omitempty" mcp:"hidden"`
}

type goalArgs struct {
	Points []goalPoint `json:"points"`
	Title  string      `json:"title" desc:"A short title for the workspace, when the owner gave none."`
	Point  string      `json:"point" desc:"The id of the point to link work to."`
	Change string      `json:"change" desc:"The change that serves the point: its id, key or PR URL."`
	Run    string      `json:"run" desc:"The id of an owner-approved Run card (e.g. run-1) that serves the point."`
	Thread string      `json:"thread" desc:"The thread the change, Run card or work is in. Default: this thread."`
}

func workspaceTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.Workspace, "The workspace this thread is in: its projects, member threads, observed changes across repos, and optional \"done when\" points. Call with nothing to read the live workspace manifest. points writes the list: a new point is {text}, an edit is {id, text}. Link work to a point with point and a change, an owner-approved Run card (run), or a thread (default: this thread), because Fyr works out from observed facts when a point is done. The owner's words and checks are kept, only the owner ticks a check, and only they make or finish a workspace.",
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
