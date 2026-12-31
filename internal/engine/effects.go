package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/keptrun"
	"github.com/meros/fyr/internal/providerpick"
	"github.com/meros/fyr/internal/store"
)

// The effect runner (decision 0020 (3), SPEC 5.10): a reduce never does
// work; it returns effects, and Fyr runs them here. A durable effect (a
// merge, a script, a deploy) was stored with the reduce that returned it;
// the runner claims it before the work, so it runs at most once, also
// across a restart, and its result comes back as an effect.result Input.

// start runs a reduce's effects in order, in the background.
func (e *Engine) start(threadID string, effs []core.Effect) {
	if len(effs) == 0 {
		return
	}
	e.goBG(func() {
		for _, ef := range effs {
			if e.context().Err() != nil {
				return
			}
			e.runEffect(threadID, ef)
		}
	})
}

func (e *Engine) runEffect(threadID string, ef core.Effect) {
	if ef.Durable() {
		won, err := e.st.MoveEffect(ef.ID, store.EffectPending, store.EffectStarted, nil)
		if err != nil {
			log.Printf("thread %s: effect %s: %v", threadID, ef.ID, err)
		}
		if !won {
			return // another runner has it, or it ran already
		}
	}
	end := e.beginEffect(threadID, ef, keepsCommand(e, ef))
	res, later := e.do(threadID, ef)
	end()
	if later {
		e.st.MoveEffect(ef.ID, store.EffectStarted, store.EffectLater, nil)
		return
	}
	if res == nil {
		return
	}
	finishEffect(e, threadID, ef, *res)
}

// finishEffect stores a performed effect's result and lands it.
func finishEffect(e *Engine, threadID string, ef core.Effect, res core.EffectResult) {
	if ef.Durable() {
		// A restart in between landed it as lost: its result is not landed twice.
		won, err := e.st.MoveEffect(ef.ID, store.EffectStarted, store.EffectFinished, res)
		if err == nil && ef.Kind == core.EffectScript {
			e.Commands.Forget(ef.ID)
		}
		if !won {
			return
		}
	}
	e.land(threadID, res)
}

// land applies an effect's result through the path.
func (e *Engine) land(threadID string, r core.EffectResult) {
	if _, err := e.Apply(core.Input{Source: core.FromEffect(r.Effect.ID), Kind: core.KindEffectResult, Thread: threadID, Args: r}); err != nil {
		log.Printf("thread %s: result of effect %s: %v", threadID, r.Effect.ID, err)
		return
	}
	// kick the PR poller only after effect.result
	// has landed so an immediate MERGED observation cannot race ahead of it.
	if req := r.Effect.AsRun().Request; r.Effect.Kind == core.EffectRun && req != nil && e.OnPR != nil {
		if fx := core.FyrEffects[req.Action]; fx != nil && fx.OnPR {
			e.OnPR(threadID)
		}
	}
}

