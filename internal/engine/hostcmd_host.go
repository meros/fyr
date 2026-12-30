package engine

import (
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

// The owner's presses on what the host found and on its settings: a
// leftover process or temporary folder, an invariant's card, auto-deploy, the
// freeze of all work and the system agents.

// idArgs are the args of a command on one listed item: its id.
type idArgs struct{ ID string }

// keepArgs are host.leftoverKeep's: the leftover and how long it may stay.
type keepArgs struct {
	ID    string
	Hours float64
}

// pathArgs are host.tempRemove's: an absolute path the host listed.
type pathArgs struct{ Path string }

// onArgs are the args of a switch.
type onArgs struct{ On bool }

// systemAgentsArgs are host.systemAgents': the job ("" for all of them) and
// its provider and model, or Clear to drop the job's own choice.
type systemAgentsArgs struct {
	Job, Profile, Model string
	Clear               bool
}

// parseID reads {id}: 1 to 64 characters; what names the item for the
// owner's error.
func parseID(what string) func(core.Args) (idArgs, error) {
	return func(a core.Args) (idArgs, error) {
		id := strings.TrimSpace(a.Str("id"))
		if id == "" || len(id) > 64 {
			return idArgs{}, badArgs("id must name %s", what)
		}
		return idArgs{id}, nil
	}
}

func parseOn(a core.Args) (onArgs, error) {
	on, ok := a["on"].(bool)
	if !ok {
		return onArgs{}, badArgs("on must be true or false")
	}
	return onArgs{on}, nil
}

func init() {
	// The invariants: Fix it starts a thread in the host's Fyr checkout with
	// the evidence; Dismiss closes the card for a day. Fyr never starts the
	// fix by itself.
	hostCommand(hostkinds.KindInvariantFix, parseID("an invariant"), func(e *Engine, _ core.Input, a idArgs) api.Reply {
		r := e.invariantFix(a.ID)
		if !r.OK {
			return r
		}
		return api.Reply{OK: true, Status: 200, ThreadID: r.ThreadID, Result: r.Result}
	})
	hostCommand(hostkinds.KindInvariantDismiss, parseID("an invariant"), func(e *Engine, _ core.Input, a idArgs) api.Reply {
		if err := e.invariantDismiss(a.ID); err != nil {
			return failed(404, err.Error())
		}
		return done(map[string]any{"id": a.ID})
	})

	// Leftovers: End and Keep of one leftover process, Remove of a listed
	// temporary folder.
	hostCommand(hostkinds.KindLeftoverEnd, parseID("a leftover process"), func(e *Engine, _ core.Input, a idArgs) api.Reply {
		if e.LeftoverEnd == nil {
			return failed(409, "This host does not track leftover processes")
		}
		if err := e.LeftoverEnd(a.ID); err != nil {
			return failed(404, err.Error())
		}
		return done(map[string]any{"id": a.ID})
	})
	hostCommand(hostkinds.KindLeftoverKeep, func(a core.Args) (keepArgs, error) {
		id, err := parseID("a leftover process")(a)
		if err != nil {
			return keepArgs{}, err
		}
		k := keepArgs{ID: id.ID, Hours: 24}
		if v, ok := a["hours"]; ok {
			f, ok := v.(float64)
			if !ok || f <= 0 || f > 168 {
				return keepArgs{}, badArgs("hours must be above 0 and at most 168")
			}
			k.Hours = f
		}
		return k, nil
	}, func(e *Engine, _ core.Input, a keepArgs) api.Reply {
		if e.LeftoverKeep == nil {
			return failed(409, "This host does not track leftover processes")
		}
		if err := e.LeftoverKeep(a.ID, time.Duration(a.Hours*float64(time.Hour))); err != nil {
			return failed(404, err.Error())
		}
		return done(map[string]any{"id": a.ID, "hours": a.Hours})
	})
	hostCommand(hostkinds.KindTempRemove, func(a core.Args) (pathArgs, error) {
		p := strings.TrimSpace(a.Str("path"))
		if !strings.HasPrefix(p, "/") || len(p) > 1000 {
			return pathArgs{}, badArgs("path must be an absolute path of a listed folder")
		}
		return pathArgs{p}, nil
	}, func(e *Engine, _ core.Input, a pathArgs) api.Reply {
		if e.TempRemove == nil {
			return failed(409, "This host lists no temporary folders")
		}
		if err := e.TempRemove(a.Path); err != nil {
			return failed(409, err.Error())
		}
		return done(map[string]any{"path": a.Path})
	})

	// The owner's settings.
	hostCommand(hostkinds.KindAutoDeploySet, parseOn, func(e *Engine, _ core.Input, a onArgs) api.Reply {
		if err := e.setAutoDeploy(a.On); err != nil {
			return failed(500, err.Error())
		}
		return done(e.AutoDeploy())
	})
	hostCommand(hostkinds.KindFreezeAllSet, parseOn, func(e *Engine, _ core.Input, a onArgs) api.Reply {
		if err := e.setFreezeAll(a.On); err != nil {
			return failed(500, err.Error())
		}
		return done(e.FreezeAll())
	})
	hostCommand(hostkinds.KindWakeGoOn, func(core.Args) (struct{}, error) { return struct{}{}, nil }, func(e *Engine, _ core.Input, _ struct{}) api.Reply {
		return done(e.Sleep.GoOn())
	})
	hostCommand(hostkinds.KindSystemAgentsSet, func(a core.Args) (systemAgentsArgs, error) {
		job := strings.TrimSpace(a.Str("job"))
		if job != "" && !core.IsSystemJob(job) {
			return systemAgentsArgs{}, badArgs("unknown system job %q", job)
		}
		clr, _ := a["clear"].(bool)
		return systemAgentsArgs{Job: job, Clear: clr,
			Profile: strings.TrimSpace(a.Str("profile")), Model: strings.TrimSpace(a.Str("model"))}, nil
	}, func(e *Engine, _ core.Input, a systemAgentsArgs) api.Reply {
		if err := e.setSystemAgents(a.Job, core.SystemAgentChoice{Profile: a.Profile, Model: a.Model}, a.Clear); err != nil {
			return failed(400, err.Error())
		}
		return done(e.SystemAgentsView())
	})
}
