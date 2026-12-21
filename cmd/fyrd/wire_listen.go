package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/deploy"
	"github.com/meros/fyr/internal/front"
	"github.com/meros/fyr/internal/github"
	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/peerwire"
	"github.com/meros/fyr/internal/pipe"
	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/setup"
	"github.com/meros/fyr/internal/usage"
)

// hostAPI is what the host's API server reads from the steps before it.
type hostAPI struct {
	mgr       *agent.Manager
	mcpSrv    *mcp.Server
	quotas    *quota.Service
	meter     *usage.Meter
	accountOf accountFunc
	sampler   *cgroup.Sampler
	dep       *deploy.Deployer
	gh        githubParts
	prDetails *github.Details
	setup     *setup.Checker
}

// hostServer makes the host's API server (internal/server): the host
// protocol a front reaches over the pipe or a peer link, and the agents' /mcp.
// It serves nothing yet.
func hostServer(b hostBase, id string, a hostAPI) *server.Server {
	meter, accountOf, quotas, dep := a.meter, a.accountOf, a.quotas, a.dep
	providers := providerNames(b.h)
	return &server.Server{ID: id, Engine: b.eng, MCP: a.mcpSrv, BuildID: BuildID(), ProfileList: b.h.profiles, Providers: b.reg, HandoverPlan: a.mgr.HandoverPlan, HandoverExport: a.mgr.HandoverExport, OwnerLogin: b.cfg.OwnerLogin, Attach: b.att, FS: b.h.folders, PR: a.prDetails,
		Quota:         quotas.Get,
		Load:          a.sampler,
		UsageOverhead: meter.Overhead, // V0.usage-overhead
		// V0.usage-quota: live quota pacing and calibrated tokens-per-quota estimates per account.
		UsageQuota: func(ctx context.Context) (usage.QuotaView, error) {
			sts := quotas.Get(ctx)
			meter.RecordQuotaSamples(sts, accountOf)
			return meter.QuotaEstimate(time.Now(), sts, usage.Lookup{AccountOf: accountOf, Providers: providers})
		},
		// V0.usage-page: the host's token sums, named.
		Usage: func(q usage.Query) (usage.View, error) {
			return meter.Answer(q, usage.Lookup{Threads: b.eng.ThreadTitles, Projects: b.eng.ProjectNames, AccountOf: accountOf, Providers: providers})
		},
		// V0.126 (#151): the update record, the pause and the bad release.
		Updates: func() server.UpdatesView {
			bad, why := dep.Bad()
			return server.UpdatesView{Updates: dep.Updates(), Paused: dep.PausedBy(), Bad: server.BadRelease{Commit: bad, Why: why}, Live: BuildID(), GitHub: a.gh.view(), Repo: dep.Releases.Name(), Key: releaseKey(dep.Releases), Version: version, Channel: dep.Releases.ChannelName()}
		},
		UpdateLog:   dep.UpdateLog,
		UpdateState: dep.Summary,   // V0.host-updates
		Setup:       a.setup.Check, // decision 0037
		Focus: func(device, thread string, on bool) { // V0.85
			if on {
				b.tree.Focus(device, thread, time.Now())
			} else {
				b.tree.Unfocus(device, thread, time.Now())
			}
		}}
}

// providerNames names each provider profile by its id, for the usage pages.
func providerNames(h *host) func() map[string]string {
	return func() map[string]string {
		out := map[string]string{}
		for _, p := range h.profiles() {
			out[p.ID] = p.Name
		}
		return out
	}
}