// do performs one effect. It returns the result to land, or nil when there
// is nothing to report, and later when the effect reports its own result
// (a deploy, from the next daemon).
func (e *Engine) do(threadID string, ef core.Effect) (*core.EffectResult, bool) {
	res := func(ok bool, exit int, text string) *core.EffectResult {
		return &core.EffectResult{Effect: ef, OK: ok, Exit: exit, Text: text}
	}
	switch ef.Kind {
	case core.EffectThread:
		cargs, err := childArgs(e, threadID, core.Args{"cwd": ef.AsThread().Cwd, "text": ef.AsSend().Text, "projectId": ef.AsThread().Project})
		if err != nil {
			return res(false, 0, err.Error()), false
		}
		r := e.Command(api.Cmd{CommandID: ef.ID, Action: "thread.create", Args: cargs})
		if !r.OK {
			return res(false, 0, r.Error), false
		}
		return res(true, 0, "Started thread "+r.ThreadID+"."), false
	case core.EffectScript:
		out, exit, err := e.runPress(threadID, ef) // streamed, stoppable, root through pkexec
		if errors.Is(err, keptrun.ErrDetached) {
			return nil, false // it stays started: the next fyrd follows it (ResumeEffects)
		}
		// decision 0053: a command may have merged or pushed
		// a branch, and no agent run follows a Run card that settles: read
		// git now, so its result reduces with what git shows.
		e.observeGit(threadID, nil)
		return res(err == nil, exit, out), false
	case core.EffectScriptStop:
		if ef.Press != nil {
			e.stopPress(threadID, ef.Press)
		}
		return nil, false
	case core.EffectGit:
		e.observeGit(threadID, ef.AsGit().Git)
		return nil, false
	case core.EffectChangeRefresh:
		// Refresh now reads git and GitHub now.
		// GitHub first: the read waits in the poller's queue, git runs here.
		if e.OwnerPR != nil {
			e.OwnerPR(threadID)
		} else if e.OnPR != nil {
			e.OnPR(threadID)
		}
		e.observeGit(threadID, nil)
		return nil, false
	case core.EffectTitle:
		if auto := ef.AsTitle().TitleAuto; auto != "" {
			e.goBG(func() { e.autoTitle(threadID, auto) }) // the effects after it do not wait
			return nil, false
		}
		e.regenerateTitle(threadID) // its result lands as a made title
		return nil, false
	case core.EffectMergeText:
		e.goBG(func() { e.readMergeText(threadID, ef.AsMergeText().Run) }) // it Applies its reading
		return nil, false
	case core.EffectRun:
		req := ef.AsRun().Request
		if req == nil {
			return nil, false
		}
		if req.Action == core.FyrDeploy { // one deploy at a time
			defer e.deployStarted(*req)()
		}
		ok, text, later := e.runFyr(threadID, *req, ef.ID)
		return res(ok, 0, text), later
	}
	if e.Agents == nil {
		return nil, false
	}
	if err := e.Agents.Do(threadID, ef); err != nil {
		log.Printf("thread %s: effect %s: %v", threadID, ef.Kind, err)
		return res(false, 0, err.Error()), false
	}
	if ef.Press != nil { // an agent action sent to this thread: the press ends
		return res(true, 0, ""), false
	}
	return nil, false
}

// childArgs completes the args of a thread that another thread starts
// (decision 0046): unless they
// name a profile, it resolves the target project (projectId or MatchFolder on
// cwd), and runs providerpick.Pick for it when providerpick.ChildPicks says
// so, instead of copying the parent's provider.
func childArgs(e *Engine, parent string, args core.Args) (core.Args, error) {
	p, ok := e.Thread(parent)
	if !ok {
		return args, nil
	}
	args["parent"] = parent
	if _, set := args["profile"]; !set {
		targetPr, _ := e.resolveProjectCopy(args.Str("projectId"), args.Str("cwd"))
		parentPr := e.projectForThread(parent)
		parentProf := p.Profile
		if parentProf == "" {
			parentProf = e.defaultProfile()
		}
		now := e.Now()
		c := providerpick.ChildCase{
			ParentDenied: e.checkProviderAllowed(parentProf, targetPr) != "",
			ParentOut:    e.knownOut(parentProf, now) != nil || core.AccountOut(&p, now),
		}
		if targetPr != nil {
			c.TargetProject = targetPr.ID
		}
		if parentPr != nil {
			c.ParentProject = parentPr.ID
		}
		c.Policy, _ = e.resolveProjectPolicy(targetPr)
		if providerpick.ChildPicks(c) {
			profID, model, effort, err := providerPicker{e}.forChild(targetPr, args.Str("model"))
			if err != nil {
				return nil, err
			}
			args["profile"] = profID
			if model != "" {
				args["model"] = model
			} else {
				delete(args, "model")
			}
			if effort != "" {
				args["effort"] = effort
			} else {
				delete(args, "effort")
			}
			return args, nil
		}
	}
	for k, v := range map[string]string{"profile": p.Profile, "model": p.Model, "effort": p.Effort} {
		if _, set := args[k]; !set && v != "" {
			args[k] = v
		}
	}
	return args, nil
}

