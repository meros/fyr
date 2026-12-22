// Package peerwire runs an install's peer side (decision 0030 3.6, Amendment
// 1, V0.158–V0.175): the mesh of links to the roster's members, the peer
// port and mDNS, the peer way in's mode (enforce removes the old host
// listeners), a front following each member over its link, and the devices
// kept in step with the roster. fyrd makes a Side (NewSide) and starts it;
// Start runs on the Deps a Side builds.
package peerwire

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/discovery"
	"github.com/meros/fyr/internal/front"
	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/peerlink"
	"github.com/meros/fyr/internal/roster"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/tailnet"
)

// Front is what the peer side asks of this install's front (*front.Front).
type Front interface {
	// DropPeers stops following the hosts reached only through an install
	// that is no longer a member.
	DropPeers(member func(id string) bool)
	// UsePeerLink follows member id over its link.
	UsePeerLink(id, name string, ep front.PeerEndpoint)
}

// Host is what the peer side asks of this install's host (a server.Server).
type Host interface {
	// Members is the host's handler for the requests a member sends over a
	// link.
	Members(env *peer.Env) http.Handler
}

// Auth is the front's ways in and devices (*session.Store).
type Auth interface {
	Signed() []session.Device
	Clients() []session.ClientRef
	OnClients(f func())
	OnRevoke(f func(g session.Gone))
	OnAllow(f func(c session.ClientRef))
	Revoke(id, by string) []string
	ApplyClient(id, name, state string, at time.Time)
	SetRemote(f func() []session.Remote)
	// V0.readonly-client: the read-only switch, both ways.
	OnReadOnly(f func(c session.ClientRef, on bool))
	SyncReadOnly(read func() []session.Switch)
}

// Config is the peer side's part of fyrd's config.
type Config struct {
	PeerListen     string        // the peer port's address; "": no peer port
	LANBusFile     string        // tests: the LAN is this file, not mDNS
	MDNS           bool          // announce and browse on the LAN (with a peer port)
	LinkBackoff    time.Duration // the mesh's first redial wait
	LinkDial       time.Duration // the mesh's dial timeout
	LinkMaxBackoff time.Duration // the mesh's longest redial wait; 0 is five minutes
	Every          time.Duration // the sync round
	OwnerLogin     string        // the configured owner login
	TSSocket       string        // tailscaled's socket
}

// Deps are what Start runs on. Front, Host and Auth are nil when the install
// has none (role host has no front; a front only has no host).
type Deps struct {
	Config Config
	Name   string
	Key    *identity.Key
	Env    *peer.Env
	Dial   *peerlink.Dialer
	// Port is where Start publishes the peer port, once it listens.
	Port  *atomic.Int64
	Front Front
	Host  Host
	Auth  Auth
	// Self is this node's tailnet login and name (tailnet.Self when nil).
	Self func() (login, dns string, err error)
}

