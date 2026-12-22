package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// goal is the agent's one tool for its goal (V0.goals-record).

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
	Title  string      `json:"title" desc:"A short title for the goal, when the owner gave none."`
	Point  string      `json:"point" desc:"The id of the point to link work to."`
	Change string      `json:"change" desc:"The change that serves the point: its id, key or PR URL."`
	Thread string      `json:"thread" desc:"The thread the change or the work is in. Default: this thread."`
}

func goalTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.Goal, "The goal this thread is in: what must be true for it to be done (its points) and the threads that work on it. Call it with nothing to read it. points writes the list: a new point is {text}, an edit is {id, text}. Link the work to its point with point and a change (or a thread; with neither, this thread), because Fyr works out from merged changes when a point is done. The owner's words and their own checks are kept, only the owner ticks a check, and only they make or finish a goal.",
		func(_ context.Context, self string, a goalArgs) (string, error) {
			id, title, ok := h.GoalOf(self)
			if !ok {
				return "", errors.New("this thread is in no goal; only the owner makes one or puts a thread in it")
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
				if err := h.ApplyGoal(self, id, core.KindGoalLink, core.Args{"point": a.Point, "thread": th, "change": a.Change}); err != nil {
					return "", err
				}
			} else if th != "" || a.Change != "" {
				return "", errors.New("point says which point the work is for")
			}
			text, ok := h.GoalText(self, id)
			if !ok {
				return "", fmt.Errorf("the goal %q is gone", title)
			}
			return text, nil
		})
}
