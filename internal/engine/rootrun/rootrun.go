// Package rootrun owns a host's Run as root state: passkey approvals against the
// root helper (fyr-root), client key offers and pkexec enrollment, systemd user
// scope wrapping, and polkit agent detection.
//
// All state and locks live inside Root, completely independent of Engine.mu.
// The engine embeds *Root and passes only its Thread lookup for RootBegin.
package rootrun

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/keptrun"
	"github.com/meros/fyr/internal/roothelper"
)

// maxRootOpen is how many root requests a host keeps open with its helper
// at once: each holds a root process until it is used or expires.
const maxRootOpen = 4

// pending is a request the helper keeps for one card.
type pending struct {
	p                          *roothelper.Pending
	thread, on, action, digest string
	until                      time.Time
}

// Challenge is what the client signs: the helper's challenge, the
// helper's keys (the client picks its own), and the token its press names.
type Challenge struct {
	Token     string               `json:"token"`
	Challenge string               `json:"challenge"` // base64url
	Expires   time.Time            `json:"expires"`
	Keys      []roothelper.KeyInfo `json:"keys"`
}

// ErrNoHelper: this host has no root helper; the card keeps pkexec.
var ErrNoHelper = errors.New("this host has no root helper (fyr-root): Run as root asks for the password on its screen")

// Root holds this host's Run as root configuration, open helper challenges,
// key setup state, and cached polkit prompt check. None of its locks nest with
// Engine.mu; RootPromptShown reads an atomic pointer lock-free.
type Root struct {
	thread       func(id string) (core.Thread, bool)
	defaultLimit time.Duration

	// RootPrompt is why a root run request cannot ask for a password here,
	// or ""; nil reads this host's processes.
	RootPrompt func() string
	// RootWrap is what starts pkexec in the owner's user scope, or nil;
	// nil reads this host (ReadScope).
	RootWrap func() []string
	// RootSocket is the root helper's socket; empty is
	// roothelper.DefaultSocket.
	RootSocket string
	// RootOffers is the file of the keys that wait to be added to the
	// helper; RootBin and RootPkexec replace fyr-root and
	// pkexec in tests.
	RootOffers string
	RootBin    string
	RootPkexec string

	setup setupState

	mu   sync.Mutex
	open map[string]*pending

	promptMu  sync.Mutex
	promptWhy string
	promptAt  time.Time
	// shown is the last prompt read, what a
	// thread's DTO shows: build runs under Engine.mu and reads only this.
	shown atomic.Pointer[string]
}

// New creates a Root state owner using thread to look up thread records for
// RootBegin and defaultLimit as the default script timeout when an action names
// none.
func New(thread func(id string) (core.Thread, bool), defaultLimit time.Duration) *Root {
	return &Root{thread: thread, defaultLimit: defaultLimit}
}

func (r *Root) rootSocket() string {
	if r.RootSocket != "" {
		return r.RootSocket
	}
	return roothelper.DefaultSocket
}

// RootBegin opens a request with the root helper for the Run as root card
// action on on in thread, as the card shows it (digest). The helper keeps
// the request; the press that carries the passkey's answer runs it.
func (r *Root) RootBegin(thread, on, action, digest string) (Challenge, error) {
	if r.thread == nil {
		return Challenge{}, errors.New("no such thread")
	}
	t, ok := r.thread(thread)
	if !ok {
		return Challenge{}, errors.New("no such thread")
	}
	h, err := core.HolderOf(&t, on)
	if err != nil {
		return Challenge{}, err
	}
	a := h.Find(action)
	switch {
	case a == nil:
		return Challenge{}, fmt.Errorf("no action %s", action)
	case digest == "" || digest != a.Digest:
		return Challenge{}, errors.New("The action changed since you saw it; look at it again.")
	case a.Run != core.RunScript || !a.Root:
		return Challenge{}, errors.New("a passkey approves only a Run as root card")
	}
	if why := h.Available(*a); why != "" {
		return Challenge{}, errors.New(why)
	}
	dir := a.Cwd
	if dir == "" {
		dir = t.Cwd
	}
	limit := a.TimeoutSec
	if limit == 0 {
		d := r.defaultLimit
		if d == 0 {
			d = 10 * time.Minute
		}
		limit = int(d / time.Second)
	}
	r.mu.Lock()
	n := len(r.open)
	r.mu.Unlock()
	if n >= maxRootOpen {
		return Challenge{}, errors.New("too many root approvals are open on this host: wait two minutes")
	}
	c, err := roothelper.Dial(r.rootSocket())
	if err != nil {
		return Challenge{}, ErrNoHelper
	}
	p, err := c.Begin(roothelper.Request{Argv: a.Argv, Dir: dir, TimeoutSec: limit})
	if err != nil {
		return Challenge{}, err
	}
	b := make([]byte, 16)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	rp := &pending{p: p, thread: thread, on: h.On, action: a.ID, digest: digest, until: p.Expires}
	r.mu.Lock()
	if r.open == nil {
		r.open = map[string]*pending{}
	}
	r.open[tok] = rp
	r.mu.Unlock()
	time.AfterFunc(time.Until(p.Expires)+time.Second, func() {
		if r.take(tok) != nil {
			p.Close()
		}
	})
	return Challenge{Token: tok, Challenge: b64url(p.Challenge), Expires: p.Expires, Keys: p.Keys}, nil
}

