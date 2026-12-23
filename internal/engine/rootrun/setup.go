package rootrun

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
	// infoTTL: each read of the helper starts a root process.
	infoTTL = 2 * time.Second
	// askLimit is how long the password prompt may stand.
	askLimit = 2 * time.Minute
)

// Info is this host's side of Run as root, for a card and for Settings.
type Info struct {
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
	Ask *Ask `json:"ask,omitempty"`
}

// Ask is a password prompt that adds a key.
type Ask struct {
	ID    string `json:"id"` // the key's credential id
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

// The states of an Ask.
const (
	Asking   = "asking"
	Added    = "added"
	NotAdded = "failed"
)

// setupState holds the cached helper state, active password prompt, and offers
// file lock.
type setupState struct {
	mu     sync.Mutex
	at     time.Time
	helper bool
	keys   []roothelper.KeyInfo
	ask    *Ask

	offerMu sync.Mutex // the offers file
}

// ErrOffer: the key is not one this host was offered.
var ErrOffer = errors.New("that key does not wait to be added on this host: set it up again")

// RootInfo reads the helper (at most every 2 s) and the root prompt.
func (r *Root) RootInfo() Info {
	s := &r.setup
	s.mu.Lock()
	if s.at.IsZero() || time.Since(s.at) >= infoTTL {
		s.at, s.helper, s.keys = time.Now(), false, nil
		if c, err := roothelper.Dial(r.rootSocket()); err == nil {
			if ks, err := c.Keys(); err == nil {
				s.helper, s.keys = true, ks
			} else {
				log.Printf("root: the helper answered but listed no keys: %v", err)
			}
		}
	}
	out := Info{Helper: s.helper, Install: rootInstall(), Keys: append([]roothelper.KeyInfo{}, s.keys...)}
	if s.ask != nil {
		a := *s.ask
		out.Ask = &a
	}
	s.mu.Unlock()
	out.Prompt = r.prompt()
	return out
}

func (r *Root) infoStale() {
	r.setup.mu.Lock()
	r.setup.at = time.Time{}
	r.setup.mu.Unlock()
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
func (r *Root) RootOffer(k roothelper.Key) error {
	if err := k.Check(); err != nil {
		return err
	}
	if r.RootOffers == "" {
		return errors.New("this host keeps no root keys to add")
	}
	r.setup.offerMu.Lock()
	defer r.setup.offerMu.Unlock()
	now := time.Now()
	have, err := roothelper.ReadOffers(r.RootOffers, now)
	if err != nil { // a broken file is not worth keeping: an offer can be made again
		log.Printf("root: offers: %v", err)
		have = nil
	}
	return roothelper.WriteOffers(r.RootOffers, append(dropOffers(have, []string{k.ID}), roothelper.Offer{Key: k, At: now.UTC()}))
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

// forgetOffers drops offers by key id.
func (r *Root) forgetOffers(ids []string) {
	if r.RootOffers == "" {
		return
	}
	r.setup.offerMu.Lock()
	defer r.setup.offerMu.Unlock()
	have, err := roothelper.ReadOffers(r.RootOffers, time.Now())
	if err != nil || len(have) == 0 {
		return
	}
	if keep := dropOffers(have, ids); len(keep) != len(have) {
		if err := roothelper.WriteOffers(r.RootOffers, keep); err != nil {
			log.Printf("root: offers: %v", err)
		}
	}
}

// RootAskAdd shows the password prompt on this host's screen that adds the
// offered key id, and returns at once; RootInfo says how it went. One prompt
// at a time.
func (r *Root) RootAskAdd(id string) error {
	if why := r.prompt(); why != "" {
		return fmt.Errorf("no password prompt can show on this host: %s", why)
	}
	bin := roothelper.Bin()
	if r.RootBin != "" {
		bin = r.RootBin
	}
	if bin == "" {
		return ErrNoHelper
	}
	r.setup.offerMu.Lock()
	offers, err := roothelper.ReadOffers(r.RootOffers, time.Now())
	r.setup.offerMu.Unlock()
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
		return ErrOffer
	}
	s := &r.setup
	s.mu.Lock()
	if s.ask != nil && s.ask.State == Asking {
		same := s.ask.ID == id
		s.mu.Unlock()
		if same {
			return nil
		}
		return errors.New("this host is already asking for the password for another key")
	}
	s.ask = &Ask{ID: id, State: Asking}
	s.mu.Unlock()
	go func() {
		err := r.addKey(bin, *k)
		a := &Ask{ID: id, State: Added}
		if err != nil {
			a.State, a.Error = NotAdded, err.Error()
			log.Printf("root: %s was not added: %v", k.Name, err)
		} else {
			log.Printf("root: %s was added with the password on this host's screen", k.Name)
			r.forgetOffers([]string{id})
		}
		s.mu.Lock()
		s.ask, s.at = a, time.Time{}
		s.mu.Unlock()
	}()
	return nil
}

// addKey runs fyr-root key add through pkexec with the key on stdin. The
// fingerprint is an argument, so polkit's dialog shows it and fyr-root
// refuses any other key; a helper from before that takes no argument.
func (r *Root) addKey(bin string, k roothelper.Key) error {
	raw, err := json.Marshal(k)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), askLimit)
	defer cancel()
	add := []string{bin, "key", "add"}
	if v, err := exec.CommandContext(ctx, bin, "--version").Output(); err == nil && strings.Contains(string(v), roothelper.ChecksFingerprint) {
		add = append(add, roothelper.AddArg(roothelper.Fingerprint(k.PublicKey)))
	}
	pkexec := r.RootPkexec
	if pkexec == "" {
		pkexec = "pkexec"
	}
	argv := append([]string{pkexec}, add...)
	wrap := ReadScope().Wrap
	if r.RootWrap != nil {
		wrap = r.RootWrap()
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
