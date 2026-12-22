package engine

import (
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
	case core.EffectAutoMergeSet: // V0.102: the owner's setting
		req := ef.AsRun().Request
		repo, _ := req.Args["repo"].(string)
		on, _ := req.Args["on"].(bool)
		if err := e.setAutoMerge(repo, on); err != nil {
			return fail(500, err.Error())
		}
		reply.Result = e.AutoMergeRepos()
	}
	return reply
}
