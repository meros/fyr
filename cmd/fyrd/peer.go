package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/meros/fyr/internal/front"
	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/peerlink"
	"github.com/meros/fyr/internal/peerwire"
	"github.com/meros/fyr/internal/roster"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/tailnet"
)

// peerSide is an install's peer port, roster and pairing (decision 0030 3.6,
// V0.158).
type peerSide struct {
	env  *peer.Env
	port atomic.Int64
	cfg  config
	name string
	data string
	key  *identity.Key
	dial *peerlink.Dialer
	// oldUses: who used the old host listeners (Settings → Hosts)
	oldUses *front.OldUses
}

// tsStatus is tailscaled's status for the pairing.
type tsStatus struct{ socket string }

func (t tsStatus) Status(ctx context.Context) (tailnet.StatusNode, []tailnet.StatusNode, error) {
	return tailnet.Status(ctx, t.socket)
}

// newPeerSide opens the roster and makes the peer side's environment. It starts
// nothing: the front needs the environment (Settings → Hosts) before it exists,
// and the listener needs the front (to follow a member over its peer link).
func newPeerSide(cfg config, data, name string, key *identity.Key) *peerSide {
	ros, err := roster.Open(data, key, name, nil)
	if err != nil {
		log.Printf("peer: roster: %v; peers are off", err)
		return nil
	}
	p := &peerSide{cfg: cfg, name: name, data: data, key: key}
	p.dial = &peerlink.Dialer{Key: key, Resolve: peerlink.ResolveFile(cfg.ResolveFile)}
	p.env = &peer.Env{Key: key, Roster: ros, Name: name, Serve: peer.ServeClient(cfg.RootCAs, cfg.ResolveFile, log.Printf), ServePort: servePort(cfg), Dial: p.dial,
		Drive: peer.OpenDrive(data), Ignore: peer.OpenIgnored(data), Invites: &peer.Invites{}, Logf: log.Printf, Port: func() int { return int(p.port.Load()) },
		OwnerLogin: p.effectiveOwner}
	p.dial.Opts = p.env.DialOptions // a rotated peer is accepted by its chain; this install shows its own
	if tailnet.Available(cfg.tsSocket()) {
		p.env.TS = tsStatus{cfg.tsSocket()}
	}
	return p
}

// effectiveOwner is the Tailscale owner login from config, else the roster.
func (p *peerSide) effectiveOwner() string {
	if p == nil {
		return ""
	}
	if p.cfg.OwnerLogin != "" {
		return p.cfg.OwnerLogin
	}
	return p.env.Roster.OwnerLogin()
}

// envOrNil is the environment, nil-safe.
func (p *peerSide) envOrNil() *peer.Env {
	if p == nil {
		return nil
	}
	return p.env
}

// ownerLogin is the owner's login as the roster carries it, for an install that
// has none of its own (a tagged one).
func (p *peerSide) ownerLogin() string {
	if p == nil {
		return ""
	}
	return p.env.Roster.OwnerLogin()
}

// start runs the peer side (internal/peerwire). srv, fr and old are nil when
// this install has none.
func (p *peerSide) start(ctx context.Context, srv *server.Server, fr *front.Front, st *session.Store, old *oldListeners) {
	if p == nil {
		return
	}
	every := time.Duration(p.cfg.PeerEverySeconds) * time.Second
	if p.cfg.PeerEveryMillis > 0 {
		every = time.Duration(p.cfg.PeerEveryMillis) * time.Millisecond
	}
	d := peerwire.Deps{Config: peerwire.Config{PeerListen: p.cfg.PeerListen, LANBusFile: p.cfg.LANBusFile, MDNS: p.cfg.Discovery.MDNS == nil || *p.cfg.Discovery.MDNS,
		LinkBackoff: time.Duration(p.cfg.LinkBackoffMillis) * time.Millisecond, LinkDial: time.Duration(p.cfg.LinkDialMillis) * time.Millisecond,
		Every: every, OwnerLogin: p.cfg.OwnerLogin, TSSocket: p.cfg.tsSocket()},
		Name: p.name, Key: p.key, Env: p.env, Dial: p.dial, Port: &p.port}
	// A nil pointer in an interface is not nil: set each only when there is one.
	if fr != nil {
		d.Front = fr
	}
	if srv != nil {
		d.Host = peerHost{srv}
	}
	if st != nil {
		d.Auth = st
	}
	if old != nil {
		d.Old, d.OldUses = old, p.oldUses
	}
	peerwire.Start(ctx, d)
}

// peerHost is the host's side of the peer wiring.
type peerHost struct{ s *server.Server }

func (h peerHost) Members(env *peer.Env) http.Handler { return h.s.LinkHandler(env) }
func (h peerHost) SetOnWhois(f func(*http.Request))   { h.s.OnWhois = f }

// peerPort is the port of the peer listener, 0 while there is none.
func (p *peerSide) peerPort() int {
	if p == nil {
		return 0
	}
	return int(p.port.Load())
}

// ownerRoutes adds the roster's calls to the owner socket (internal/peerwire).
func (p *peerSide) ownerRoutes(fr *front.Front) func(mux *http.ServeMux) {
	return peerwire.OwnerRoutes(peerwire.Owner{Env: p.env, Key: p.key, Data: p.data, ConfigOwner: p.cfg.OwnerLogin, WhoisLinkUses: fr.WhoisLinkUses, ConfigNote: p.cfg.watch.Note,
		Restart: func() { syscall.Kill(os.Getpid(), syscall.SIGHUP) }})
}

func servePort(cfg config) int {
	if len(cfg.PeerPorts) > 0 {
		return cfg.PeerPorts[0]
	}
	return 7443
}
