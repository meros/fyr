package engine

import (
	"context"
	"encoding/json"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/meros/fyr/internal/core"
)

// autoDeployKey is the host kv key of the auto-deploy setting (V0.111):
// "off", or "on"; empty is on, the owner's default.
// deploySeenKey keeps open deploy asks already held or waiting across fyrd
// restarts (V0.deploy-seen-persist, #539), so startup AutoDeploySweep does not
// append duplicate "Not auto-approved" or wait lines.
const (
	autoDeployKey = "autoDeploy"
	deploySeenKey = "engine.deploySeen"
)

// AutoDeploySetting is GET /api/autoDeploy and the reply of host.autoDeploy.
type AutoDeploySetting struct {
	On bool `json:"on"`
}

// Where an open deploy ask stands for the auto-deploy pass (V0.111).
const (
	deployHeld      = "held"      // the gate refused: it waits for the owner
	deployWaiting   = "wait"      // another deploy ran; the line was shown
	deployApproving = "approving" // approved
)

// loadAutoDeploy reads the setting and persisted deploySeen state. Call it
// with e.mu held, after e.threads are loaded.
func (e *Engine) loadAutoDeploy() {
	if e.st == nil {
		return
	}
	raw, _ := e.st.GetKV(autoDeployKey)
	e.autoDeployOff = raw == "off"
	e.loadDeploySeenLocked()
}

func (e *Engine) openDeployAsksLocked() map[string]bool {
	open := map[string]bool{}
	for id, t := range e.threads {
		for _, a := range core.AutoDeployAsks(t) {
			open[id+"/"+a.Decision] = true
		}
	}
	return open
}

func (e *Engine) loadDeploySeenLocked() {
	e.deploySeen = map[string]string{}
	if e.st == nil {
		return
	}
	raw, _ := e.st.GetKV(deploySeenKey)
	if raw == "" {
		return
	}
	var saved map[string]string
	if json.Unmarshal([]byte(raw), &saved) != nil {
		return
	}
	open := e.openDeployAsksLocked()
	pruned := false
	for k, v := range saved {
		if open[k] && (v == deployHeld || v == deployWaiting) {
			e.deploySeen[k] = v
		} else {
			pruned = true
		}
	}
	if pruned {
		e.writeDeploySeen(e.deploySeen)
	}
}

// saveDeploySeen prunes closed asks from e.deploySeen and writes held/waiting
// entries to kv. Call it with e.deployMu held and without e.mu.
func (e *Engine) saveDeploySeen() {
	if e.st == nil {
		return
	}
	e.mu.Lock()
	open := e.openDeployAsksLocked()
	out := map[string]string{}
	for k, v := range e.deploySeen {
		if !open[k] {
			delete(e.deploySeen, k)
			continue
		}
		if v == deployHeld || v == deployWaiting {
			out[k] = v
		}
	}
	e.mu.Unlock()
	e.writeDeploySeen(out)
}

func (e *Engine) writeDeploySeen(m map[string]string) {
	if e.st == nil {
		return
	}
	if len(m) == 0 {
		e.st.SetKV(deploySeenKey, "")
		return
	}
	if b, err := json.Marshal(m); err == nil {
		e.st.SetKV(deploySeenKey, string(b))
	}
}

// AutoDeploy is the setting.
func (e *Engine) AutoDeploy() AutoDeploySetting {
	e.mu.Lock()
	defer e.mu.Unlock()
	return AutoDeploySetting{On: !e.autoDeployOff}
}

// setAutoDeploy stores the owner's setting, then approves the deploy asks
// that already wait.
func (e *Engine) setAutoDeploy(on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	if err := e.st.SetKV(autoDeployKey, v); err != nil {
		return err
	}
	e.mu.Lock()
	e.autoDeployOff = !on
	e.mu.Unlock()
	if on {
		e.AutoDeploySweep()
	}
	return nil
}

