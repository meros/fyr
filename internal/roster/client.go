package roster

import (
	"sort"
	"time"
)

// Client is what the members say of one client (V0.one-client-per-device).
type Client struct {
	ID, Name, How string
	// Installs are the ids of the installs it is signed in at; Added is when the
	// first of them said so.
	Installs []string
	Added    time.Time
	// Ruled: the owner signed it out or allowed it again; Blocked is the latest
	// of the two, and At its time.
	Ruled, Blocked bool
	At             time.Time
	// ReadOnly: the owner switched it to read-only (V0.readonly-client), the
	// latest of client-readonly and client-full.
	ReadOnly bool
}

func ruling(kind string) bool { return kind == KindClientBlock || kind == KindClientAllow }

// switching: the owner's read-only switch on a client (V0.readonly-client).
func switching(kind string) bool { return kind == KindClientReadOnly || kind == KindClientFull }

// after orders two statements on one subject alike on every install: by time;
// a block before an allow of the same second counts last; then by id.
func after(a, b Statement) bool {
	if !a.At.Equal(b.At) {
		return a.At.After(b.At)
	}
	if a.Kind != b.Kind && ruling(a.Kind) {
		return a.Kind == KindClientBlock
	}
	return a.ID() > b.ID()
}

func clientsOf(stmts map[string]Statement, valid func(Statement) bool) map[string]*Client {
	type at struct{ client, install string }
	presence := map[at]Statement{}
	rules := map[string]Statement{}
	switches := map[string]Statement{}
	for _, s := range stmts {
		switch s.Kind {
		case KindClientAdd, KindClientEnd:
			k := at{s.Subject, s.By}
			if o, ok := presence[k]; (!ok || after(s, o)) && valid(s) {
				presence[k] = s
			}
		case KindClientBlock, KindClientAllow:
			if o, ok := rules[s.Subject]; (!ok || after(s, o)) && valid(s) {
				rules[s.Subject] = s
			}
		case KindClientReadOnly, KindClientFull:
			if o, ok := switches[s.Subject]; (!ok || after(s, o)) && valid(s) {
				switches[s.Subject] = s
			}
		}
	}
	out := map[string]*Client{}
	get := func(id string) *Client {
		if out[id] == nil {
			out[id] = &Client{ID: id}
		}
		return out[id]
	}
	for k, s := range presence {
		if s.Kind != KindClientAdd {
			continue
		}
		c := get(k.client)
		c.Installs = append(c.Installs, k.install)
		if c.Added.IsZero() || s.At.Before(c.Added) {
			c.Added, c.Name, c.How = s.At, s.Device, s.How
		}
	}
	for id, s := range rules {
		c := get(id)
		c.Ruled, c.Blocked, c.At = true, s.Kind == KindClientBlock, s.At
		if c.Name == "" {
			c.Name = s.Device
		}
	}
	for id, s := range switches {
		c := get(id)
		c.ReadOnly = s.Kind == KindClientReadOnly
		if c.Name == "" {
			c.Name = s.Device
		}
	}
	for _, c := range out {
		sort.Strings(c.Installs)
	}
	return out
}

// Clients lists what the members say of each client, by id; one whose id was
// revoked for ever is left out.
func (r *Roster) Clients() []Client {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Client, 0, len(r.clients))
	for id, c := range r.clients {
		if !r.revoked[id] {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (c *Client) at(install string) bool {
	if c != nil {
		for _, i := range c.Installs {
			if i == install {
				return true
			}
		}
	}
	return false
}

// SetClient says that a client is signed in here (here), or no longer is. It
// writes only a change, so a client's many sessions are one statement.
func (r *Roster) SetClient(id, name, how string, here bool) {
	kind := KindClientEnd
	if here {
		kind = KindClientAdd
	}
	r.say(Statement{Kind: kind, Subject: id, Device: name, How: how}, func() bool {
		return !r.revoked[id] && r.clients[id].at(r.self.ID()) != here
	})
}

// BlockClient signs a client out on every install; AllowClient lets it sign in
// again. The later of the two counts, whichever install said it.
func (r *Roster) BlockClient(id, name string) {
	r.say(Statement{Kind: KindClientBlock, Subject: id, Device: name}, func() bool {
		c := r.clients[id]
		return c == nil || !c.Blocked
	})
}

// AllowClient is BlockClient's way back.
func (r *Roster) AllowClient(id, name string) {
	r.say(Statement{Kind: KindClientAllow, Subject: id, Device: name}, func() bool {
		c := r.clients[id]
		return c == nil || !c.Ruled || c.Blocked
	})
}

// SetReadOnly is the owner's read-only switch on a client (V0.readonly-client):
// on every install, the later word counts. It writes only a change.
func (r *Roster) SetReadOnly(id, name string, on bool) {
	kind := KindClientFull
	if on {
		kind = KindClientReadOnly
	}
	r.say(Statement{Kind: kind, Subject: id, Device: name}, func() bool {
		c := r.clients[id]
		return (c != nil && c.ReadOnly) != on
	})
}

// ClientReadOnly: the owner switched the client to read-only.
func (r *Roster) ClientReadOnly(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.clients[id]
	return c != nil && c.ReadOnly
}

// say signs and keeps s when need (called with the lock held) says so.
func (r *Roster) say(s Statement, need func() bool) {
	r.mu.Lock()
	if !need() {
		r.mu.Unlock()
		return
	}
	r.addLocked(r.sign(s))
	r.recomputeLocked()
	r.saveLocked()
	r.mu.Unlock()
	r.changed()
}
