package main

import (
	"context"
	"github.com/meros/fyr/internal/gitwt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/lockwatch"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/deploy"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/ghclient"
	"github.com/meros/fyr/internal/github"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/setup"
	"github.com/meros/fyr/internal/slots"
	"github.com/meros/fyr/internal/stream"
	"github.com/meros/fyr/internal/tailnet"
)

// githubParts are fyrd's gh runners: gh acts, poll polls, both counted by
// meter and paced by budget (V0.173, V0.178).
type githubParts struct {
	gh, poll ghclient.Runner
	budget   *ghclient.Budget
	meter    *ghclient.Meter
}

// view is the GitHub budget as Settings → Updates shows it.
func (g githubParts) view() ghclient.MeterView {
	v := g.meter.View()
	v.Paused = g.budget.Paused()
	return v
}

// wireDeploy makes the deployer, the GitHub runners and the setup checker,
// and starts the meter and the update watcher. stop ends fyrd for a deploy;
// peers is the peer environment once wireListeners has made it.
func wireDeploy(ctx context.Context, stop context.CancelFunc, b hostBase, pool *slots.Pool, peers func() *peer.Env) (*deploy.Deployer, githubParts, *setup.Checker) {
	// V0.90: with the runner the agents outlive the switch: no drain.
	dep := &deploy.Deployer{Data: b.data, DB: b.h.st, Host: b.eng, Quit: stop, Live: BuildID(), Cgroup: b.tree.Deploy(), Wrap: b.tree.DeployWrap(), Survive: b.rn != nil}
	dep.OnProgress = func(p deploy.Progress) { b.eng.SetDeploy(p, p.Phase) } // V0.39
	// V0.survive-update: a launcher that does not say its pid predates
	// probation-ok, and so does no launcher at all.
	if launchenv.Current().LauncherPid == 0 {
		dep.OldLauncher = deploy.OldLauncherProbation
	}
	if !pool.Off() {
		dep.Slot = func(ctx context.Context) (func(), error) { return pool.Wait(ctx, cgroup.DeployDir, resource.Test) }
	}
	// V0.82: a self-deploy makes the landed changes its build holds live.
	dep.OnShipped = func(s deploy.Shipped) {
		n := b.eng.SelfDeployed(gitwt.NormalizeRemote(s.Remote), s.Build, s.Contains)
		log.Printf("deploy %s (%s): %d changes live", s.Build, s.Commit, n)
	}
	// Decision 0027: auto-update installs CI's signed releases only.
	// V0.173: every gh call of fyrd is counted, and the account's limit
	// read every 10 minutes (free), for daemon.log and Settings.
	// V0.178: one budget: polls give way while the account is low or
	// rate limited; the updater, merges, re-runs and the PR tab run.
	// V0.persist-runtime-state: GitHub caches, budget and poller state survive restarts.
	github.UseCache(b.h.st)
	ghBudget := &ghclient.Budget{KV: b.h.st}
	ghMeter := &ghclient.Meter{OnRate: ghBudget.SetRate}
	metered := ghMeter.Wrap(ghclient.Gh)
	gh, pollGh := ghBudget.Runner(metered, ghclient.Act), ghBudget.Runner(metered, ghclient.Poll)
	go ghMeter.Run(ctx, ghclient.Gh)
	// V0.release-without-gh: releases are read over HTTPS, no gh; a token
	// (github.env, else gh's login when gh is there) is optional.
	// V0.updater-token-only: github.env's token is the updater's alone.
	dep.Releases = &deploy.Releases{Repo: b.cfg.UpdateRepo, Key: b.cfg.UpdateKey, Channel: b.cfg.UpdateChannel, Token: deploy.TokenFromEnv(updaterToken), KV: b.h.st, HTTP: &http.Client{Timeout: releaseHTTPTimeout}}
	dep.LiveVersion = version
	// The channel and updateKey were checked with the config (config.validate).
	log.Printf("update channel %s; this is %s", dep.Releases.ChannelName(), versionLine())
	if fp, builtIn, err := dep.Releases.KeyInfo(); err == nil {
		log.Printf("releases from %s, verified with %s%s", dep.Releases.Name(), fp, map[bool]string{true: " (built in)", false: " (updateKey)"}[builtIn])
	}
	dep.OnIdle = b.eng.AutoDeploySweep
	// V0.host-updates: the fronts follow this host's update state live.
	dep.OnChange = func() {
		if b.eng.Hub != nil {
			b.eng.Hub.Send(stream.FrameUpdate, dep.Summary())
		}
	}
	// #153: follow `deployable`, batched by a quiet period; the watcher
	// installs through dep (Deployer.startDeploy).
	// V0.freeze-all: nothing installs while the owner's freeze holds.
	watcher := &deploy.Watcher{D: dep, On: func() bool { return b.eng.AutoDeploy().On && !b.eng.AllFrozen() }}
	if b.cfg.UpdateQuietMinutes > 0 {
		watcher.Quiet = func() time.Duration { return time.Duration(b.cfg.UpdateQuietMinutes) * time.Minute }
	}
	watcher.Every = time.Duration(b.cfg.UpdateEveryMinutes) * time.Minute
	serveTarget := "unix:" + session.SocketPath(b.data, session.ServeSocket)
	if runtime.GOOS == "darwin" {
		if b.cfg.WellKnownListen != "" {
			serveTarget = "http://" + b.cfg.WellKnownListen
		} else {
			serveTarget = ""
		}
	}
	setupChecker := &setup.Checker{
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		Host:           b.hostName,
		Home:           home(),
		Data:           b.data,
		ServeTarget:    serveTarget,
		ForwardTargets: forwardTargets(b.cfg, b.data),
		TLSOn:          b.cfg.TLS.Cert != "" && b.cfg.TLS.Key != "",
		Providers: func() []setup.ProviderInfo {
			views := b.reg.List()
			out := make([]setup.ProviderInfo, len(views))
			for i, v := range views {
				out[i] = setup.ProviderInfo{ID: v.ID, Name: v.Name, Status: v.Status}
			}
			return out
		},
		Projects: func() int { return len(b.eng.Projects()) },
		Tailscale: func() setup.TailscaleInfo {
			sock := b.cfg.tsSocket()
			if !tailnet.Available(sock) {
				return setup.TailscaleInfo{}
			}
			_, dns, _ := tailnet.Self(context.Background(), sock)
			return setup.TailscaleInfo{Available: true, DNSName: dns}
		},
		Peers: func(ctx context.Context) setup.PeerInfo {
			pe := peers()
			if pe == nil {
				return setup.PeerInfo{}
			}
			members := pe.Members()
			paired := 0
			for _, m := range members {
				if !m.Self {
					paired++
				}
			}
			return setup.PeerInfo{Paired: paired, Candidates: len(pe.Candidates(ctx))}
		},
	}
	b.eng.DeployDeps = engine.DeployDeps{DeployGate: dep.Gate /* V0.111 */, DeployBusy: dep.Busy, DeployNow: dep.DeployNow /* V0.83: the owner's Restart now */, UpdateNow: func() error { return dep.UpdateNow(watcher.Kick) }, /* V0.126 */
		SetupFix: func(action string, args map[string]any) (any, error) {
			return setupChecker.Fix(context.Background(), action, args)
		}}
	go watcher.Run(ctx)
	return dep, githubParts{gh: gh, poll: pollGh, budget: ghBudget, meter: ghMeter}, setupChecker
}

