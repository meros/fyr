package session

// V0.one-client-per-device (decision 0030 Amendment 2 (3), 0042 Amendment 1
// (1)): a client is one phone or computer. On the tailnet it is the node, by
// its stable id, and its sessions hang under it; elsewhere it is the session.
// The client is what the owner sees, signs out and allows again, and its id is
// what a front names to a host (Fyr-Actor), so what is later kept for a client
// (the read-only switch, its passkey) is keyed by that id on every host.

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	nodeClient = "node:"
	// UnboundClient is the one entry of the tailnet sessions from before nodes
	// were recorded. Such a session takes its node's entry at its next use, so
	// what stays here is what no browser came back with.
	UnboundClient = "tailnet:unbound"
	// maxSessionViews is how many of a client's sessions the list names.
	maxSessionViews = 10
)

// What the roster says of a client (roster.Client.State).
const (
	ClientBlocked = "blocked"
	ClientAllowed = "allowed"
)

// NodeClient is the client id of a tailnet node, "" for none.
func NodeClient(node string) string {
	if node == "" {
		return ""
	}
	return nodeClient + node
}

// NodeOf is the tailnet node a client id names, "" for a client that is a session.
func NodeOf(client string) string {
	n, ok := strings.CutPrefix(client, nodeClient)
	if !ok {
		return ""
	}
	return n
}

// Client is the id of the client a session belongs to.
func (d Device) Client() string {
	if d.Node != "" {
		return NodeClient(d.Node)
	}
	return d.ID
}

// unbound: a tailnet session whose node nobody recorded.
func (d Device) unbound() bool { return d.How == HowTailnet && d.Node == "" && !d.Pending }

// ClientRef names a client to the roster.
type ClientRef struct {
	ID, Name, How string
}

// Remote is a client another install says is signed in there.
type Remote struct {
	ClientRef
	Hosts []string  // the installs' names
	Added time.Time // the first of them
	// ReadOnly: the roster says the owner switched it to read-only.
	ReadOnly bool
}

// Gone is what a sign-out ended: the clients, and the sessions they had here.
type Gone struct {
	Clients  []ClientRef
	Sessions []string
	// RootKeys are the ids of the Run as root keys the clients made here
	// (V0.root-run): the front takes them out of every root helper it reaches.
	RootKeys []string
}

// SetRemote sets who lists the other installs' clients (the roster).
func (s *Store) SetRemote(f func() []Remote) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remote = f
}

func (s *Store) remotes() []Remote {
	s.mu.Lock()
	f := s.remote
	s.mu.Unlock()
	if f == nil {
		return nil
	}
	return f() // the roster has its own lock: never under s.mu
}

// OnClients sets what hears that the signed-in clients changed.
func (s *Store) OnClients(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onClients = append(s.onClients, f)
}

func (s *Store) clientsChanged() {
	s.mu.Lock()
	fs := append([]func(){}, s.onClients...)
	s.mu.Unlock()
	for _, f := range fs {
		f()
	}
}

// OnAllow sets what hears of a client the owner allowed again here.
func (s *Store) OnAllow(f func(c ClientRef)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onAllow = append(s.onAllow, f)
}

// shortNode is the machine's own name in a MagicDNS name ("phone").
func shortNode(name string) string {
	n, _, ok := strings.Cut(name, ".")
	if !ok {
		return "" // a browser's name an older build kept here, not a node's
	}
	return n
}

// clientNameLocked is what a client is called: the node's name when one is
// known, else its newest session's.
func (s *Store) clientNameLocked(client string) string {
	var newest *Device
	for _, d := range s.devices {
		if d.Client() == client && (newest == nil || d.LastSeen.After(newest.LastSeen)) {
			newest = d
		}
	}
	if node := NodeOf(client); node != "" {
		if newest != nil && shortNode(newest.NodeName) != "" {
			return shortNode(newest.NodeName)
		}
		if n := s.nodes[node]; n != nil {
			if short := shortNode(n.Name); short != "" {
				return short
			}
			if newest == nil && n.Name != "" {
				return n.Name
			}
		}
	}
	if newest != nil {
		return newest.Name
	}
	return client
}

