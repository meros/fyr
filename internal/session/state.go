package session

// Decision 0030 slice 2 (V0.157): what a front stores about who may sign in,
// besides the devices: the tailnet nodes the owner approved or blocked, an
// audit trail, and the approval codes of devices that wait. Sign-in is always
// required (0030 Amendment 2, V0.observe-gone): there are no modes.

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	kvModes = "auth.modes" // what an older build stored; cleared on open
	kvNodes = "auth.nodes"
	kvAudit = "auth.audit"

	codeTTL     = 5 * time.Minute
	maxWrong    = 5               // wrong approval tries that end every open code
	wrongWindow = 5 * time.Minute // ... within this time
	maxPerMin   = 10              // approval attempts and code requests a minute, per front
	maxPending  = 20              // devices waiting for approval at once
	auditKeep   = 200
	codeAlpha   = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0 O 1 I: 32 symbols, 8 of them are 40 bits
)

// NodeRec is a tailnet node the owner approved or blocked.
type NodeRec struct {
	State  string    `json:"state"` // approved, blocked, or "" (nothing decided)
	Name   string    `json:"name"`
	Device string    `json:"device,omitempty"` // the device it came with
	At     time.Time `json:"at"`
	// V0.one-client-per-device: Was is what a blocked node was here ("approved",
	// or "new" when never approved; "" from an older build); RosterAt is the
	// time of the roster's last statement on this client that was applied.
	Was      string    `json:"was,omitempty"`
	RosterAt time.Time `json:"rosterAt,omitzero"`
}

// Audit is one line of the trail: what changed, and who changed it.
type Audit struct {
	At     time.Time `json:"at"`
	Event  string    `json:"event"`
	By     string    `json:"by"`
	Detail string    `json:"detail,omitempty"`
}

func (s *Store) openState() error {
	s.nodes = map[string]*NodeRec{}
	s.readOnly = map[string]bool{}
	for _, c := range []struct {
		key string
		dst any
	}{{kvNodes, &s.nodes}, {kvAudit, &s.audit}, {kvReadOnly, &s.readOnly}} {
		raw, err := s.kv.GetKV(c.key)
		if err != nil {
			return err
		}
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), c.dst); err != nil {
				return fmt.Errorf("%s: %w", c.key, err)
			}
		}
	}
	if s.readOnly == nil {
		s.readOnly = map[string]bool{}
	}
	if raw, _ := s.kv.GetKV(kvModes); raw != "" {
		s.kv.SetKV(kvModes, "") // the modes of an older build (observe or enforce) mean nothing now
	}
	return nil
}

func (s *Store) saveJSON(key string, v any) {
	b, _ := json.Marshal(v)
	s.kv.SetKV(key, string(b))
}

func (s *Store) auditLocked(event, by, detail string) {
	s.audit = append(s.audit, Audit{At: s.now(), Event: event, By: by, Detail: detail})
	if len(s.audit) > auditKeep {
		s.audit = s.audit[len(s.audit)-auditKeep:]
	}
	s.saveJSON(kvAudit, s.audit)
}

// Audit is the trail, newest last.
func (s *Store) Audit() []Audit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Audit{}, s.audit...) // never nil: the front gets [], not null
}

// NodeState is "approved", "blocked" or "" for a node the owner never decided.
func (s *Store) NodeState(node string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.nodes[node]; n != nil {
		return n.State
	}
	return ""
}

// ApproveNode records a tailnet node as the owner's device. A blocked node
// stays blocked: only Allow lifts it.
func (s *Store) ApproveNode(node, name, device string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approveNodeLocked(node, name, device)
}

func (s *Store) approveNodeLocked(node, name, device string) {
	if node == "" {
		return
	}
	if n := s.nodes[node]; n != nil && n.State == "blocked" {
		return
	}
	if n := s.nodes[node]; n != nil && n.State == "approved" && n.Device == device {
		return
	}
	rec := &NodeRec{State: "approved", Name: name, Device: device, At: s.now()}
	if n := s.nodes[node]; n != nil {
		rec.RosterAt = n.RosterAt
	}
	s.nodes[node] = rec
	s.saveJSON(kvNodes, s.nodes)
}

