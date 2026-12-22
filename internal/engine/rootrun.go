package engine

// V0.root-run (decision 0051 2): a Run as root card approved with a passkey.
// The host asks the root helper (fyr-root, V0.root-helper) for a challenge
// over the card's exact script, folder and time limit, and keeps that
// connection open; the client signs the challenge with the passkey; the press
// carries the answer, and the helper checks it and runs the script it kept.
// Such a press never runs through pkexec and never without root.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/roothelper"
)

// maxRootOpen is how many root requests a host keeps open with its helper
// at once: each holds a root process until it is used or expires.
const maxRootOpen = 4

// rootPending is a request the helper keeps for one card.
type rootPending struct {
	p                          *roothelper.Pending
	thread, on, action, digest string
	until                      time.Time
}

// RootChallenge is what the client signs: the helper's challenge, the
// helper's keys (the client picks its own), and the token its press names.
type RootChallenge struct {
	Token     string               `json:"token"`
	Challenge string               `json:"challenge"` // base64url
	Expires   time.Time            `json:"expires"`
	Keys      []roothelper.KeyInfo `json:"keys"`
}

// ErrNoRootHelper: this host has no root helper; the card keeps pkexec.
var ErrNoRootHelper = errors.New("this host has no root helper (fyr-root): Run as root asks for the password on its screen")

func (e *Engine) rootSocket() string {
	if e.RootSocket != "" {
		return e.RootSocket
	}
	return roothelper.DefaultSocket
}

// RootBegin opens a request with the root helper for the Run as root card
// action on on in thread, as the card shows it (digest). The helper keeps
// the request; the press that carries the passkey's answer runs it.
func (e *Engine) RootBegin(thread, on, action, digest string) (RootChallenge, error) {
	t, ok := e.Thread(thread)
	if !ok {
		return RootChallenge{}, errors.New("no such thread")
	}
	h, err := core.HolderOf(&t, on)
	if err != nil {
		return RootChallenge{}, err
	}
	a := h.Find(action)
	switch {
	case a == nil:
		return RootChallenge{}, fmt.Errorf("no action %s", action)
	case digest == "" || digest != a.Digest:
		return RootChallenge{}, errors.New("The action changed since you saw it; look at it again.")
	case a.Run != core.RunScript || !a.Root:
		return RootChallenge{}, errors.New("a passkey approves only a Run as root card")
	}
	if why := h.Available(*a); why != "" {
		return RootChallenge{}, errors.New(why)
	}
	dir := a.Cwd
	if dir == "" {
		dir = t.Cwd
	}
	limit := a.TimeoutSec
	if limit == 0 {
		limit = int(defaultPressLimit / time.Second)
	}
	e.rootMu.Lock()
	n := len(e.rootOpen)
	e.rootMu.Unlock()
	if n >= maxRootOpen {
		return RootChallenge{}, errors.New("too many root approvals are open on this host: wait two minutes")
	}
	c, err := roothelper.Dial(e.rootSocket())
	if err != nil {
		return RootChallenge{}, ErrNoRootHelper
	}
	p, err := c.Begin(roothelper.Request{Argv: a.Argv, Dir: dir, TimeoutSec: limit})
	if err != nil {
		return RootChallenge{}, err
	}
	b := make([]byte, 16)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	rp := &rootPending{p: p, thread: thread, on: h.On, action: a.ID, digest: digest, until: p.Expires}
	e.rootMu.Lock()
	if e.rootOpen == nil {
		e.rootOpen = map[string]*rootPending{}
	}
	e.rootOpen[tok] = rp
	e.rootMu.Unlock()
	time.AfterFunc(time.Until(p.Expires)+time.Second, func() {
		if e.takeRoot(tok) != nil {
			p.Close()
		}
	})
	return RootChallenge{Token: tok, Challenge: b64url(p.Challenge), Expires: p.Expires, Keys: p.Keys}, nil
}

// takeRoot removes and returns the open request of tok: a token is good for
// one press.
func (e *Engine) takeRoot(tok string) *rootPending {
	e.rootMu.Lock()
	defer e.rootMu.Unlock()
	rp := e.rootOpen[tok]
	delete(e.rootOpen, tok)
	return rp
}

// runRootApproved runs a press approved with a passkey through the helper:
// the output streams into feed; ctx's end (Stop, the time limit) closes the
// connection, which stops the script.
func (e *Engine) runRootApproved(done <-chan struct{}, threadID string, ef core.Effect, feed func(string)) (string, int, error) {
	ap := ef.AsScript().Script.Approval
	rp := e.takeRoot(ap.Token)
	if rp == nil {
		return "The passkey's approval ended (two minutes, or Fyr restarted): press Approve again.", -1, errors.New("root approval expired")
	}
	if ef.Press == nil || rp.thread != threadID || rp.on != ef.Press.On || rp.action != ef.Press.Action.ID || rp.digest != ef.Press.Action.Digest {
		rp.p.Close()
		return "That approval was for another card.", -1, errors.New("root approval for another card")
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-done:
			rp.p.Close()
		case <-stop:
		}
	}()
	var b strings.Builder
	var last time.Time
	exit, err := rp.p.Approve(roothelper.Assertion{ID: ap.Assertion.ID, ClientDataJSON: ap.Assertion.ClientDataJSON,
		AuthenticatorData: ap.Assertion.AuthenticatorData, Signature: ap.Assertion.Signature}, func(s string) {
		b.WriteString(s)
		if feed != nil && time.Since(last) >= time.Second { // the output so far, at most once a second (V0.149 (3))
			last = time.Now()
			feed(b.String())
		}
	})
	out := b.String()
	if feed != nil && out != "" {
		feed(out)
	}
	if err != nil {
		if out != "" {
			out += "\n"
		}
		return out + err.Error(), -1, err
	}
	return out, exit, nil
}

func b64url(b []byte) string { return base64RawURL.EncodeToString(b) }

var base64RawURL = base64.RawURLEncoding

// RootForget takes keys out of this host's root helper and out of the
// offers that wait: a signed-out client's Run as root keys, or one the owner
// removed (0051 3: removing takes less trust than adding,
// and signing a client out does it on every host that can be reached). A key
// the helper does not hold, or a host with no helper, is no error. It
// answers how many it took out.
func (e *Engine) RootForget(ids []string) (int, error) {
	n := 0
	e.forgetOffers(ids)
	defer e.rootInfoStale()
	for _, id := range ids {
		if id == "" {
			continue
		}
		c, err := roothelper.Dial(e.rootSocket())
		if errors.Is(err, roothelper.ErrNoHelper) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		if err := c.Remove(id); err == nil {
			n++
			log.Printf("root: the key %.8s… left the helper", id)
		}
	}
	// "No such key" and a removal that failed read alike above: a key that
	// is still there is an error, so the front tries again.
	c, err := roothelper.Dial(e.rootSocket())
	if errors.Is(err, roothelper.ErrNoHelper) {
		return n, nil
	}
	if err != nil {
		return n, err
	}
	left, err := c.Keys()
	if err != nil {
		return n, err
	}
	for _, k := range left {
		if slices.Contains(ids, k.ID) {
			return n, fmt.Errorf("%s is still in the root helper", k.Name)
		}
	}
	return n, nil
}