// Clients lists the clients signed in here (not the waiting ones).
func (s *Store) Clients() []ClientRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []ClientRef
	for _, d := range s.devices {
		if id := d.Client(); !d.Pending && !seen[id] {
			seen[id] = true
			out = append(out, ClientRef{ID: id, Name: s.clientNameLocked(id), How: d.How})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// SessionView is one session of a client as the owner sees it.
type SessionView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen"`
}

// DeviceView is a client as the owner sees it, with its sessions here (newest
// first, at most ten of them; count is all), or a device that waits. No hash.
type DeviceView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Agent    string    `json:"agent,omitempty"` // its browser, when the name is the node's
	How      string    `json:"how"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen"` // the zero time when it has no session here
	Node     string    `json:"node,omitempty"`
	By       string    `json:"by,omitempty"`
	// Count is how many sessions it has here.
	Count    int           `json:"count"`
	Sessions []SessionView `json:"sessions,omitempty"`
	// Hosts are the other installs it is signed in on.
	Hosts []string `json:"hosts,omitempty"`
	// Blocked: its node gets no new session until the owner allows it.
	Blocked bool `json:"blocked,omitempty"`
	// ReadOnly: the owner switched it to read-only (V0.readonly-client).
	ReadOnly bool `json:"readOnly,omitempty"`
	// Unlock are the addresses it has a passkey for (V0.passkey-unlock), and
	// UnlockSetupUntil when its window to set one up ends.
	Unlock           []string  `json:"unlock,omitempty"`
	UnlockSetupUntil time.Time `json:"unlockSetupUntil,omitzero"`
	Pending          bool      `json:"pending,omitempty"`
	Code             string    `json:"code,omitempty"`
	CodeUntil        time.Time `json:"codeUntil,omitempty"`
}

// List is every client, on this install and the others, the devices that wait
// last.
func (s *Store) List() []DeviceView {
	remote := s.remotes()
	s.mu.Lock()
	defer s.mu.Unlock()
	by := map[string][]*Device{}
	out := []DeviceView{}
	for _, d := range s.devices {
		switch {
		case !d.Pending && d.unbound():
			by[UnboundClient] = append(by[UnboundClient], d)
		case !d.Pending:
			by[d.Client()] = append(by[d.Client()], d)
		case !s.now().After(d.CodeUntil):
			out = append(out, DeviceView{ID: d.ID, Name: d.Name, How: d.How, Created: d.Created, LastSeen: d.LastSeen, Node: d.Node, By: d.By, Pending: true, Code: d.Code, CodeUntil: d.CodeUntil, Count: 1})
		}
	}
	elsewhere := map[string]Remote{}
	for _, r := range remote {
		elsewhere[r.ID] = r
		if len(by[r.ID]) == 0 {
			out = append(out, s.unlockViewLocked(DeviceView{ID: r.ID, Name: r.Name, How: r.How, Created: r.Added, Node: NodeOf(r.ID), Hosts: r.Hosts, ReadOnly: r.ReadOnly || s.readOnly[r.ID]}))
		}
	}
	for id, l := range by {
		sort.Slice(l, func(i, j int) bool { return l[i].LastSeen.After(l[j].LastSeen) })
		v := DeviceView{ID: id, Name: s.clientNameLocked(id), How: l[0].How, Created: l[0].Created, LastSeen: l[0].LastSeen, Node: l[0].Node, By: l[0].By, Count: len(l), Hosts: elsewhere[id].Hosts}
		if id == UnboundClient {
			v.Name = "Earlier Tailscale sessions"
		}
		if v.Name != l[0].Name {
			v.Agent = l[0].Name
		}
		if n := s.nodes[v.Node]; n != nil {
			v.Blocked = n.State == ClientBlocked
		}
		v.ReadOnly = s.readOnly[id]
		for i, d := range l {
			if d.Created.Before(v.Created) {
				v.Created = d.Created
			}
			if i < maxSessionViews {
				v.Sessions = append(v.Sessions, SessionView{ID: d.ID, Name: d.Name, Created: d.Created, LastSeen: d.LastSeen})
			}
		}
		out = append(out, s.unlockViewLocked(v))
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Pending != b.Pending {
			return !a.Pending
		}
		if !a.LastSeen.Equal(b.LastSeen) {
			return a.LastSeen.After(b.LastSeen)
		}
		return a.ID < b.ID
	})
	return out
}