// Empty: the install has no device at all, pending ones aside (Q4: the first
// tailnet node of a fresh install is let in at once).
func (s *Store) Empty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devices {
		if !d.Pending {
			return false
		}
	}
	return true
}

// Enrolled is what the tailnet door did with a node.
type Enrolled int

const (
	EnrolRefused Enrolled = iota // blocked
	EnrolSession                 // a session, usable at once
	EnrolPending                 // a session that waits for approval
)

// EnrolTailnet decides what the owner's tailnet node gets at serve.sock
// (decision 0030 3.4). node is its stable id, name its MagicDNS name. A
// blocked node gets nothing. An approved one a session in silence. A new one
// a session at once only while the install has no device (Q4), else a pending
// session and a code.
func (s *Store) EnrolTailnet(node, nodeName, agent string) (string, *Device, Enrolled) {
	switch s.NodeState(node) {
	case "blocked":
		return "", nil, EnrolRefused
	case "approved":
		session, d := s.mintNode(agent, node, nodeName)
		return session, d, EnrolSession
	}
	if s.Empty() {
		session, d := s.mintNode(agent, node, nodeName)
		s.ApproveNode(node, nodeName, d.ID)
		return session, d, EnrolSession
	}
	session, d, err := s.pending(Device{How: HowTailnet, Name: agent, Node: node, NodeName: nodeName})
	if err != nil {
		return "", nil, EnrolRefused
	}
	return session, d, EnrolPending
}

// ErrNoModes answers a request to change a way in's mode (fyr auth observe or
// enforce, POST /auth/mode): there are none since V0.observe-gone.
var ErrNoModes = errors.New("observe mode was removed: Fyr always asks for sign-in. To sign in on this machine run `fyr open`; to add another device run `fyr device add`")

// ErrBusy: too many requests a minute, or too many devices waiting.
var ErrBusy = errors.New("too many sign-in requests; wait a minute")

