package front

// V0.root-key (decision 0051 3, slice 2): a signed-in client makes a passkey
// for Run as root, and the owner adds it at the machine with root's own
// proof (fyr root key add). The front keeps the key's public half and
// shows whether this machine's helper (fyr-root, V0.root-helper) has it.
// No route here adds a key to the helper: there is no way to.

import (
	"context"
	"crypto/sha256"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/webauthn"
)

// RootState is what Settings → Sign-in and fyr root key add read: whether
// this machine has the helper, and the Run as root keys clients made, each
// with whether the helper has it.
type RootState struct {
	// Helper: fyr-root answers on this machine's socket.
	Helper bool          `json:"helper"`
	Keys   []RootKeyView `json:"keys"`
}

// RootKeyView is a client's Run as root key as the owner reads it.
type RootKeyView struct {
	session.RootKey
	Fingerprint string `json:"fingerprint"`
	// Added: the helper on this machine has the key.
	Added bool `json:"added,omitempty"`
}

// rootHelperView caches what the helper said, so Settings' 5-second poll
// opens a root process at most every 10 s.
type rootHelperView struct {
	mu   sync.Mutex
	at   time.Time
	ok   bool
	keys map[string]bool
}

const rootHelperTTL = 10 * time.Second

func (f *Front) rootSocket() string {
	if f.opt.RootSocket != "" {
		return f.opt.RootSocket
	}
	return roothelper.DefaultSocket
}

// rootHelper reads the helper's keys; fresh skips the cache.
func (f *Front) rootHelper(fresh bool) (bool, map[string]bool) {
	v := &f.rootView
	v.mu.Lock()
	defer v.mu.Unlock()
	if !fresh && time.Since(v.at) < rootHelperTTL {
		return v.ok, v.keys
	}
	v.at, v.ok, v.keys = time.Now(), false, nil
	c, err := roothelper.Dial(f.rootSocket())
	if err != nil {
		return false, nil
	}
	ks, err := c.Keys()
	if err != nil {
		log.Printf("root: the helper answered but listed no keys: %v", err)
		return true, nil
	}
	v.ok, v.keys = true, map[string]bool{}
	for _, k := range ks {
		v.keys[k.ID] = true
	}
	return v.ok, v.keys
}

// rootState is the Run as root keys of client ("" for every client's).
func (f *Front) rootState(client string, fresh bool) RootState {
	ok, have := f.rootHelper(fresh)
	out := RootState{Helper: ok, Keys: []RootKeyView{}}
	for _, k := range f.opt.Auth.RootKeys(client) {
		out.Keys = append(out.Keys, RootKeyView{RootKey: k, Fingerprint: roothelper.Fingerprint(k.Key), Added: have[k.ID]})
	}
	return out
}