// take removes and returns the open request of tok: a token is good for
// one press.
func (r *Root) take(tok string) *pending {
	r.mu.Lock()
	defer r.mu.Unlock()
	rp := r.open[tok]
	delete(r.open, tok)
	return rp
}

// RunRootApproved runs a press approved with a passkey through the helper:
// the output streams into feed; done's close (Stop, the time limit) closes
// the connection, which stops the script.
func (r *Root) RunRootApproved(done <-chan struct{}, threadID string, ef core.Effect, feed func(string)) (string, int, error) {
	rp, why, err := r.approved(threadID, ef)
	if err != nil {
		return why, -1, err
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
	exit, err := rp.p.Approve(assertionOf(ef), func(s string) {
		b.WriteString(s)
		if feed != nil && time.Since(last) >= time.Second { // the output so far, at most once a second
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

// approved takes the open request that ef's passkey approval names, or says
// why there is none for it.
func (r *Root) approved(threadID string, ef core.Effect) (*pending, string, error) {
	rp := r.take(ef.AsScript().Script.Approval.Token)
	if rp == nil {
		return nil, "The passkey's approval ended (two minutes, or Fyr restarted): press Approve again.", errors.New("root approval expired")
	}
	if ef.Press == nil || rp.thread != threadID || rp.on != ef.Press.On || rp.action != ef.Press.Action.ID || rp.digest != ef.Press.Action.Digest {
		rp.p.Close()
		return nil, "That approval was for another card.", errors.New("root approval for another card")
	}
	return rp, "", nil
}

func assertionOf(ef core.Effect) roothelper.Assertion {
	a := ef.AsScript().Script.Approval.Assertion
	return roothelper.Assertion{ID: a.ID, ClientDataJSON: a.ClientDataJSON, AuthenticatorData: a.AuthenticatorData, Signature: a.Signature}
}

// RootRelayed is RunRootApproved for a command that outlives fyrd: relay, a
// command line that ends in roothelper.Relay, gets the connection as its
// descriptor 4 and the passkey's answer on its stdin. The script lives as long
// as that connection, so it lives with the relay and not with fyrd. The text
// says why there is no command.
func (r *Root) RootRelayed(threadID string, ef core.Effect, relay []string) (keptrun.Cmd, string, error) {
	rp, why, err := r.approved(threadID, ef)
	if err != nil {
		return keptrun.Cmd{}, why, err
	}
	defer rp.p.Close() // the relay has its own copy
	f, err := rp.p.File()
	if err != nil {
		return keptrun.Cmd{}, err.Error(), err
	}
	a, err := json.Marshal(assertionOf(ef))
	if err != nil {
		f.Close()
		return keptrun.Cmd{}, err.Error(), err
	}
	return keptrun.Cmd{Stdin: bytes.NewReader(a), Files: []*os.File{f}, Argv: func(keeper []string) []string {
		var out []string
		if env, wrap := r.wrapNow(); len(wrap) > 0 { // out of fyrd's unit, whose restart would end it
			out = append([]string{env}, wrap...)
		}
		return append(append(out, keeper...), relay...)
	}}, "", nil
}

func b64url(b []byte) string { return base64RawURL.EncodeToString(b) }

var base64RawURL = base64.RawURLEncoding

// RootForget takes keys out of this host's root helper and out of the
// offers that wait: a signed-out client's Run as root keys, or one the owner
// removed (0051 3: removing takes less trust than adding,
// and signing a client out does it on every host that can be reached). A key
// the helper does not hold, or a host with no helper, is no error. It
// answers how many it took out.
func (r *Root) RootForget(ids []string) (int, error) {
	n := 0
	r.forgetOffers(ids)
	defer r.infoStale()
	for _, id := range ids {
		if id == "" {
			continue
		}
		c, err := roothelper.Dial(r.rootSocket())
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
	c, err := roothelper.Dial(r.rootSocket())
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
