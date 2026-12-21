package engine

import (
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

// awaited runs one effect of an Await kind and gives the reply its outcome.
func (e *Engine) awaited(in core.Input, ef core.Effect, reply api.Reply) api.Reply {
	fail := func(status int, msg string) api.Reply { return api.Reply{Error: msg, Status: status} }
	switch ef.Kind {
	case core.EffectCancelMessage:
		if e.Agents == nil {
			return fail(409, "No agent runs this thread")
		}
		if err := e.Agents.Do(in.Thread, ef); err != nil {
			return fail(409, err.Error())
		}
	case core.EffectInvariantFix: // V0.load-invariants: the owner's Fix it
		id, _ := ef.Request.Args["id"].(string)
		r := e.invariantFix(id)
		if !r.OK {
			return r
		}
		reply.ThreadID, reply.Result = r.ThreadID, r.Result
	case core.EffectInvariantDismiss:
		id, _ := ef.Request.Args["id"].(string)
		if err := e.invariantDismiss(id); err != nil {
			return fail(404, err.Error())
		}
		reply.Result = map[string]any{"id": id}
	case core.EffectAutoMergeSet: // V0.102: the owner's setting
		repo, _ := ef.Request.Args["repo"].(string)
		on, _ := ef.Request.Args["on"].(bool)
		if err := e.setAutoMerge(repo, on); err != nil {
			return fail(500, err.Error())
		}
		reply.Result = e.AutoMergeRepos()
	case core.EffectFreezeAllSet: // V0.freeze-all: the owner's freeze of all work
		on, _ := ef.Request.Args["on"].(bool)
		if err := e.setFreezeAll(on); err != nil {
			return fail(500, err.Error())
		}
		reply.Result = e.FreezeAll()
	case core.EffectAutoDeploySet: // V0.111: the owner's setting
		on, _ := ef.Request.Args["on"].(bool)
		if err := e.setAutoDeploy(on); err != nil {
			return fail(500, err.Error())
		}
		reply.Result = e.AutoDeploy()
	case core.EffectLeftoverEnd: // V0.176
		id, _ := ef.Request.Args["id"].(string)
		if e.LeftoverEnd == nil {
			return fail(409, "This host does not track leftover processes")
		}
		if err := e.LeftoverEnd(id); err != nil {
			return fail(404, err.Error())
		}
		reply.Result = map[string]any{"id": id}
	case core.EffectLeftoverKeep:
		id, _ := ef.Request.Args["id"].(string)
		h, _ := ef.Request.Args["hours"].(float64)
		if e.LeftoverKeep == nil {
			return fail(409, "This host does not track leftover processes")
		}
		if err := e.LeftoverKeep(id, time.Duration(h*float64(time.Hour))); err != nil {
			return fail(404, err.Error())
		}
		reply.Result = map[string]any{"id": id, "hours": h}
	case core.EffectTempRemove:
		p, _ := ef.Request.Args["path"].(string)
		if e.TempRemove == nil {
			return fail(409, "This host lists no temporary folders")
		}
		if err := e.TempRemove(p); err != nil {
			return fail(409, err.Error())
		}
		reply.Result = map[string]any{"path": p}
	case core.EffectSystemAgentsSet: // V0.115: the owner's setting
		a := ef.Request.Args
		job, _ := a["job"].(string)
		clr, _ := a["clear"].(bool)
		p, _ := a["profile"].(string)
		m, _ := a["model"].(string)
		if err := e.setSystemAgents(job, core.SystemAgentChoice{Profile: p, Model: m}, clr); err != nil {
			return fail(400, err.Error())
		}
		reply.Result = e.SystemAgentsView()
	}
	return reply
}
