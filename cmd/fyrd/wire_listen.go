package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/meros/fyr/internal/deploy"
	"github.com/meros/fyr/internal/front"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/pipe"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/usage"
)

// wireListeners makes the servers and the listeners and starts serving.
//
// Needs from earlier steps: dep, ghView, mcpSrv, mgr, prDetails, quotas, sampler, setupChecker.
// Makes: fe, old, srvs.
// Order: last: it reads w.ghView and w.prDetails from wireBackground and w.dep from wireDeploy.
func (w *wiring) wireListeners() {
	att := w.att
	cfg := w.cfg
	ctx := w.ctx
	data := w.data
	dep := w.dep
	eng := w.eng
	ghView := w.ghView
	h := w.h
	hostName := w.hostName
	ln := w.ln
	mcpSrv := w.mcpSrv
	meter, accountOf := w.meter, w.accountOf // V0.usage-page
	mgr := w.mgr
	prDetails := w.prDetails
	quotas := w.quotas
	reg := w.reg
	rn := w.rn
	sampler := w.sampler
	setupChecker := w.setupChecker
	tree := w.tree
	webFS := w.webFS
	// V0.54 (decision 0016): a host sends no push; the front that serves
	// the devices does, for the threads of all its hosts.
	// V0.51: the host never serves the client; a front does.
	key := installKey(data)
	id := key.ID()
	// V0.208: this host's mark gets one setup run, as a project does.
	eng.InstallID = id
	go func() {
		select {
		case <-time.After(setupHostAfter):
		case <-ctx.Done():
			return
		}
		if eng.SetupHostOnce() {
			log.Printf("host setup: started a run for this host's mark")
		}
	}()
	srv := &server.Server{ID: id, Engine: eng, MCP: mcpSrv, BuildID: BuildID(), ProfileList: h.profiles, Providers: reg, HandoverPlan: mgr.HandoverPlan, HandoverExport: mgr.HandoverExport, OwnerLogin: cfg.OwnerLogin, Attach: att, FS: h.folders, PR: prDetails,
		Quota:         quotas.Get,
		Load:          sampler,
		UsageOverhead: meter.Overhead, // V0.usage-overhead
		// V0.usage-quota: live quota pacing and calibrated tokens-per-quota estimates per account.
		UsageQuota: func(ctx context.Context) (usage.QuotaView, error) {
			sts := quotas.Get(ctx)
			meter.RecordQuotaSamples(sts, accountOf)
			return meter.QuotaEstimate(time.Now(), sts, usage.Lookup{
				AccountOf: accountOf,
				Providers: func() map[string]string {
					out := map[string]string{}
					for _, p := range h.profiles() {
						out[p.ID] = p.Name
					}
					return out
				},
			})
		},
		// V0.usage-page: the host's token sums, named.
		Usage: func(q usage.Query) (usage.View, error) {
			return meter.Answer(q, usage.Lookup{Threads: eng.ThreadTitles, Projects: eng.ProjectNames, AccountOf: accountOf,
				Providers: func() map[string]string {
					out := map[string]string{}
					for _, p := range h.profiles() {
						out[p.ID] = p.Name
					}
					return out
				}})
		},
		// V0.126 (#151): the update record, the pause and the bad release.
		Updates: func() server.UpdatesView {
			bad, why := dep.Bad()
			return server.UpdatesView{Updates: dep.Updates(), Paused: dep.PausedBy(), Bad: server.BadRelease{Commit: bad, Why: why}, Live: BuildID(), GitHub: ghView(), Repo: dep.Releases.Name(), Key: releaseKey(dep.Releases), Version: version, Channel: dep.Releases.ChannelName()}
		},
		UpdateLog:   dep.UpdateLog,
		UpdateState: dep.Summary,        // V0.host-updates
		Setup:       setupChecker.Check, // decision 0037
		Focus: func(device, thread string, on bool) { // V0.85
			if on {
				tree.Focus(device, thread, time.Now())
			} else {
				tree.Unfocus(device, thread, time.Now())
			}
		}}
	if tree != nil {
		go func() { // V0.85: a focus whose beats stopped drops back
			t := time.NewTicker(focusExpireEvery)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-t.C:
					tree.Expire(now)
				}
			}
		}()
	}
	srvs := &servers{}
	if l := listenPprof(data); l != nil { // V0.fyrd-pprof
		srvs.serve(l, pprofHandler())
	}
	var fe *runningFront
	hostHandler := srv.Handler()
	// #148: the launcher trusts a new build once /healthz on this listener
	// is green: the store reads, the client has its page, and the runner's
	// processes were adopted when there is a runner.
	health := []deploy.Check{storeHealthy(h.st), webHealthy(webFS), cfg.watch.health, func() error {
		if launchenv.Current().Runner != "" && rn == nil {
			return errors.New("the runner did not answer; its agent processes were not adopted")
		}
		return nil
	}}
	authStore := openAuth(h.st, cfg.stepUp()) // the browser sessions of a front
	if cfg.Role == "host" {
		ps := newPeerSide(cfg, data, hostName, key)
		srv.OwnerFn = ps.ownerLogin
		// Its main port is the agents' /mcp only: fronts reach a host over the peer
		// port, where the link proves which install speaks (0030 Amendment 2).
		mux := http.NewServeMux()
		mux.Handle("/mcp", hostHandler)
		srvs.serve(ln, deploy.Health(mux, health...))
		w.peerEnvPtr.Store(ps.envOrNil())
		ps.start(ctx, srv, nil, authStore) // a host-only install pairs and serves its peer port too
	} else {
		// both (V0.51): the front reaches this host over a loopback link,
		// through the host protocol only; agents keep /mcp on the main port.
		// V0.129 (3), decision 0028: in-process, so no loopback port is
		// open for a local process to drive the host protocol through.
		link := pipe.New()
		srvs.serve(link, srv.PipeHandler())                                                 // decision 0030 3.2: the pipe needs no browser guard; its requests carry Fyr-Actor
		hosts := []front.HostConfig{{Name: hostName, URL: front.LocalURL, Dial: link.Dial}} // the others come from the roster
		fe = startFront(ctx, frontParts{cfg: cfg, webFS: webFS, name: hostName, data: data, key: key, st: h.st, auth: authStore,
			hosts: hosts, local: hostName, busy: w.hostBusy}, srv)
		srv.OwnerFn = fe.ownerLogin
		w.peerEnvPtr.Store(fe.peer)
		fr := fe.fr
		// V0.81: a client-only deploy swaps the client this front serves.
		dep.SwitchClient = func(build, dir string) error { return fr.SetClient(build, os.DirFS(dir)) }
		mux := http.NewServeMux()
		mux.Handle("/mcp", hostHandler)
		mux.Handle("/", fr.Handler())
		srvs.serve(ln, deploy.Health(mux, health...))
		serveFrontSockets(cfg, fr, data, ln.Addr().String(), srvs)
		if cfg.WellKnownListen != "" {
			// The macOS Serve's way to this answer: it names the peer port too, or condition 1 cannot pair this install.
			srvs.serve(listenLoopback(cfg.WellKnownListen), peer.OnlyWellKnown(cfg.OwnerLogin, fe.wellKnown))
			log.Printf("answering /.well-known/fyr for Tailscale Serve at %s", cfg.WellKnownListen)
		}
	}
	log.Printf("build %s (%s) listening on http://%s (%d threads, %d providers)", BuildID(), cfg.Role, ln.Addr(), len(eng.Snapshot()), len(h.profiles()))
	deploy.MarkReady(ln.Addr().String())
	dep.ReportPending(ctx)
	eng.AutoDeploySweep() // V0.111: the deploy asks that waited across the restart

	w.fe = fe
	w.srvs = srvs
}
