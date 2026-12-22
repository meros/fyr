package session

// V0.readonly-default (decision 0042 Amendment 1 (2)): a new phone or tablet
// starts read-only. What it is is read from its tailnet node's system when
// tailscaled says, else from its browser's name; either can be faked, so it
// sets the default and nothing else. The press that let it in (an approval,
// or the link a full device or the owner socket made) is the full client's
// allow of rule 4, so it may set up its passkey unlock at once. Clients that
// exist keep what they are.

import "strings"

// MobileName: a browser's name (front.BrowserName) says a phone or tablet.
func MobileName(name string) bool {
	for _, k := range []string{" on Android", " on iPhone", " on iPad"} {
		if strings.Contains(name, k) {
			return true
		}
	}
	return false
}

// MobileOS: a tailnet node's system (whois Hostinfo.OS) is a phone's or a tablet's.
func MobileOS(os string) bool {
	switch strings.ToLower(os) {
	case "android", "ios", "ipados":
		return true
	}
	return false
}

// MarkPhone records that a device that waits for approval is a phone: its
// node's system said so.
func (s *Store) MarkPhone(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devices {
		if d.ID == id && d.Pending && !d.Phone {
			d.Phone = true
			s.saveLocked()
		}
	}
}

// approver is who let d in, as the audit trail names them.
func approver(d *Device) string {
	if d.By == "" {
		return "owner.sock"
	}
	return "device:" + d.By
}

// newPhone is one letting-in: what must be known before it, and the client it
// started read-only, if it did.
type newPhone struct {
	elsewhere map[string]bool // the clients signed in on another install
	started   *ClientRef
}

// newPhone reads the roster for a letting-in. The caller holds s.switching from
// here until tellPhone, and not s.mu: the roster has its own lock.
func (s *Store) newPhone() *newPhone {
	n := &newPhone{elsewhere: map[string]bool{}}
	for _, r := range s.remotes() {
		n.elsewhere[r.ID] = true
	}
	return n
}

// startPhoneLocked makes d read-only when it is a phone and a new client: no
// other session of it is signed in here or on another install (the roster says
// so), and nothing was switched for it before. It runs in the step that lets d
// in, under the same hold of s.mu and before d is saved, so no request and no
// listener ever finds the new phone full (V0.readonly-from-the-start).
//
// A session the owner socket made (HowLocal: fyr open, and the desktop apps on
// the laptop and the Mac) is never a new phone: it was made on the machine
// that runs Fyr, whatever its browser says.
func (s *Store) startPhoneLocked(n *newPhone, d *Device) {
	client := d.Client()
	if !d.Phone || d.How == HowLocal || n.elsewhere[client] || s.readOnly[client] {
		return
	}
	for _, x := range s.devices {
		if x.ID != d.ID && !x.Pending && x.Client() == client {
			return
		}
	}
	by := approver(d)
	s.auditLocked("new-phone", by, client+" ("+d.Name+") starts read-only")
	c := ClientRef{ID: client, Name: s.clientNameLocked(client), How: d.How}
	s.switchLocked(c, true, by)
	n.started = &c
}

// tellPhone tells the roster and the front of the phone that started read-only.
func (s *Store) tellPhone(n *newPhone) {
	if n.started != nil {
		s.tellReadOnly(*n.started, true)
	}
}