// BlockedView is a client that was signed out and may not sign in by itself.
type BlockedView struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// Blocked lists the blocked clients that have no session left here, newest
// first. One that still has a session (an older build's sign-out ended only
// one of them) is in List, marked.
func (s *Store) Blocked() []BlockedView {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := map[string]bool{}
	for _, d := range s.devices {
		if !d.Pending {
			live[d.Node] = true
		}
	}
	out := []BlockedView{}
	for node, n := range s.nodes {
		if n.State == ClientBlocked && !live[node] {
			id := NodeClient(node)
			out = append(out, BlockedView{ID: id, Name: s.clientNameLocked(id), At: n.At})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Revoke signs a client out: every session it has here ends, and with it the
// clients it added (the cascade of 0028); a tailnet node gets no new session
// until it is allowed again. id is the client's, or one of its sessions'; a
// client that is signed in on another install only can be signed out here too,
// and the roster carries it there. It returns the clients' ids. by is
// "owner.sock", "device:<id>" or "roster".
func (s *Store) Revoke(id, by string) []string {
	var known *ClientRef
	for _, r := range s.remotes() {
		if r.ID == id {
			c := r.ClientRef
			known = &c
		}
	}
	s.mu.Lock()
	gone := s.signOutLocked(id, by, known)
	return s.tellGone(gone)
}

// tellGone releases s.mu and tells who listens.
func (s *Store) tellGone(gone Gone) []string {
	fs := append([]func(Gone){}, s.onGone...)
	s.mu.Unlock()
	if len(gone.Clients) == 0 {
		return nil
	}
	for _, f := range fs {
		f(gone)
	}
	ids := make([]string, 0, len(gone.Clients))
	for _, c := range gone.Clients {
		ids = append(ids, c.ID)
	}
	return ids
}

func (s *Store) signOutLocked(id, by string, known *ClientRef) (gone Gone) {
	in := map[string]bool{} // the clients that go, and their sessions' ids
	add := func(c ClientRef) {
		if !in[c.ID] {
			in[c.ID] = true
			gone.Clients = append(gone.Clients, c)
		}
	}
	for _, d := range s.devices {
		if d.ID == id || d.Client() == id || id == UnboundClient && d.unbound() {
			add(ClientRef{ID: d.Client(), Name: s.clientNameLocked(d.Client()), How: d.How})
		}
	}
	if n := s.nodes[NodeOf(id)]; n != nil && n.State != "" { // a node the owner decided on, with no session left
		add(ClientRef{ID: id, Name: s.clientNameLocked(id), How: HowTailnet})
	}
	if known != nil {
		add(*known)
	}
	if len(gone.Clients) == 0 {
		return Gone{}
	}
	ended := map[string]bool{}
	for changed := true; changed; { // its sessions, the clients it added, and theirs
		changed = false
		for h, d := range s.devices {
			c := d.Client()
			if ended[h] || !in[c] && (d.By == "" || !in[d.By]) {
				continue
			}
			add(ClientRef{ID: c, Name: s.clientNameLocked(c), How: d.How})
			ended[h], in[d.ID], changed = true, true, true
			gone.Sessions = append(gone.Sessions, d.ID)
		}
	}
	now := s.now()
	var names []string
	for _, c := range gone.Clients {
		names = append(names, c.ID+" ("+c.Name+")")
		if node := NodeOf(c.ID); node != "" {
			s.blockNodeLocked(node, c.Name, now)
		}
	}
	for h := range ended {
		delete(s.devices, h)
		delete(s.saved, h)
		s.endGrantLocked(h)
		delete(s.proofs, h)
		delete(s.challenges, h)
	}
	rootKeys := false
	for _, c := range gone.Clients { // V0.passkey-unlock: a signed-out client's passkeys go with it
		delete(s.passkeys, c.ID)
		s.endClientGrantsLocked(c.ID)
		for _, k := range s.rootKeys[c.ID] { // V0.root-run: and its Run as root keys (0051 3)
			gone.RootKeys = append(gone.RootKeys, k.ID)
			rootKeys = true
		}
		delete(s.rootKeys, c.ID)
	}
	s.saveJSON(kvPasskeys, s.passkeys)
	if rootKeys {
		s.saveJSON(kvRootKeys, s.rootKeys)
	}
	s.saveLocked()
	s.saveJSON(kvNodes, s.nodes)
	s.auditLocked("revoke", by, strings.Join(names, ", "))
	return gone
}

// blockNodeLocked keeps what the node was, so that allowing it again on
// another install brings back that and no more.
func (s *Store) blockNodeLocked(node, name string, now time.Time) {
	n := s.nodes[node]
	if n == nil {
		n = &NodeRec{}
		s.nodes[node] = n
	}
	if n.State == ClientBlocked {
		if n.Was == "" { // an older build's block: from now on it is the whole client's
			n.Was = "approved"
		}
		return
	}
	n.Was = nodeNew
	if n.State == "approved" {
		n.Was = "approved"
	}
	if shortNode(n.Name) == "" {
		n.Name = name
	}
	n.State, n.At, n.Device = ClientBlocked, now, ""
}

// nodeNew is NodeRec.Was of a node this install never approved.
const nodeNew = "new"

// Allow lets a client that was signed out sign in again: the owner's press is
// its approval here. The roster carries it to the other installs.
func (s *Store) Allow(id, by string) (ClientRef, bool) {
	s.mu.Lock()
	n := s.nodes[NodeOf(id)]
	if n == nil || n.State != ClientBlocked {
		s.mu.Unlock()
		return ClientRef{}, false
	}
	n.State, n.Was, n.At = "approved", "", s.now()
	c := ClientRef{ID: id, Name: s.clientNameLocked(id), How: HowTailnet}
	s.saveJSON(kvNodes, s.nodes)
	s.auditLocked("allow", by, c.ID+" ("+c.Name+")")
	fs := append([]func(ClientRef){}, s.onAllow...)
	s.mu.Unlock()
	for _, f := range fs {
		f(c)
	}
	return c, true
}

// ApplyClient takes what the roster says of a tailnet client, once for each
// statement (at is the statement's): blocked ends its sessions here and blocks
// its node; allowed gives the node back what it was here, so a node this
// install never approved still waits for approval. It can come from another
// install or be this one's own, which changes nothing.
func (s *Store) ApplyClient(id, name, state string, at time.Time) {
	node := NodeOf(id)
	if node == "" {
		return
	}
	s.mu.Lock()
	n := s.nodes[node]
	if n != nil && !at.After(n.RosterAt) {
		s.mu.Unlock()
		return
	}
	var gone Gone
	switch {
	case state == ClientBlocked && (n == nil || n.State != ClientBlocked || s.hasClientLocked(id)):
		gone = s.signOutLocked(id, "roster", &ClientRef{ID: id, Name: name, How: HowTailnet})
		n = s.nodes[node]
	case state == ClientAllowed && n != nil && n.State == ClientBlocked:
		n.State, n.At = "approved", s.now() // "": an older build's block, of a node that was in use
		if n.Was == nodeNew {
			n.State = ""
		}
		n.Was = ""
		s.auditLocked("allow", "roster", id+" ("+name+")")
	case n == nil:
		n = &NodeRec{Name: name, At: s.now()}
		s.nodes[node] = n
	}
	n.RosterAt = at
	s.saveJSON(kvNodes, s.nodes)
	s.tellGone(gone)
}

func (s *Store) hasClientLocked(id string) bool {
	for _, d := range s.devices {
		if d.Client() == id {
			return true
		}
	}
	return false
}

// BindNode records the tailnet node a session came through, for one whose
// record has none (a V0.130 record, or a session made by a link or a code):
// from then on it is under the node's client. approve: it signed in through
// the tailnet during observe, so the node is approved (decision 0030 5.2). A
// session on a client the owner signed out ends here: ok is false.
func (s *Store) BindNode(sessionID, node, nodeName string, approve bool) (d Device, ok bool) {
	s.mu.Lock()
	for h, x := range s.devices {
		if x.ID != sessionID || x.Pending {
			continue
		}
		if x.Node != "" {
			d = *x
			s.mu.Unlock()
			return d, true
		}
		// A block from an older build (Was is "") ended one session and left the
		// others: they stay. Every other block is of the whole client.
		if n := s.nodes[node]; n != nil && n.State == ClientBlocked && n.Was != "" {
			delete(s.devices, h)
			delete(s.saved, h)
			s.saveLocked()
			s.auditLocked("revoke", "auto", fmt.Sprintf("%s (%s) came from a client that was signed out", x.ID, x.Name))
			s.mu.Unlock()
			s.clientsChanged()
			return Device{}, false
		}
		x.Node, x.NodeName = node, nodeName
		s.saveLocked()
		if approve {
			s.approveNodeLocked(node, nodeName, x.ID)
		}
		d = *x
		s.mu.Unlock()
		s.clientsChanged()
		return d, true
	}
	s.mu.Unlock()
	return Device{}, false
}

// unlockViewLocked adds what the row says of the client's unlock.
func (s *Store) unlockViewLocked(v DeviceView) DeviceView {
	v.Unlock = s.passkeyNamesLocked(v.ID)
	u := s.enrol[v.ID]
	for _, d := range s.devices { // V0.passkey-step-up: a full client's own windows (fyr open, a confirmation)
		if !d.Pending && d.Client() == v.ID {
			if w := s.enrolOpenLocked(d); w.After(u) {
				u = w
			}
		}
	}
	if s.now().Before(u) {
		v.UnlockSetupUntil = u
	}
	return v
}