// Start runs the peer port when the config has one, pairing and sync. With
// no peer port the roster still exists (the install is its own member) and
// nothing pairs. It returns once everything is started; ctx ends it.
func Start(ctx context.Context, d Deps) {
	cfg, env, ros, key, name := d.Config, d.Env, d.Env.Roster, d.Key, d.Name
	dial := d.Dial
	if cfg.OwnerLogin != "" {
		// V0.owner-without-tailnet: config's ownerLogin is recorded in the roster so
		// paired installs (a tagged server among them) learn it by sync.
		ros.SetOwnerLogin(cfg.OwnerLogin)
	}
	self := d.Self
	if self == nil && tailnet.Available(cfg.TSSocket) {
		self = func() (string, string, error) { return tailnet.Self(ctx, cfg.TSSocket) }
	}
	selfHost := ""
	if self == nil {
		log.Printf("tailnet: off (tailscaled not running); serving without a tailnet")
	} else {
		// V0.owner-without-tailnet (#197): tailnet.Self supplies only the MagicDNS
		// address hint; owner identity never falls back to it.
		_, dns, err := self()
		if err == nil || errors.Is(err, tailnet.ErrTagged) {
			selfHost = dns
		}
		owner, source := cfg.OwnerLogin, "config"
		if owner == "" {
			owner, source = ros.OwnerLogin(), "roster"
		}
		switch {
		case owner != "":
			log.Printf("tailnet: owner %s (%s)", owner, source)
		case errors.Is(err, tailnet.ErrTagged):
			log.Printf("peer: this install is tagged and has no owner login yet: set ownerLogin, run 'fyr auth owner <login>', or pair it with an invite to learn it from the roster")
		case err == nil:
			log.Printf("tailnet: no ownerLogin configured; set ownerLogin in config.json or run 'fyr auth owner <login>' to allow Tailscale Serve sign-in")
		default:
			log.Printf("tailnet: off (%v); serving without a tailnet", err)
		}
	}
	// The mesh (decision 0030 Amendment 1): one two-way link per member, opened by either
	// side. The peer handler serves the requests a peer sends over any link.
	var members http.Handler = http.NotFoundHandler()
	if d.Host != nil {
		members = d.Host.Members(env)
	}
	handler := env.Handler(members)
	peerOf := func(m roster.Member) peerlink.Peer {
		return peerlink.Peer{ID: m.ID, Key: m.Key, Name: m.Name, Host: m.Host, Port: m.Port}
	}
	mesh := peerlink.New(peerlink.Config{Key: key, Dialer: dial, Handler: handler, Logf: log.Printf,
		MinBackoff: cfg.LinkBackoff, MaxBackoff: cfg.LinkMaxBackoff, DialTimeout: cfg.LinkDial,
		Members: func() []peerlink.Peer {
			var out []peerlink.Peer
			for _, m := range ros.Members() {
				if m.ID != key.ID() {
					out = append(out, peerOf(m))
				}
			}
			return out
		},
		Member: func(pub ed25519.PublicKey, chain []roster.Statement) (peerlink.Peer, bool) {
			m, ok := env.MemberByKey(pub, chain)
			return peerOf(m), ok
		},
		SelfRemoved: ros.SelfRemoved,
		Candidates:  func(id string) []string { return env.LANAddrs(ctx, id) },
		OnUp:        func(string) { env.Kick() }})
	env.Mesh = mesh
	var mdns *discovery.MDNS
	if cfg.LANBusFile != "" {
		env.LAN = discovery.File(cfg.LANBusFile)
	}
	// A removal closes what the removed install had open, and a front stops following a
	// host that was reached only through it.
	ros.OnChange(func() {
		env.CloseRemoved()
		if d.Front != nil {
			d.Front.DropPeers(func(id string) bool { _, in := ros.Member(id); return in })
		}
		if ros.SelfRemoved() {
			log.Printf("peer: this install was removed from the roster by another member; it serves no peer and pairs with none until the owner pairs it again")
		}
	})
	if d.Auth != nil {
		wireClients(ros, d.Auth)
	}
	// A front prefers the peer link to every member that has a peer port.
	if fr := d.Front; fr != nil {
		follow := func() {
			for _, m := range ros.Members() {
				if m.ID == key.ID() {
					continue
				}
				// membership decides who is followed; an address only decides who is dialled
				fr.UsePeerLink(m.ID, m.Name, front.PeerEndpoint{ID: m.ID, Addr: Addr(m), Mesh: mesh})
			}
		}
		ros.OnChange(follow)
		follow()
	}
	if cfg.PeerListen != "" {
		ln, err := net.Listen("tcp", cfg.PeerListen)
		if err != nil {
			log.Printf("peer: listen %s: %v; peer listener is off (outbound links only)", cfg.PeerListen, err)
		} else {
			hs, err := peerlink.ServeMesh(ln, key, handler, mesh.Accept, ros.RotationChain()...)
			if err != nil {
				ln.Close()
				log.Printf("peer: %v; peer listener is off (outbound links only)", err)
			} else {
				d.Port.Store(int64(ln.Addr().(*net.TCPAddr).Port))
				go func() { <-ctx.Done(); hs.Close() }()
				ros.SetAddress(name, selfHost, int(d.Port.Load()))
				log.Printf("peer: peer port at %s (TLS 1.3, key %s)", ln.Addr(), key.ID())
				if cfg.LANBusFile == "" && cfg.MDNS {
					mdns = &discovery.MDNS{ID: key.ID(), Port: int(d.Port.Load()), Logf: log.Printf}
					env.LAN = mdns
					if err := mdns.Start(ctx); err != nil {
						log.Printf("peer: mDNS: %v; this install is not found on the LAN, and finds no one there", err)
					}
				}
			}
		}
	}
	ros.OnChange(mesh.Changed)
	go mesh.Run(ctx)
	go env.Run(ctx, cfg.Every)
}

// Addr is where a member's peer port is dialled: its host (else its name) and
// port; "" without a port.
func Addr(m roster.Member) string {
	if m.Port == 0 {
		return ""
	}
	host := m.Host
	if host == "" {
		host = m.Name
	}
	return net.JoinHostPort(host, strconv.Itoa(m.Port))
}
