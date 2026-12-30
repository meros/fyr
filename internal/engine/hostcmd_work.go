package engine

import (
	"errors"
	"strings"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

// The owner's say over heavy work on the host: the queue of heavy jobs
//  and of slots, learned job classes (decision 0029
// S3), learned heavy commands and the undeclared-work thresholds, service patterns and the classes the guard
// may kill and rerun. The runs call into the host's
// guard; this file only declares the commands.

const maxSlotOrder = 500

// trimmedArg is a's string k without surrounding space, or "" when it is
// longer than max.
func trimmedArg(a core.Args, k string, max int) string {
	s := strings.TrimSpace(a.Str(k))
	if len(s) > max {
		return ""
	}
	return s
}

// jobResetArgs are host.jobReset's: the learned class to forget.
type jobResetArgs struct{ Class string }

// heavyQueueArgs are host.heavyQueue's: the waiting thread and Run now
// (core.HeavyFront) or Cancel (core.HeavyCancel).
type heavyQueueArgs struct{ Thread, Action string }

// patternArgs are host.heavyRemove's: the learned command to forget.
type patternArgs struct{ Pattern string }

// addRemoveArgs are host.servicePatterns' and host.rerunClasses': one
// entry to add or remove.
type addRemoveArgs struct{ Add, Remove string }

// undeclaredArgs are host.undeclaredSettings': the thresholds the owner
// sets; nil leaves one as it is.
type undeclaredArgs struct {
	On                 *bool
	CPU, Memory, After *float64
}

// slotOrderArgs are host.slotOrder's: the queued threads, first first.
type slotOrderArgs struct{ Owners []string }

func init() {
	hostCommand(hostkinds.KindJobReset, func(a core.Args) (jobResetArgs, error) {
		c := strings.TrimSpace(a.Str("class"))
		if c == "" || len(c) > 300 {
			return jobResetArgs{}, badArgs("class must name a learned job class")
		}
		return jobResetArgs{c}, nil
	}, func(e *Engine, _ core.Input, a jobResetArgs) api.Reply {
		if e.JobReset == nil || !e.JobReset(a.Class) {
			return failed(404, "No learned job class "+a.Class)
		}
		return done(map[string]any{"class": a.Class})
	})

	hostCommand(hostkinds.KindHeavyQueue, func(a core.Args) (heavyQueueArgs, error) {
		th, act := strings.TrimSpace(a.Str("thread")), a.Str("action")
		if th == "" || (act != core.HeavyFront && act != core.HeavyCancel) {
			return heavyQueueArgs{}, badArgs("host.heavyQueue needs a thread and an action (%s or %s)", core.HeavyFront, core.HeavyCancel)
		}
		return heavyQueueArgs{th, act}, nil
	}, func(e *Engine, _ core.Input, a heavyQueueArgs) api.Reply {
		var err error
		if a.Action == core.HeavyCancel {
			err = e.HeavyCancel(a.Thread)
		} else {
			err = e.HeavyFront(a.Thread)
		}
		if errors.Is(err, ErrNotWaiting) {
			return failed(409, err.Error())
		}
		if err != nil {
			return failed(500, err.Error())
		}
		return done(e.HeavyQueue())
	})

	hostCommand(hostkinds.KindCalmLine, func(a core.Args) (heavyQueueArgs, error) {
		th, act := strings.TrimSpace(a.Str("thread")), a.Str("action")
		if th == "" || (act != CalmFirst && act != CalmEnd && act != CalmDrop) {
			return heavyQueueArgs{}, badArgs("host.calmLine needs a thread and an action (%s, %s or %s)", CalmFirst, CalmEnd, CalmDrop)
		}
		return heavyQueueArgs{th, act}, nil
	}, func(e *Engine, _ core.Input, a heavyQueueArgs) api.Reply {
		if err := e.Calm.Press(a.Thread, a.Action); errors.Is(err, ErrNotInCalmLine) {
			return failed(409, err.Error())
		} else if err != nil {
			return failed(500, err.Error())
		}
		return done(e.Calm.View())
	})

	hostCommand(hostkinds.KindSlotOrderSet, func(a core.Args) (slotOrderArgs, error) {
		raw, ok := a["owners"].([]any)
		if !ok || len(raw) > maxSlotOrder {
			return slotOrderArgs{}, badArgs("owners must be a list of at most %d queued thread ids", maxSlotOrder)
		}
		var o slotOrderArgs
		for _, x := range raw {
			if s, _ := x.(string); strings.TrimSpace(s) != "" {
				o.Owners = append(o.Owners, strings.TrimSpace(s))
			}
		}
		return o, nil
	}, func(e *Engine, _ core.Input, a slotOrderArgs) api.Reply {
		if e.Slots == nil || e.Slots.Off() {
			return failed(409, "This host has no slots for heavy jobs")
		}
		return done(e.Slots.Reorder(a.Owners))
	})

	hostCommand(hostkinds.KindHeavyRemove, func(a core.Args) (patternArgs, error) {
		p := trimmedArg(a, "pattern", 300)
		if p == "" {
			return patternArgs{}, badArgs("pattern must name an added pattern")
		}
		return patternArgs{p}, nil
	}, func(e *Engine, _ core.Input, a patternArgs) api.Reply {
		if e.HeavyRemove == nil || !e.HeavyRemove(a.Pattern) {
			return failed(404, "No such heavy command")
		}
		return done(map[string]any{"pattern": a.Pattern})
	})

	hostCommand(hostkinds.KindServicePatterns, func(a core.Args) (addRemoveArgs, error) {
		add, remove := trimmedArg(a, "add", 300), trimmedArg(a, "remove", 300)
		if add == "" && remove == "" {
			return addRemoveArgs{}, badArgs("add or remove a pattern")
		}
		return addRemoveArgs{add, remove}, nil
	}, func(e *Engine, _ core.Input, a addRemoveArgs) api.Reply {
		if e.ServicePatterns == nil {
			return failed(409, "This host keeps no service patterns")
		}
		if err := e.ServicePatterns(a.Add, a.Remove); err != nil {
			return failed(400, err.Error())
		}
		return done(map[string]any{"add": a.Add, "remove": a.Remove})
	})

	hostCommand(hostkinds.KindRerunClasses, func(a core.Args) (addRemoveArgs, error) {
		add, remove := trimmedArg(a, "add", 200), trimmedArg(a, "remove", 200)
		if (add == "") == (remove == "") {
			return addRemoveArgs{}, badArgs("give add or remove: one class of 1 to 200 characters")
		}
		return addRemoveArgs{add, remove}, nil
	}, func(e *Engine, _ core.Input, a addRemoveArgs) api.Reply {
		if e.RerunSet == nil {
			return failed(409, "This host cannot kill and rerun jobs")
		}
		m := map[string]any{"add": a.Add}
		if a.Remove != "" {
			m = map[string]any{"remove": a.Remove}
		}
		if err := e.RerunSet(m); err != nil {
			return failed(400, err.Error())
		}
		return done(m)
	})

	hostCommand(hostkinds.KindUndeclaredSettings, parseUndeclared, func(e *Engine, _ core.Input, a undeclaredArgs) api.Reply {
		if e.UndeclaredSettings == nil {
			return failed(409, "This host cannot change these settings")
		}
		m := a.Map()
		if err := e.UndeclaredSettings(m); err != nil {
			return failed(400, err.Error())
		}
		return done(m)
	})
}

// parseUndeclared reads host.undeclaredSettings' args: on, cpu and memory
// (a share above 0 and at most 1) and after (30 to 120 seconds), each
// optional, at least one given.
func parseUndeclared(a core.Args) (undeclaredArgs, error) {
	var u undeclaredArgs
	if v, ok := a["on"]; ok {
		b, ok := v.(bool)
		if !ok {
			return u, badArgs("on must be true or false")
		}
		u.On = &b
	}
	for _, s := range []struct {
		k string
		p **float64
	}{{"cpu", &u.CPU}, {"memory", &u.Memory}} {
		if v, ok := a[s.k]; ok {
			f, ok := v.(float64)
			if !ok || f <= 0 || f > 1 {
				return u, badArgs("%s must be a share above 0 and at most 1", s.k)
			}
			*s.p = &f
		}
	}
	if v, ok := a["after"]; ok {
		f, ok := v.(float64)
		if !ok || f < 30 || f > 120 {
			return u, badArgs("after must be 30 to 120 seconds")
		}
		u.After = &f
	}
	if u == (undeclaredArgs{}) {
		return u, badArgs("nothing to set")
	}
	return u, nil
}

// Map is u as the host's settings take it: only the keys the owner set.
func (u undeclaredArgs) Map() map[string]any {
	m := map[string]any{}
	if u.On != nil {
		m["on"] = *u.On
	}
	if u.CPU != nil {
		m["cpu"] = *u.CPU
	}
	if u.Memory != nil {
		m["memory"] = *u.Memory
	}
	if u.After != nil {
		m["after"] = *u.After
	}
	return m
}
