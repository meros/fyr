package session

// V0.readonly-client (decision 0042 1, Amendment 1 (1)): the owner's
// read-only switch on a client. It is kept by the client's id, so all of a
// phone's sessions, and a session the node makes later, are read-only alike;
// the roster carries it to every install (peerwire), and what it says comes
// back here with ApplyReadOnly.

import (
	"errors"
	"sort"
)

const kvReadOnly = "auth.readonly"

// ErrNoClient: the switch names no client this install knows.
var ErrNoClient = errors.New("no such device")

// ReadOnly: the owner switched the client to read-only.
func (s *Store) ReadOnly(client string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readOnly[client]
}

// SetReadOnly is the owner's switch. id is a client's, or one of its
// sessions'; by is who switched it, for the audit trail. It tells the roster
// and every other listener (OnReadOnly) of a change.
func (s *Store) SetReadOnly(id string, on bool, by string) (ClientRef, error) {
	remote := s.remotes()
	s.mu.Lock()
	c, ok := s.clientRefLocked(id)
	if !ok {
		for _, r := range remote {
			if r.ID == id {
				c, ok = r.ClientRef, true
			}
		}
	}
	if !ok {
		s.mu.Unlock()
		return ClientRef{}, ErrNoClient
	}
	changed := s.setReadOnlyLocked(c.ID, on)
	if changed {
		ev := "read-only"
		if !on {
			ev = "full"
		}
		s.auditLocked(ev, by, c.ID+" ("+c.Name+")")
		s.switchedLocked(c.ID, on, by)
	} else if on {
		// V0.readonly-reopens-setup: pressing read-only on a client that is
		// read-only already is still a full client's or the owner socket's
		// allow (0042 rule 4), so it opens the window again. Only this press
		// does: the roster's repeat of a switch (ApplyReadOnly) opens nothing.
		s.allowEnrolLocked(c.ID, by)
	}
	fs := append([]func(ClientRef, bool){}, s.onReadOnly...)
	s.mu.Unlock()
	if changed {
		for _, f := range fs {
			f(c, on)
		}
	}
	return c, nil
}

// ApplyReadOnly takes what the roster says of a client's switch. A change is
// told to the listeners as one made here would be, so a client locked from
// another install loses its forwards here too.
func (s *Store) ApplyReadOnly(id, name string, on bool) {
	s.mu.Lock()
	changed := s.setReadOnlyLocked(id, on)
	if changed {
		ev := "read-only"
		if !on {
			ev = "full"
		}
		s.auditLocked(ev, "roster", id+" ("+name+")")
		s.switchedLocked(id, on, "roster")
	}
	fs := append([]func(ClientRef, bool){}, s.onReadOnly...)
	s.mu.Unlock()
	if changed {
		for _, f := range fs {
			f(ClientRef{ID: id, Name: name}, on)
		}
	}
}

// OnReadOnly is told of each change of a client's switch, wherever it was
// made.
func (s *Store) OnReadOnly(f func(c ClientRef, on bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onReadOnly = append(s.onReadOnly, f)
}

// ReadOnlyClients lists the clients switched to read-only, sorted.
func (s *Store) ReadOnlyClients() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.readOnly))
	for id := range s.readOnly {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// switchedLocked is what a change of the switch does to the unlock
// (V0.passkey-unlock): every unlock of the client ends, and a client switched
// to read-only may set up its unlock for EnrolFor. The press that switched it
// was a full client's or the owner socket's, which is the allow rule 4 asks
// for.
func (s *Store) switchedLocked(client string, on bool, by string) {
	s.endClientGrantsLocked(client)
	if on {
		s.allowEnrolLocked(client, by)
	}
}

func (s *Store) setReadOnlyLocked(id string, on bool) bool {
	if s.readOnly[id] == on {
		return false
	}
	if on {
		s.readOnly[id] = true
	} else {
		delete(s.readOnly, id)
	}
	s.saveJSON(kvReadOnly, s.readOnly)
	return true
}

// clientRefLocked is the client of id, a client's or a session's.
func (s *Store) clientRefLocked(id string) (ClientRef, bool) {
	for _, d := range s.devices {
		if d.Pending {
			continue
		}
		if d.ID == id || d.Client() == id {
			cid := d.Client()
			return ClientRef{ID: cid, Name: s.clientNameLocked(cid), How: d.How}, true
		}
	}
	if node := NodeOf(id); node != "" && s.nodes[node] != nil {
		return ClientRef{ID: id, Name: s.clientNameLocked(id), How: HowTailnet}, true
	}
	return ClientRef{}, false
}