// runFyr runs one Fyr effect, whoever started it. The args are completed
// and the guard is checked again first, as when it was offered (SPEC 5.10
// (4)).
func (e *Engine) runFyr(threadID string, req core.EffectReq, id string) (ok bool, text string, later bool) {
	t, found := e.Thread(threadID)
	if !found {
		return false, "The thread is gone.", false
	}
	fx := core.FyrEffects[req.Action]
	switch {
	case fx == nil:
		return false, fmt.Sprintf("Fyr has no effect %q.", req.Action), false
	case fx.Check(req.Args) != nil:
		return false, fx.Check(req.Args).Error() + ".", false
	}
	if why := fx.Guard(&t, req.Args); why != "" {
		return false, strings.TrimSuffix(why, ".") + ".", false
	}
	if e.Effects == nil {
		return false, "No effect runner is configured.", false
	}
	req.ID = id
	ctx, cancel := context.WithTimeout(e.context(), fx.Timeout)
	out, err := e.Effects.Run(ctx, threadID, req)
	cancel()
	if errors.Is(err, core.ErrReportLater) {
		return false, "", true
	}
	if err != nil {
		return false, err.Error(), false
	}
	return true, out, false
}

// Report lands the result of a Fyr effect that reports later (a deploy,
// from the daemon that runs the new build).
func (e *Engine) Report(threadID string, req core.EffectReq, allowed, ok bool, text string) {
	id := req.ID
	if id == "" { // a deploy started before effects had ids
		id = NewID("fx_")
	}
	r := core.EffectResult{Effect: core.Effect{ID: id, Kind: core.EffectRun, Allow: allowed, RunFx: &core.RunFx{Request: &req}}, OK: ok, Text: text}
	e.st.MoveEffect(id, store.EffectLater, store.EffectFinished, r)
	e.land(threadID, r)
}

// ResumeEffects finishes the durable effects the last run of the host left
// (at most once): a pending one runs now; a command that went on over the
// restart is followed to its end (V0.update-waits-for-work); another that had
// started is not run again and lands as lost; a finished one's stored result lands; one that
// reports later waits for its reporter. It also starts the other effects
// Load's restart reduces returned. Call it once, after Load, with the
// runners set.
func (e *Engine) ResumeEffects() error {
	// the other effects of Load's host.restarted reduces
	// (a wake the restart queued) run now that the agents are wired.
	e.mu.Lock()
	fx := e.restartFx
	e.restartFx = nil
	e.mu.Unlock()
	for id, effs := range fx {
		e.start(id, effs)
	}
	open, err := e.st.OpenEffects()
	if err != nil {
		return err
	}
	kept := map[string]bool{}
	for _, s := range open {
		kept[s.ID] = true
	}
	e.Commands.Sweep(kept)
	for _, s := range open {
		var ef core.Effect
		if err := json.Unmarshal(s.Data, &ef); err != nil {
			log.Printf("effect %s: %v", s.ID, err)
			continue
		}
		switch s.State {
		case store.EffectPending:
			e.start(s.Thread, []core.Effect{ef})
		case store.EffectStarted:
			if adoptCommand(e, s.Thread, ef) {
				continue
			}
			r := core.EffectResult{Effect: ef, Exit: -1, Text: core.LostText}
			e.st.MoveEffect(s.ID, store.EffectStarted, store.EffectFinished, r)
			e.land(s.Thread, r)
		case store.EffectFinished:
			var r core.EffectResult
			if err := json.Unmarshal(s.Result, &r); err != nil {
				log.Printf("effect %s: %v", s.ID, err)
				continue
			}
			e.land(s.Thread, r)
			e.Commands.Forget(s.ID)
		}
	}
	return nil
}
