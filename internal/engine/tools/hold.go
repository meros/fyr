package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// thread_hold (V0.hold-and-stopped): the agent's way to pause threads and to
// let them go on, instead of a message that says "pause".

// holdHost is what thread_hold does on the engine.
type holdHost interface {
	// HoldThreads puts ids on hold, or resumes them, for the agent of self;
	// with goal it takes the other open threads of self's goal. It says per
	// thread what happened.
	HoldThreads(self string, ids []string, goal bool, why string, resume bool) ([]HoldOutcome, error)
}

// HoldOutcome is what happened to one thread: Err is why it was left alone.
type HoldOutcome struct{ ID, Title, Err string }

func threadHoldTool(h Host) mcp.Tool {
	type args struct {
		Why     string   `json:"why" desc:"Why, in a few words the owner reads on the row: \"the host is short on memory\". Not with resume."`
		Threads []string `json:"threads" desc:"The threads, by id. Default: this thread."`
		Goal    bool     `json:"goal" desc:"Every other open thread of this thread's goal."`
		Resume  bool     `json:"resume" desc:"End the hold instead: each thread's agent is woken and goes on."`
	}
	return mcp.Typed(toolname.ThreadHold, "Pause threads: Fyr shows them as On hold with your why, tells a working agent to stop and start nothing, and settles none of them until the hold ends. An idle thread is not woken. Use it when the owner says pause, instead of messages with thread_send, and on this thread (no threads) when you were told to wait for a go. resume: true ends it and wakes each agent; resume a few at a time when they must not all run at once. You may hold and resume this thread, the threads it started and those in its goal. The owner's own hold, only they end.",
		func(_ context.Context, self string, a args) (string, error) {
			if a.Goal && len(a.Threads) > 0 {
				return "", errors.New("give threads or goal, not both")
			}
			why := strings.TrimSpace(a.Why)
			if !a.Resume && why == "" {
				return "", errors.New("why is required: the owner reads it on the row")
			}
			ids := a.Threads
			if len(ids) == 0 && !a.Goal {
				ids = []string{self}
			}
			out, err := h.HoldThreads(self, ids, a.Goal, why, a.Resume)
			if err != nil {
				return "", err
			}
			did := "On hold"
			if a.Resume {
				did = "Resumed"
			}
			var b strings.Builder
			n := 0
			for _, o := range out {
				if o.Err == "" {
					n++
					fmt.Fprintf(&b, "%s: %q (%s)\n", did, o.Title, o.ID)
				} else {
					fmt.Fprintf(&b, "Left alone: %q (%s): %s\n", o.Title, o.ID, o.Err)
				}
			}
			if n == 0 && len(out) > 0 {
				return "", errors.New(strings.TrimSpace(b.String()))
			}
			if len(out) == 0 {
				return "No other open thread in the goal.", nil
			}
			return strings.TrimSpace(b.String()), nil
		})
}