// wireBackground starts what runs for the life of the host: the poller, the
// sampler, the watchers. It returns the PR tab's details.
func wireBackground(ctx context.Context, b hostBase, mgr *agent.Manager, sampler *cgroup.Sampler, dep *deploy.Deployer, g githubParts) *github.Details {
	// V0.116: each project from before gets one setup run, a minute after start and 30 s apart.
	// Here and not in wireProjects: ctx is made only after wireGuard.
	go func() {
		select {
		case <-time.After(setupExistingAfter):
		case <-ctx.Done():
			return
		}
		if n := b.eng.SetupExisting(ctx, setupExistingEvery); n > 0 {
			log.Printf("project setup: started %d runs for projects from before", n)
		}
	}()
	prDetails := &github.Details{Gh: g.gh} // V0.43: the PR tab's details, cached 30 s
	poller := &github.Poller{Gh: g.poll, Src: engine.PRWatch{E: b.eng}, KV: b.h.st}
	createPR := func(ctx context.Context, req github.CreatePRReq) (string, error) {
		r := g.budget.Runner(g.meter.Wrap(ghclient.GhIn(req.Dir)), ghclient.Act)
		return github.CreatePR(ctx, r, req)
	}
	b.eng.OutsideDeps = engine.OutsideDeps{Effects: engine.Outside{Gh: g.gh, PR: prDetails, Deploy: dep.Deploy}, OnPR: poller.Kick, RefreshPR: poller.Refresh, CreatePR: createPR,
		MergeFacts: func(ctx context.Context, url string, diff bool) (core.MergeFacts, string, error) {
			return github.FetchMergeFacts(ctx, g.gh, url, diff)
		}}
	go poller.Run(ctx)
	go b.eng.ProbeLoop(ctx) // V0.project-playbook: the stage probes after a merge
	b.eng.TrainGh = g.gh
	go b.eng.TrainLoop(ctx)      // V0.merge-train: a pile-up of PRs runs as one merge train
	go checkModels(ctx, b.h.reg) // V0.120: each provider's models, once a day
	go sampler.Run(ctx)
	if b.cfg.Leftovers != "off" {
		runLeftovers(ctx, b.tree, sampler, b.eng, mgr, b.h, b.cfg.Worktrees)
	}
	// V0.147: the stall watchdog. A watched lock held or a request running
	// past lockwatch.StallAfter writes every goroutine's stack to
	// <data>/stalls and tells the owner; the engine's lock held past
	// lockwatch.ExitAfter ends fyrd (exit 70) for the launcher to restart
	// it; the runner keeps the agents (V0.90). SIGQUIT writes the same dump.
	wd := &lockwatch.Watchdog{Dir: filepath.Join(b.data, "stalls"), OnStall: b.eng.SetStall}
	if s, ok := lockwatch.Latest(wd.Dir, time.Now().Add(-engine.StallShown)); ok {
		b.eng.SetStall(s) // a stall before this start, such as the exit that led to it
	}
	go wd.Run(ctx.Done())
	quitc := make(chan os.Signal, 1)
	signal.Notify(quitc, syscall.SIGQUIT)
	go func() {
		<-quitc
		wd.Dump("SIGQUIT", nil, time.Now())
		os.Stderr.Write(lockwatch.Stacks()) // daemon.log keeps the dump too, as before
		os.Exit(2)
	}()
	if self, err := os.Executable(); err == nil {
		go sampler.Probe.RunProbe(ctx, cgroup.ProbeCommand(b.tree, self), sampler.CPUPressureNow)
	}
	// Decision 0020: the durable effects the last run left run once or land.
	if err := b.eng.ResumeEffects(); err != nil {
		log.Printf("resume effects: %v", err)
	}
	// V0.guard-wake (decision 0036 E5): a PSI trigger on the agents' memory
	// stall runs the guard at once; the 10 s tick stays as the fallback.
	// V0.psi-trigger-slice: a refused open (the file not yet the user's, or
	// the slice not there yet) is tried again each minute.
	guardWake := make(chan struct{}, 1)
	psiScope := b.tree.Layout() == cgroup.LayoutScope // V0.load-invariants: psi-trigger-missing
	b.eng.PSITrigger(psiScope, false)
	if b.tree == nil {
		sampler.OnCritical = func() {
			select {
			case guardWake <- struct{}{}:
			default:
			}
		}
		log.Printf("guard: no cgroup tree; critical memory stalls wake the guard on each %v sample (fallback every %v)", cgroup.ProbeEvery, engineTick)
	} else if err := cgroup.WatchAgentsPressure(ctx, b.tree, func() {
		select {
		case guardWake <- struct{}{}:
		default:
		}
	}, func() {
		b.eng.PSITrigger(psiScope, true)
		log.Printf("guard: PSI trigger %q on the agents' memory.pressure, set on a later try", cgroup.PressureTrigger)
	}); err != nil {
		if cgroup.PressureRetrying(err) {
			log.Printf("guard: no PSI trigger yet (%v); the guard reads every 10 s and tries the trigger again every %v", err, cgroup.PressureRetry)
		} else {
			log.Printf("guard: no PSI trigger (%v); the guard reads every 10 s", err)
		}
	} else {
		b.eng.PSITrigger(psiScope, true)
		log.Printf("guard: PSI trigger %q on the agents' memory.pressure", cgroup.PressureTrigger)
	}
	go func() {
		t := time.NewTicker(engineTick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				b.eng.Tick()
			case <-guardWake:
				sampler.Triggered() // V0.freeze-fast-class-name: a critical stall for TriggerFresh
				sampler.Tick()      // fresh signals for the guard
				b.eng.GuardNow()
			}
		}
	}()

	return prDetails
}