// wireListeners serves the host: in role host its main port carries the
// agents' /mcp only and the peer side serves the fronts; in role both the
// front runs in this process (runFront) and reaches the host over a pipe. It
// returns the front (nil in role host) and the servers to shut down.
// peerEnv is set to the peer environment once there is one.
func wireListeners(ctx context.Context, b hostBase, key *identity.Key, srv *server.Server, dep *deploy.Deployer, busy func() front.HostBusy, peerEnv *atomic.Pointer[peer.Env]) (*runningFront, *servers) {
	// V0.54 (decision 0016): a host sends no push; the front that serves
	// the devices does, for the threads of all its hosts.
	// V0.51: the host never serves the client; a front does.
	// V0.208: this host's mark gets one setup run, as a project does.
	b.eng.InstallID = key.ID()
	go func() {
		select {
		case <-time.After(setupHostAfter):
		case <-ctx.Done():
			return
		}
		if b.eng.SetupHostOnce() {
			log.Printf("host setup: started a run for this host's mark")
		}
	}()
	if b.tree != nil {
		go func() { // V0.85: a focus whose beats stopped drops back
			t := time.NewTicker(focusExpireEvery)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-t.C:
					b.tree.Expire(now)
				}
			}
		}()
	}
	srvs := &servers{}
	if l := listenPprof(b.data); l != nil { // V0.fyrd-pprof
		srvs.serve(l, pprofHandler())
	}
	var fe *runningFront
	hostHandler := srv.Handler()
	// #148: the launcher trusts a new build once /healthz on this listener
	// is green: the store reads, the client has its page, and the runner's
	// processes were adopted when there is a runner.
	health := []deploy.Check{storeHealthy(b.h.st), webHealthy(b.webFS), b.cfg.watch.health, func() error {
		if launchenv.Current().Runner != "" && b.rn == nil {
			return errors.New("the runner did not answer; its agent processes were not adopted")
		}
		return nil
	}}
	authStore := openAuth(b.h.st, b.cfg.stepUp()) // the browser sessions of a front
	ps := peerwire.NewSide(peerConfig(b.cfg), b.data, b.hostName, key)
	srv.OwnerFn = ps.OwnerLogin
	peerEnv.Store(ps.Env())
	if b.cfg.Role == "host" {
		// Its main port is the agents' /mcp only: fronts reach a host over the peer
		// port, where the link proves which install speaks (0030 Amendment 2).
		mux := http.NewServeMux()
		mux.Handle("/mcp", hostHandler)
		srvs.serve(b.ln, deploy.Health(mux, health...))
		ps.Start(ctx, linkHost(srv), nil, authStore) // a host-only install pairs and serves its peer port too
	} else {
		// both (V0.51): the front reaches this host over a loopback link,
		// through the host protocol only; agents keep /mcp on the main port.
		// V0.129 (3), decision 0028: in-process, so no loopback port is
		// open for a local process to drive the host protocol through.
		link := pipe.New()
		srvs.serve(link, srv.PipeHandler())                                                   // decision 0030 3.2: the pipe needs no browser guard; its requests carry Fyr-Actor
		hosts := []front.HostConfig{{Name: b.hostName, URL: front.LocalURL, Dial: link.Dial}} // the others come from the roster
		fe = runFront(ctx, frontRun{
			parts: frontParts{cfg: b.cfg, webFS: b.webFS, name: b.hostName, data: b.data, key: key, st: b.h.st, auth: authStore,
				hosts: hosts, local: b.hostName, busy: busy},
			side: ps, host: linkHost(srv), mcp: hostHandler, dep: dep,
			ln: b.ln, health: health, main: srvs, sockets: srvs})
	}
	log.Printf("build %s (%s) listening on http://%s (%d threads, %d providers)", BuildID(), b.cfg.Role, b.ln.Addr(), len(b.eng.Snapshot()), len(b.h.profiles()))
	deploy.MarkReady(b.ln.Addr().String())
	dep.ReportPending(ctx)
	b.eng.AutoDeploySweep() // V0.111: the deploy asks that waited across the restart
	return fe, srvs
}

// linkHost is the host's side of the peer links: its handler for what a member
// sends over one.
func linkHost(srv *server.Server) peerwire.Host {
	return peerwire.HostFunc(func(env *peer.Env) http.Handler { return srv.LinkHandler(env) })
}
