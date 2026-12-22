package engine

// V0.root-any-host (decision 0051 3): what this host can do for a Run as root
// press, and adding a client's key to its root helper. A front sends the key
// a phone made as an offer; the owner's press then asks for their password on
// this host's own screen (pkexec fyr-root key add), or they run fyr root key
// add in a terminal here. Only that password adds the key: fyrd cannot.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/proc"
	"github.com/meros/fyr/internal/roothelper"
)

const (
	// rootInfoTTL: each read of the helper starts a root process.
	rootInfoTTL = 2 * time.Second
	// rootAskLimit is how long the password prompt may stand.
	rootAskLimit = 2 * time.Minute
)

// RootInfo is this host's side of Run as root, for a card and for Settings.
type RootInfo struct {
	// Helper: fyr-root answers here, so a passkey can approve a script.
	Helper bool `json:"helper"`
	// Install is how the helper is installed here: "nixos", "script", or ""
	// where there is none (macOS).
	Install string `json:"install,omitempty"`
	// Prompt is why no password prompt can show on this host's screen, or "".
	Prompt string `json:"prompt,omitempty"`
	// Keys may approve Run as root here.
	Keys []roothelper.KeyInfo `json:"keys"`
	// Ask is the last password prompt that asked to add a key.
	Ask *RootAsk `json:"ask,omitempty"`
}

// RootAsk is a password prompt that adds a key.
type RootAsk struct {
	ID    string `json:"id"` // the key's credential id
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

// The states of a RootAsk.
const (
	RootAsking   = "asking"
	RootAdded    = "added"
	RootNotAdded = "failed"
)

// rootSetup is the engine's state of the above.
type rootSetup struct {
	mu     sync.Mutex
	at     time.Time
	helper bool
	keys   []roothelper.KeyInfo
	ask    *RootAsk

	offerMu sync.Mutex // the offers file
}

// ErrRootOffer: the key is not one this host was offered.
var ErrRootOffer = errors.New("that key does not wait to be added on this host: set it up again")

// RootInfo reads the helper (at most every 2 s) and the root prompt.
func (e *Engine) RootInfo() RootInfo {
	s := &e.rootSet
	s.mu.Lock()
	if s.at.IsZero() || time.Since(s.at) >= rootInfoTTL {
		s.at, s.helper, s.keys = time.Now(), false, nil
		if c, err := roothelper.Dial(e.rootSocket()); err == nil {
			if ks, err := c.Keys(); err == nil {
				s.helper, s.keys = true, ks
			} else {
				log.Printf("root: the helper answered but listed no keys: %v", err)
			}
		}
	}
	out := RootInfo{Helper: s.helper, Install: rootInstall(), Keys: append([]roothelper.KeyInfo{}, s.keys...)}
	if s.ask != nil {
		a := *s.ask
		out.Ask = &a
	}
	s.mu.Unlock()
	out.Prompt = e.rootPrompt()
	return out
}

func (e *Engine) rootInfoStale() {
	e.rootSet.mu.Lock()
	e.rootSet.at = time.Time{}
	e.rootSet.mu.Unlock()
}

func rootInstall() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	if _, err := os.Stat("/etc/NIXOS"); err == nil {
		return "nixos"
	}
	return "script"
}

// RootOffer keeps a client's key until the owner adds it here. It approves
// nothing. The same key again starts its 24 hours anew.
func (e *Engine) RootOffer(k roothelper.Key) error {
	if err := k.Check(); err != nil {
		return err
	}
	if e.RootOffers == "" {
		return errors.New("this host keeps no root keys to add")
	}
	e.rootSet.offerMu.Lock()
	defer e.rootSet.offerMu.Unlock()
	now := time.Now()
	have, err := roothelper.ReadOffers(e.RootOffers, now)
	if err != nil { // a broken file is not worth keeping: an offer can be made again
		log.Printf("root: offers: %v", err)
		have = nil
	}
	return roothelper.WriteOffers(e.RootOffers, append(dropOffers(have, []string{k.ID}), roothelper.Offer{Key: k, At: now.UTC()}))
}