// AutoDeploySweep looks at the open deploy asks of every thread: the
// deployer calls it when no deploy runs any more, and fyrd at start.
func (e *Engine) AutoDeploySweep() {
	e.mu.Lock()
	ids := slices.Sorted(maps.Keys(e.threads))
	e.mu.Unlock()
	for _, id := range ids {
		e.autoDeploy(id)
	}
}

// deployAsks are the thread's open deploy asks that the pass has not
// settled: not held for the owner and not approved. Call it with e.mu held.
func (e *Engine) deployAsks(id string) []core.AutoDeployAsk {
	t := e.threads[id]
	if t == nil || len(t.Decisions) == 0 || e.autoDeployOff || e.frozenAllSince != nil || e.DeployGate == nil {
		return nil
	}
	var out []core.AutoDeployAsk
	for _, a := range core.AutoDeployAsks(t) {
		if s := e.deploySeen[id+"/"+a.Decision]; s != deployHeld && s != deployApproving {
			out = append(out, a)
		}
	}
	return out
}

// autoDeploy starts the pass for the thread's open deploy asks (V0.111).
// publish calls it after every Input; the gate reads git, so the pass runs
// in the background. It is a tracked goroutine (V0.deploy-seen-restart-flake):
// Close waits for a pass in flight and starts none, so a stopped engine
// never approves a deploy or writes deploySeen after the next one loaded it.
func (e *Engine) autoDeploy(id string) {
	e.mu.Lock()
	asks := e.deployAsks(id)
	e.mu.Unlock()
	if len(asks) > 0 {
		e.goBG(func() { e.gateDeploys(id) })
	}
}

// gateDeploys approves, holds or keeps waiting each open deploy ask of the
// thread. deployMu makes one pass at a time, so two asks never both see no
// deploy running.
func (e *Engine) gateDeploys(id string) {
	e.deployMu.Lock()
	defer e.deployMu.Unlock()
	e.mu.Lock()
	asks := e.deployAsks(id)
	e.mu.Unlock()
	for _, a := range asks {
		key := id + "/" + a.Decision
		e.mu.Lock()
		busy := e.deploys > 0
		prev := e.deploySeen[key]
		e.mu.Unlock()
		if !busy && e.DeployBusy != nil {
			busy = e.DeployBusy()
		}
		args := core.AutoDeployArgs{Decision: a.Decision}
		var state string
		switch {
		case busy && prev == deployWaiting:
			continue // the line is shown; the deployer's OnIdle comes back
		case busy:
			args.Wait, state = true, deployWaiting
		default:
			// Decision 0027: no checkout is the newest release (approved by
			// the setting); a checkout is a local build (held, #159).
			ctx, cancel := context.WithTimeout(e.context(), time.Minute)
			args.Commit, args.Held = e.DeployGate(ctx, a.Dir)
			cancel()
			state = deployHeld
			if args.Held == "" {
				state = deployApproving
			}
		}
		e.mu.Lock()
		e.deploySeen[key] = state
		if state == deployApproving {
			e.deploys++ // until the deploy effect ends (do)
		}
		e.mu.Unlock()
		if state == deployHeld || state == deployWaiting {
			e.saveDeploySeen()
		}
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindAutoDeploy, Thread: id, Args: args}); err != nil {
			log.Printf("thread %s: auto-deploy %s: %v", id, a.Decision, err)
			e.mu.Lock()
			if prev == "" {
				delete(e.deploySeen, key)
			} else {
				e.deploySeen[key] = prev
			}
			if state == deployApproving {
				e.deploys--
			}
			e.mu.Unlock()
			e.saveDeploySeen()
			continue
		}
		if state == deployApproving {
			e.saveDeploySeen()
		}
	}
}

// deployStarted counts a deploy the owner pressed; an auto-approved one was
// counted when it was approved. The returned func counts it out and looks
// at the asks that wait.
func (e *Engine) deployStarted(req core.EffectReq) func() {
	e.mu.Lock()
	if on, _ := req.Args["autoDeploy"].(bool); !on {
		e.deploys++
	}
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		if e.deploys > 0 {
			e.deploys--
		}
		e.mu.Unlock()
		e.goBG(e.AutoDeploySweep)
	}
}
