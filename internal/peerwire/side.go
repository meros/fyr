package peerwire

import (
	"context"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"syscall"

	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/peerlink"
	"github.com/meros/fyr/internal/roster"
	"github.com/meros/fyr/internal/tailnet"
)

// SideConfig is the part of fyrd's config an install's peer side reads.
type SideConfig struct {
	Config
	ResolveFile string        // host:port → the address to dial (peerlink.ResolveFile)
	RootCAs     string        // extra roots for the Serve client (peer.ServeClient)
	ServePort   int           // the HTTPS port Tailscale Serve answers on
	ConfigNote  func() string // fyrd's config-changed note; nil: ""
}

// Side is an install's peer port, roster and pairing (decision 0030 3.6,
// V0.158). A nil *Side is an install whose roster did not open: every method
// answers as if it had no peers.
type Side struct {
	env  *peer.Env
	port atomic.Int64
	cfg  SideConfig
	name string
	data string
	key  *identity.Key
	dial *peerlink.Dialer
}

// tsStatus is tailscaled's status for the pairing.
type tsStatus struct{ socket string }

func (t tsStatus) Status(ctx context.Context) (tailnet.StatusNode, []tailnet.StatusNode, error) {
	return tailnet.Status(ctx, t.socket)
}

// NewSide opens the roster and makes the peer side's environment. It starts
// nothing: the front needs the environment (Settings → Hosts) before it exists,
// and the listener needs the front (to follow a member over its peer link).
// It returns nil, and logs why, when the roster cannot be opened.
func NewSide(cfg SideConfig, data, name string, key *identity.Key) *Side {
	ros, err := roster.Open(data, key, name, nil)
	if err != nil {
		log.Printf("peer: roster: %v; peers are off", err)
		return nil
	}
	p := &Side{cfg: cfg, name: name, data: data, key: key}
	p.dial = &peerlink.Dialer{Key: key, Resolve: peerlink.ResolveFile(cfg.ResolveFile)}
	p.env = &peer.Env{Key: key, Roster: ros, Name: name, Serve: peer.ServeClient(cfg.RootCAs, cfg.ResolveFile, log.Printf), ServePort: cfg.ServePort, Dial: p.dial,
		Drive: peer.OpenDrive(data), Ignore: peer.OpenIgnored(data), Invites: &peer.Invites{}, Logf: log.Printf, Port: func() int { return int(p.port.Load()) },
		OwnerLogin: p.effectiveOwner}
	p.dial.Opts = p.env.DialOptions // a rotated peer is accepted by its chain; this install shows its own
	if tailnet.Available(cfg.TSSocket) {
		p.env.TS = tsStatus{cfg.TSSocket}
	}
	return p
}

// effectiveOwner is the Tailscale owner login from config, else the roster.
func (p *Side) effectiveOwner() string {
	if p == nil {
		return ""
	}
	if p.cfg.OwnerLogin != "" {
		return p.cfg.OwnerLogin
	}
	return p.env.Roster.OwnerLogin()
}

// Env is the peer environment; nil without a roster.
func (p *Side) Env() *peer.Env {
	if p == nil {
		return nil
	}
	return p.env
}

// OwnerLogin is the owner's login as the roster carries it, for an install that
// has none of its own (a tagged one).
func (p *Side) OwnerLogin() string {
	if p == nil {
		return ""
	}
	return p.env.Roster.OwnerLogin()
}

// Port is the port of the peer listener, 0 while there is none.
func (p *Side) Port() int {
	if p == nil {
		return 0
	}
	return int(p.port.Load())
}

// HostFunc is a Host made of the host's link handler (server.Server.LinkHandler).
type HostFunc func(env *peer.Env) http.Handler

// Members is f.
func (f HostFunc) Members(env *peer.Env) http.Handler { return f(env) }

// Start runs the peer side (Start). host and fr are nil when this install
// has none: pass an untyped nil, never a nil pointer in the interface.
func (p *Side) Start(ctx context.Context, host Host, fr Front, auth Auth) {
	if p == nil {
		return
	}
	Start(ctx, Deps{Config: p.cfg.Config, Name: p.name, Key: p.key, Env: p.env, Dial: p.dial, Port: &p.port,
		Front: fr, Host: host, Auth: auth})
}

// OwnerRoutes adds the roster's calls to the owner socket (OwnerRoutes); it
// adds nothing on a nil Side.
func (p *Side) OwnerRoutes(mux *http.ServeMux) {
	if p == nil {
		return
	}
	OwnerRoutes(Owner{Env: p.env, Key: p.key, Data: p.data, ConfigOwner: p.cfg.OwnerLogin, ConfigNote: p.cfg.ConfigNote,
		Restart: func() { syscall.Kill(os.Getpid(), syscall.SIGHUP) }})(mux)
}