// rootKeyAPI is this client's own ceremony: it makes a key, or forgets one
// it made. Both change only the client's own record (class view): the key
// approves nothing until the owner adds it at the machine.
func (f *Front) rootKeyAPI(mux muxer, need func(http.ResponseWriter, *http.Request) (principal.Principal, bool)) {
	st := f.opt.Auth
	refuse := func(w http.ResponseWriter, code int, err error) {
		api.WriteJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
	}
	mux.HandleFunc("POST /api/front/root/key/challenge", func(w http.ResponseWriter, r *http.Request) {
		p, ok := need(w, r)
		if !ok {
			return
		}
		drain(r)
		if !hasDevice(w, r) {
			return
		}
		d := DeviceOf(r)
		rp := rpIDOf(r)
		// Its own user id: a separate credential from the client's unlock.
		user := sha256.Sum256([]byte("fyr-root:" + p.ID))
		name := "Fyr Run as root · " + d.Name
		var exclude []map[string]any
		for _, k := range st.RootKeys(p.ID) {
			if k.RPID == rp {
				exclude = append(exclude, map[string]any{"type": "public-key", "id": k.ID})
			}
		}
		var params []map[string]any
		for _, a := range webauthn.Algs {
			params = append(params, map[string]any{"type": "public-key", "alg": a})
		}
		api.WriteJSON(w, 200, map[string]any{"ok": true, "publicKey": map[string]any{
			"challenge":          b64(st.Challenge(d.Hash, session.PurposeRootKey)),
			"rp":                 map[string]any{"id": rp, "name": "Fyr"},
			"user":               map[string]any{"id": b64(user[:16]), "name": name, "displayName": name},
			"pubKeyCredParams":   params,
			"excludeCredentials": exclude,
			"authenticatorSelection": map[string]any{
				"authenticatorAttachment": "platform", "userVerification": "required", "residentKey": "preferred",
			},
			"attestation": "none",
			"timeout":     60000,
		}})
	})
	mux.HandleFunc("POST /api/front/root/key", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := need(w, r); !ok {
			return
		}
		var c session.Credential
		if !api.DecodeBody(w, r, &c, 64<<10) || !hasDevice(w, r) {
			return
		}
		k, err := st.MakeRootKey(DeviceOf(r), originOf(r), rpIDOf(r), c)
		if err != nil {
			code := http.StatusForbidden
			if errors.Is(err, webauthn.ErrVerify) {
				code = http.StatusBadRequest
			}
			refuse(w, code, err)
			return
		}
		log.Printf("root: %s made a Run as root key for %s; it approves nothing until the owner adds it at the machine", DeviceOf(r).Name, k.RPID)
		api.WriteJSON(w, 200, map[string]any{"ok": true, "key": RootKeyView{RootKey: k, Fingerprint: roothelper.Fingerprint(k.Key)}})
	})
	mux.HandleFunc("POST /api/front/root/key/forget", func(w http.ResponseWriter, r *http.Request) {
		p, ok := need(w, r)
		if !ok {
			return
		}
		var b struct{ ID string }
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		for _, k := range st.RootKeys(p.ID) {
			if k.ID == b.ID {
				f.forgetRootKey(k, "device:"+p.ID)
				api.WriteJSON(w, 200, map[string]any{"ok": true})
				return
			}
		}
		refuse(w, http.StatusNotFound, errors.New("this device made no such key"))
	})
}

// forgetRootKey drops a root key here and takes it out of this machine's
// helper: removing takes less trust than adding (0051 3), so the owner's
// user may.
func (f *Front) forgetRootKey(k session.RootKey, by string) {
	f.opt.Auth.ForgetRootKey(k.ID, by)
	if c, err := roothelper.Dial(f.rootSocket()); err == nil {
		if err := c.Remove(k.ID); err == nil {
			log.Printf("root: %s took %s out of the helper", by, k.Name)
		}
	}
	f.rootView.mu.Lock()
	f.rootView.at = time.Time{}
	f.rootView.mu.Unlock()
}

// forgetRootKeysEverywhere takes a signed-out client's Run as root keys out
// of this machine's helper and out of the helper of every host this front
// follows that answers now (0051 3: signing the client out does it on every
// host that can be reached). A host that is away keeps the key until the
// owner removes it there with fyr root key remove.
func (f *Front) forgetRootKeysEverywhere(ids []string) {
	for _, id := range ids {
		if c, err := roothelper.Dial(f.rootSocket()); err == nil {
			_ = c.Remove(id)
		}
	}
	f.rootView.mu.Lock()
	f.rootView.at = time.Time{}
	f.rootView.mu.Unlock()
	var wg sync.WaitGroup
	for _, l := range f.all() {
		wg.Add(1)
		go func(l *link) {
			defer wg.Done()
			var out struct {
				Removed int    `json:"removed"`
				Error   string `json:"error"`
			}
			code, err := f.postHostJSON(context.Background(), l, principal.Principal{}, "", "/api/root/forget", map[string]any{"ids": ids}, 10*time.Second, &out)
			switch {
			case err != nil:
				log.Printf("root: %s did not answer; a signed-out device's Run as root keys stay in its helper: %v", l.name(), err)
			case code != 200:
				log.Printf("root: %s kept a signed-out device's Run as root keys (%d): %s", l.name(), code, out.Error)
			case out.Removed > 0:
				log.Printf("root: %s took %d of a signed-out device's Run as root keys out of its helper", l.name(), out.Removed)
			}
		}(l)
	}
	wg.Wait()
}
