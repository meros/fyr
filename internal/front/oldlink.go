package front

// What still uses the old link between installs (V0.app-session-at-start):
// tailscaled's whois listener, a loopback host port, a configured address.
// Settings → Hosts names it, so the owner pairs those hosts before the
// release that removes the old link (decision 0030 Amendment 2 (2)).

import (
	"context"
	"net"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/meros/fyr/internal/principal"
)

// oldUseFor is how long one use of the old link counts: a machine that sleeps
// at night is still named in the morning.
const oldUseFor = 24 * time.Hour

// maxOldUses bounds what OldUses keeps.
const maxOldUses = 32

// OldLink is the peer state's `oldLink`.
type OldLink struct {
	// Hosts are the ones this front reaches over the old link.
	Hosts []OldLinkHost `json:"hosts"`
	// Fronts are the installs that reached this install's host over it.
	Fronts []OldLinkFront `json:"fronts"`
}

// OldLinkHost is a host this front follows over the old link. Paired: it has a
// pinned link too, which is down.
type OldLinkHost struct {
	Name   string `json:"name"`
	Paired bool   `json:"paired"`
}

// OldLinkFront is an install that used this host's old listener last at At.
type OldLinkFront struct {
	Name   string    `json:"name"`
	Paired bool      `json:"paired"`
	At     time.Time `json:"at"`
}

// OldUses remembers who used the host's old listeners, in memory.
type OldUses struct {
	mu  sync.Mutex
	by  map[string]oldUse // by install id, else by address
	Now func() time.Time  // nil: time.Now
}

type oldUse struct {
	id, addr string
	at       time.Time
}

func (u *OldUses) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

// Hear notes a request the old listeners served. The install id is what the
// request says of itself: it is only shown.
func (u *OldUses) Hear(r *http.Request) {
	if u == nil {
		return
	}
	id := ""
	if p, err := principal.Parse(r.Header.Get(principal.Header)); err == nil {
		if id = p.Front; id == "" && p.Kind == principal.KindInstall {
			id = p.ID
		}
	}
	addr, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		addr = r.RemoteAddr
	}
	key := id
	if key == "" {
		key = addr
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.by == nil {
		u.by = map[string]oldUse{}
	}
	if _, ok := u.by[key]; !ok && len(u.by) >= maxOldUses {
		oldest := ""
		for k, x := range u.by {
			if oldest == "" || x.at.Before(u.by[oldest].at) {
				oldest = k
			}
		}
		delete(u.by, oldest)
	}
	u.by[key] = oldUse{id: id, addr: addr, at: u.now()}
}

func (u *OldUses) list() []oldUse {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []oldUse
	for _, x := range u.by {
		if u.now().Sub(x.at) < oldUseFor {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.After(out[j].at) })
	return out
}

// oldLink is what still uses the old link, nil when nothing does.
func (f *Front) oldLink(ctx context.Context) *OldLink {
	out := OldLink{Hosts: f.oldLinkHosts(), Fronts: f.oldLinkFronts(ctx)}
	if len(out.Hosts) == 0 && len(out.Fronts) == 0 {
		return nil
	}
	return &out
}

func (f *Front) oldLinkHosts() []OldLinkHost {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []OldLinkHost{}
	for _, l := range f.all() {
		if l.cfg.Dial != nil || l.gone || l.lt == nil || l.lt.whoisBase == nil {
			continue
		}
		switch {
		case !l.lt.hasPeer():
			out = append(out, OldLinkHost{Name: l.name()})
		case l.online && l.lt.linkStatus().State != "up": // a host that is off uses no link
			out = append(out, OldLinkHost{Name: l.name(), Paired: true})
		}
	}
	return out
}

func (f *Front) oldLinkFronts(ctx context.Context) []OldLinkFront {
	out := []OldLinkFront{}
	uses := f.opt.OldUses.list()
	if len(uses) == 0 {
		return out
	}
	type member struct {
		name string
		up   bool
	}
	members := map[string]member{}
	if f.opt.Peer != nil {
		for _, m := range f.opt.Peer.Members() {
			members[m.ID] = member{m.Name, m.Link != nil && m.Link.State == "up"}
		}
	}
	for _, x := range uses {
		m, paired := members[x.id]
		if paired && m.up {
			continue // it is back on its pinned link
		}
		name := m.name
		if name == "" {
			name = f.nodeName(ctx, x.addr)
		}
		out = append(out, OldLinkFront{Name: name, Paired: paired, At: x.at.UTC()})
	}
	return out
}

// nodeName is the tailnet name of the machine at addr, else the address.
func (f *Front) nodeName(ctx context.Context, addr string) string {
	if f.opt.Tailnet == nil || net.ParseIP(addr).IsLoopback() {
		return addr
	}
	ctx, cancel := context.WithTimeout(ctx, tailnetLookupTimeout)
	defer cancel()
	if n, err := f.opt.Tailnet.Node(ctx, addr); err == nil && n.Name != "" {
		return n.Name
	}
	return addr
}