func dropOffers(l []roothelper.Offer, ids []string) []roothelper.Offer {
	out := []roothelper.Offer{}
next:
	for _, o := range l {
		for _, id := range ids {
			if o.Key.ID == id {
				continue next
			}
		}
		out = append(out, o)
	}
	return out
}

// forgetOffers drops offers by key id; it answers how many.
func (e *Engine) forgetOffers(ids []string) {
	if e.RootOffers == "" {
		return
	}
	e.rootSet.offerMu.Lock()
	defer e.rootSet.offerMu.Unlock()
	have, err := roothelper.ReadOffers(e.RootOffers, time.Now())
	if err != nil || len(have) == 0 {
		return
	}
	if keep := dropOffers(have, ids); len(keep) != len(have) {
		if err := roothelper.WriteOffers(e.RootOffers, keep); err != nil {
			log.Printf("root: offers: %v", err)
		}
	}
}

// RootAskAdd shows the password prompt on this host's screen that adds the
// offered key id, and returns at once; RootInfo says how it went. One prompt
// at a time.
func (e *Engine) RootAskAdd(id string) error {
	if why := e.rootPrompt(); why != "" {
		return fmt.Errorf("no password prompt can show on this host: %s", why)
	}
	bin := roothelper.Bin()
	if e.RootBin != "" {
		bin = e.RootBin
	}
	if bin == "" {
		return ErrNoRootHelper
	}
	e.rootSet.offerMu.Lock()
	offers, err := roothelper.ReadOffers(e.RootOffers, time.Now())
	e.rootSet.offerMu.Unlock()
	if err != nil {
		return err
	}
	var k *roothelper.Key
	for i := range offers {
		if offers[i].Key.ID == id {
			k = &offers[i].Key
		}
	}
	if k == nil {
		return ErrRootOffer
	}
	s := &e.rootSet
	s.mu.Lock()
	if s.ask != nil && s.ask.State == RootAsking {
		same := s.ask.ID == id
		s.mu.Unlock()
		if same {
			return nil
		}
		return errors.New("this host is already asking for the password for another key")
	}
	s.ask = &RootAsk{ID: id, State: RootAsking}
	s.mu.Unlock()
	go func() {
		err := e.addRootKey(bin, *k)
		a := &RootAsk{ID: id, State: RootAdded}
		if err != nil {
			a.State, a.Error = RootNotAdded, err.Error()
			log.Printf("root: %s was not added: %v", k.Name, err)
		} else {
			log.Printf("root: %s was added with the password on this host's screen", k.Name)
			e.forgetOffers([]string{id})
		}
		s.mu.Lock()
		s.ask, s.at = a, time.Time{}
		s.mu.Unlock()
	}()
	return nil
}

// addRootKey runs fyr-root key add through pkexec with the key on stdin. The
// fingerprint is an argument, so polkit's dialog shows it and fyr-root
// refuses any other key; a helper from before that takes no argument.
func (e *Engine) addRootKey(bin string, k roothelper.Key) error {
	raw, err := json.Marshal(k)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rootAskLimit)
	defer cancel()
	add := []string{bin, "key", "add"}
	if v, err := exec.CommandContext(ctx, bin, "--version").Output(); err == nil && strings.Contains(string(v), roothelper.ChecksFingerprint) {
		add = append(add, roothelper.AddArg(roothelper.Fingerprint(k.PublicKey)))
	}
	pkexec := e.RootPkexec
	if pkexec == "" {
		pkexec = "pkexec"
	}
	argv := append([]string{pkexec}, add...)
	wrap := readRootScope().Wrap
	if e.RootWrap != nil {
		wrap = e.RootWrap()
	}
	if len(wrap) > 0 { // V0.root-user-scope
		env, err := exec.LookPath("env")
		if err != nil {
			env = "/usr/bin/env"
		}
		argv = append(append([]string{env}, wrap...), argv...)
	}
	cmd := proc.Command(ctx, argv[0], argv[1:]...)
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return errors.New("nobody typed the password within two minutes")
	case errors.As(err, &ee) && ee.ExitCode() == 126:
		return errors.New("the password prompt was closed")
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		lines := strings.Split(s, "\n")
		return errors.New(lines[len(lines)-1])
	}
	return err
}
