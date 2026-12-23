package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/meros/fyr/internal/deploy"
	"github.com/meros/fyr/internal/front"
	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/peerwire"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/store"
)

// servers are HTTP servers fyrd started, kept for one shutdown. onErr hears a
// server that stops on its own; nil ends fyrd (log.Fatal).
type servers struct {
	mu    sync.Mutex
	list  []*http.Server
	onErr func(error)
}

// serve serves h on l in the background.
func (s *servers) serve(l net.Listener, h http.Handler) {
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	s.mu.Lock()
	s.list = append(s.list, hs)
	s.mu.Unlock()
	go func() {
		if err := hs.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			if s.onErr == nil {
				log.Fatal(err)
			}
			s.onErr(err)
		}
	}()
}

// shutdown stops them gracefully, until ctx ends.
func (s *servers) shutdown(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, hs := range s.list {
		hs.Shutdown(ctx)
	}
}

// close stops them at once.
func (s *servers) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, hs := range s.list {
		hs.Close()
	}
}

// frontParts are what a front takes from its install (V0.51): role both
// gives it this host over the pipe; every other host comes from the roster
// over its peer link (V0.observe-gone).
type frontParts struct {
	cfg   config
	webFS fs.FS
	name  string
	data  string
	key   *identity.Key
	st    *store.Store
	auth  *session.Store
	hosts []front.HostConfig
	// local names this host among hosts (role both); "" for a front only.
	local string
	// busy tells what runs on this host (V0.owner-host-busy); nil for a
	// front only.
	busy func() front.HostBusy
}

// runningFront is a front that runs: wellKnown is its well-known answer, with
// the peer port as it is now; done closes once its cache is written at the end.
type runningFront struct {
	fr        *front.Front
	wellKnown func() peer.WellKnown
	done      chan struct{}
}

// frontRun is what runFront serves a front on, beside its parts.
type frontRun struct {
	parts frontParts
	// side is the install's peer side (nil when its roster did not open).
	side *peerwire.Side
	// host is the host the peer side serves members from: nil for a front only.
	host peerwire.Host
	// mcp is the host's /mcp on the main port (role both); nil for a front only.
	mcp http.Handler
	// dep swaps the client a client-only deploy brings (V0.81); nil for a
	// front only.
	dep    *deploy.Deployer
	ln     net.Listener
	health []deploy.Check
	// main serves ln; sockets serves the front's other ways in.
	main, sockets *servers
}

// runFront is the one way a front starts, in role front and in role both
// (V0.51): it makes and runs the front with its peer side, then serves it on
// the main listener and its sockets. Role both adds the host's /mcp beside the
// client and the well-known answer for Tailscale Serve.
func runFront(ctx context.Context, f frontRun) *runningFront {
	p := f.parts
	fe := startFront(ctx, p, f.side, f.host)
	fr := fe.fr
	if f.dep != nil {
		// V0.81: a client-only deploy swaps the client this front serves.
		f.dep.SwitchClient = func(build, dir string) error { return fr.SetClient(build, os.DirFS(dir)) }
	}
	handler := fr.Handler()
	if f.mcp != nil {
		mux := http.NewServeMux()
		mux.Handle("/mcp", f.mcp)
		mux.Handle("/", fr.Handler())
		handler = mux
	}
	f.main.serve(f.ln, deploy.Health(handler, f.health...))
	serveFrontSockets(p.cfg, fr, p.data, f.ln.Addr().String(), f.sockets) // V0.130
	if f.mcp != nil && p.cfg.WellKnownListen != "" {
		// The macOS Serve's way to this answer: it names the peer port too, or condition 1 cannot pair this install.
		f.sockets.serve(listenLoopback(p.cfg.WellKnownListen), peer.OnlyWellKnown(p.cfg.OwnerLogin, fe.wellKnown))
		log.Printf("answering /.well-known/fyr for Tailscale Serve at %s", p.cfg.WellKnownListen)
	}
	return fe
}

// startFront makes the front with its peer side (decision 0030 3.6) and runs
// both. host is the host's link handler (role both); nil for a front only. It
// serves no listener.
func startFront(ctx context.Context, p frontParts, ps *peerwire.Side, host peerwire.Host) *runningFront {
	id := p.key.ID()
	// V0.123 (decision 0025): the well-known answer, which the pairing reads.
	wk := wellKnown(p.cfg, p.name, id)
	wellKnownNow := func() peer.WellKnown {
		w := wk
		w.Peer = ps.Port()
		if w.Owner == "" {
			w.Owner = ps.OwnerLogin()
		}
		return w
	}
	// The front's device data (push keys and subscriptions) stays in this
	// machine's database, where the host kept it before V0.54.
	fr := front.New(front.Options{ID: id, ForwardPorts: p.cfg.forwardPorts(), Name: p.name, BuildID: BuildID(), OwnerLogin: p.cfg.OwnerLogin, OwnerFn: ps.OwnerLogin, Peer: ps.Env(), ConfigNote: p.cfg.watch.Note, Web: p.webFS,
		Push: newPusher(p.st), HostRoutes: server.Routes(), CacheDir: filepath.Join(p.data, "front"), Store: p.st, Auth: p.auth, Tailnet: tailnetNodes(p.cfg),
		OwnerRoutes: ps.OwnerRoutes,
		HostBusy:    p.busy,
		WellKnown:   wellKnownNow}, p.hosts)
	rf := &runningFront{fr: fr, wellKnown: wellKnownNow, done: make(chan struct{})}
	go func() { fr.Run(ctx); close(rf.done) }()
	ps.Start(ctx, host, fr, p.auth)
	return rf
}

// serveFrontSockets serves a front's ways in beside its main listener: the
// owner and Serve sockets (V0.130) and the LAN over HTTPS (decision 0030
// 3.5).
func serveFrontSockets(cfg config, fr *front.Front, data, listen string, s *servers) {
	serveAuthSockets(fr, data, listen, servePublic(cfg), cfg.ServeSocketUsers, s.serve)
	serveLAN(cfg, fr, s.serve)
	serveForwards(cfg, fr, data, listen, s.serve)
}
