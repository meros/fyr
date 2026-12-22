package peerwire

import (
	"strings"
	"sync"

	"github.com/meros/fyr/internal/roster"
	"github.com/meros/fyr/internal/session"
)

// wireClients keeps the front's signed-in clients and the roster in step
// (decision 0030 3.4, V0.one-client-per-device): the roster holds one add for
// each client, not for each session; a sign-out or an allow on any install
// holds on all of them; and the front can list the other installs' clients.
func wireClients(ros *roster.Roster, st Auth) {
	var mu sync.Mutex // one round at a time, so an older list never ends a newer client
	tell := func() {
		mu.Lock()
		defer mu.Unlock()
		here := map[string]bool{}
		for _, c := range st.Clients() {
			here[c.ID] = true
			ros.DeviceAdd(c.ID, c.Name, c.How) // a host takes a client a member signed in (Fyr-Actor), an older one too
			if c.How != session.HowTailnet || session.NodeOf(c.ID) != "" {
				ros.SetClient(c.ID, c.Name, c.How, true)
			}
		}
		for _, c := range ros.Clients() {
			// A session that is over is over. A node stays the owner's client while
			// it has no session: it signs in by itself.
			if !here[c.ID] && session.NodeOf(c.ID) == "" {
				ros.SetClient(c.ID, c.Name, c.How, false)
			}
		}
	}
	st.SetRemote(func() (out []session.Remote) {
		for _, c := range ros.Clients() {
			if c.Blocked {
				continue
			}
			r := session.Remote{ClientRef: session.ClientRef{ID: c.ID, Name: c.Name, How: c.How}, Added: c.Added, ReadOnly: c.ReadOnly}
			for _, id := range c.Installs {
				if m, in := ros.Member(id); in && id != ros.Self() {
					r.Hosts = append(r.Hosts, orID(m))
				}
			}
			if len(r.Hosts) > 0 {
				out = append(out, r)
			}
		}
		return out
	})
	st.OnClients(tell)
	st.OnRevoke(func(g session.Gone) {
		for _, c := range g.Clients {
			if session.NodeOf(c.ID) != "" {
				ros.BlockClient(c.ID, c.Name)
			} else {
				ros.DeviceRevoke(c.ID)
			}
		}
	})
	st.OnAllow(func(c session.ClientRef) { ros.AllowClient(c.ID, c.Name) })
	st.OnReadOnly(func(c session.ClientRef, on bool) { ros.SetReadOnly(c.ID, c.Name, on) }) // V0.readonly-client
	take := func() {
		for _, c := range ros.Clients() {
			if c.Ruled {
				state := session.ClientAllowed
				if c.Blocked {
					state = session.ClientBlocked
				}
				st.ApplyClient(c.ID, c.Name, state, c.At)
			}
		}
		for _, d := range st.Signed() {
			if ros.DeviceRevoked(d.ID) {
				st.Revoke(d.ID, "roster")
			}
		}
	}
	switches := func() {
		st.SyncReadOnly(func() (out []session.Switch) {
			for _, c := range ros.Clients() {
				out = append(out, session.Switch{ID: c.ID, Name: c.Name, On: c.ReadOnly})
			}
			return out
		})
	}
	ros.OnChange(func() {
		take()
		// On its own: this change can be the switch the store is telling the
		// roster of right now, and SyncReadOnly waits until it has.
		go switches()
	})
	take()
	switches()
	tell()
}

func orID(m roster.Member) string {
	if n := strings.TrimSpace(m.Name); n != "" {
		return n
	}
	return m.ID
}