func (s *Store) rateLocked() bool {
	now := s.now()
	keep := s.asked[:0]
	for _, t := range s.asked {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	s.asked = keep
	if len(s.asked) >= maxPerMin {
		return false
	}
	s.asked = append(s.asked, now)
	return true
}

func newCode() string {
	b := make([]byte, 8)
	rand.Read(b)
	for i := range b {
		b[i] = codeAlpha[int(b[i])%len(codeAlpha)] // 256 is a multiple of 32: no bias
	}
	return string(b)
}

// Pending makes a device that waits: it holds a session and a code, can do
// nothing, and ends with the code in 5 minutes. A browser with no session
// shows the code; the owner types it on a signed-in device or to
// `fyr device approve` (how says what the device becomes).
func (s *Store) Pending(how, name, node string) (string, *Device, error) {
	return s.pending(Device{How: how, Name: name, Node: node})
}

func (s *Store) pending(rec Device) (string, *Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.rateLocked() {
		return "", nil, ErrBusy
	}
	waiting := 0
	for _, d := range s.devices {
		if d.Pending {
			waiting++
		}
	}
	if waiting >= maxPending {
		return "", nil, ErrBusy
	}
	session := random(32)
	now := s.now()
	d := &rec
	d.ID, d.Created, d.LastSeen, d.Hash = "dev_"+random(6), now, now, hash(session)
	d.Pending, d.Code, d.CodeUntil = true, newCode(), now.Add(codeTTL)
	s.devices[d.Hash] = d
	s.saveLocked()
	return session, d, nil
}

// ErrCode: the code is unknown, used, or has ended.
var ErrCode = errors.New("that code does not work (it may have ended)")

// ApproveCode lets in the pending device with that code. by is the signed-in
// device that approves ("" for the owner socket). Five wrong tries within five
// minutes end every open code; more than ten attempts a minute are refused.
func (s *Store) ApproveCode(code, by string) (*Device, error) {
	code = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.rateLocked() {
		return nil, ErrBusy
	}
	now := s.now()
	keep := s.wrong[:0]
	for _, t := range s.wrong {
		if now.Sub(t) < wrongWindow {
			keep = append(keep, t)
		}
	}
	s.wrong = keep
	if len(s.wrong) >= maxWrong {
		return nil, ErrCode // the codes are ended
	}
	for _, d := range s.devices {
		if d.Pending && code != "" && d.Code == code && now.Before(d.CodeUntil) {
			return s.approveLocked(d, by)
		}
	}
	s.wrong = append(s.wrong, now)
	if len(s.wrong) >= maxWrong {
		// Every open code ends: a guesser gets no further.
		for h, d := range s.devices {
			if d.Pending {
				delete(s.devices, h)
			}
		}
		s.saveLocked()
		s.auditLocked("codes-ended", by, "five wrong approval tries")
	}
	return nil, ErrCode
}

// ApproveDevice lets in a pending device by its id (the Allow button).
func (s *Store) ApproveDevice(id, by string) (*Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devices {
		if d.ID == id && d.Pending && s.now().Before(d.CodeUntil) {
			return s.approveLocked(d, by)
		}
	}
	return nil, ErrCode
}

func (s *Store) approveLocked(d *Device, by string) (*Device, error) {
	if by != "" {
		// Step-up (0028): widening trust needs a session older than the one
		// approved, or the owner socket.
		var approver *Device
		for _, x := range s.devices {
			if x.ID == by {
				approver = x
			}
		}
		if approver == nil || approver.Pending || !approver.Created.Before(d.Created) {
			return nil, errors.New("only a device that signed in before this one may approve it")
		}
		by = approver.Client() // what it added goes with the client, whichever session approved it
	}
	d.Pending, d.Code, d.CodeUntil = false, "", time.Time{}
	if d.How != HowTailnet {
		d.How = HowCode
	}
	d.By = by
	if d.Node != "" {
		s.approveNodeLocked(d.Node, nameOfNode(d), d.ID)
	}
	s.saveLocked()
	go s.clientsChanged() // s.mu is held here
	by2 := by
	if by2 == "" {
		by2 = "owner.sock"
	} else {
		by2 = "device:" + by2
	}
	s.auditLocked("approve", by2, d.ID+" ("+d.Name+")")
	c := *d
	return &c, nil
}

func nameOfNode(d *Device) string {
	if d.NodeName != "" {
		return d.NodeName
	}
	return d.Name
}

// Deny removes a pending device.
func (s *Store) Deny(id, by string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, d := range s.devices {
		if d.ID == id && d.Pending {
			delete(s.devices, h)
			s.saveLocked()
			s.auditLocked("deny", by, id)
			return true
		}
	}
	return false
}

// OnRevoke sets what hears of the clients a sign-out ended: the front closes
// their streams and drops their push subscriptions, the roster tells every
// install.
func (s *Store) OnRevoke(f func(g Gone)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onGone = append(s.onGone, f)
}

// Signed lists the sessions that are signed in (not waiting).
func (s *Store) Signed() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Device
	for _, d := range s.devices {
		if !d.Pending {
			out = append(out, *d)
		}
	}
	return out
}

// Has reports whether a session is still signed in here.
func (s *Store) Has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devices {
		if d.ID == id {
			return true
		}
	}
	return false
}

// DefaultStepUp is how old a session has to be to widen trust (approve a device,
// add one, pair an install): a session that was just made by a link or a code
// cannot, until it has lived this long, or the owner uses the owner socket
// (decision 0030 3.4, 0028's step-up).
const DefaultStepUp = 5 * time.Minute

// SetStepUp sets the age; zero or less turns the rule off.
func (s *Store) SetStepUp(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stepUp = d
}

// ErrStepUp: the session is too new to change who is trusted.
var ErrStepUp = errors.New("this session is too new to change who is trusted: wait a few minutes, or run the command on the machine that runs Fyr (fyr device …, fyr pair)")

// StepUp checks that a device's session is old enough to widen trust.
func (s *Store) StepUp(deviceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stepUp <= 0 {
		return nil
	}
	for _, d := range s.devices {
		if d.ID == deviceID && !d.Pending && s.now().Sub(d.Created) >= s.stepUp {
			return nil
		}
	}
	return ErrStepUp
}
