package front

// V0.root-key (decision 0051 3, slice 2): a signed-in client makes a passkey
// for Run as root, and the owner adds it at the machine with root's own
// proof (fyr root key add). The front keeps the key's public half and
// shows whether this machine's helper (fyr-root, V0.root-helper) has it.
// No route here adds a key to the helper: there is no way to.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/meros/fyr/internal/access"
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
func (f *Front) rootKeyAPI(mux *access.Mux, need browserGuard) {
	st := f.opt.Auth
	refuse := func(w http.ResponseWriter, code int, err error) { api.Fail(w, code, err.Error()) }
	mux.HandleFunc("POST /api/front/root/key/challenge", access.View, func(w http.ResponseWriter, r *http.Request) {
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
	mux.HandleFunc("POST /api/front/root/key", access.View, func(w http.ResponseWriter, r *http.Request) {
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
	mux.HandleFunc("POST /api/front/root/key/forget", access.View, func(w http.ResponseWriter, r *http.Request) {
		p, ok := need(w, r)
		if !ok {
			return
		}
		var b struct{ ID string }
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		k, ok := f.ownRootKey(p.ID, b.ID)
		if !ok {
			refuse(w, http.StatusNotFound, errors.New("this device made no such key"))
			return
		}
		st.ForgetRootKey(k.ID, "device:"+p.ID)
		// Out of every host's helper, not this machine's alone: later is the
		// hosts that are away, which lose it when they are back.
		later := f.forgetRootKeysEverywhere([]string{k.ID})
		api.WriteJSON(w, 200, map[string]any{"ok": true, "later": later})
	})
	// V0.root-any-host: this client's key goes to the host that should take
	// it. The front sends its own record of the key, never one from the page.
	send := func(ask bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			p, ok := need(w, r)
			if !ok {
				return
			}
			var b struct{ ID, Host string }
			if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
				return
			}
			k, ok := f.ownRootKey(p.ID, b.ID)
			if !ok {
				refuse(w, http.StatusNotFound, errors.New("this device made no such key"))
				return
			}
			l := f.byID(b.Host)
			if l == nil {
				refuse(w, http.StatusNotFound, errors.New("Fyr does not follow that host"))
				return
			}
			key := roothelper.Key{ID: k.ID, Name: k.Name, PublicKey: k.Key, RPID: k.RPID, Origins: []string{k.Origin}, Synced: k.Synced}
			steps := []struct {
				path string
				body any
			}{{"/api/root/offer", map[string]any{"key": key}}}
			if ask {
				steps = append(steps, struct {
					path string
					body any
				}{"/api/root/ask", map[string]any{"id": k.ID}})
			}
			for _, s := range steps {
				var out struct {
					Error string `json:"error"`
				}
				code, err := f.postHostJSON(r.Context(), l, p, originOf(r), s.path, s.body, hostCallTimeout, &out)
				switch {
				case err != nil:
					refuse(w, http.StatusBadGateway, errors.New(l.name()+" does not answer"))
					return
				case code == http.StatusNotFound:
					refuse(w, http.StatusBadGateway, errors.New(l.name()+" runs an older Fyr: update it first"))
					return
				case code != 200:
					refuse(w, code, errors.New(nameOr(out.Error, "the host refused the key")))
					return
				}
			}
			if ask {
				log.Printf("root: %s asked %s for the password to add %s", DeviceOf(r).Name, l.name(), k.Name)
			}
			api.WriteJSON(w, 200, map[string]any{"ok": true, "fingerprint": roothelper.Fingerprint(k.Key)})
		}
	}
	// offer sends this client's own key to a host, where it waits; ask also
	// shows the password prompt on that host's screen, so it is a write.
	mux.HandleFunc("POST /api/front/root/key/offer", access.View, send(false))
	mux.HandleFunc("POST /api/front/root/key/ask", access.Write, send(true))
}

// ownRootKey is client's key id.
func (f *Front) ownRootKey(client, id string) (session.RootKey, bool) {
	for _, k := range f.opt.Auth.RootKeys(client) {
		if k.ID == id {
			return k, true
		}
	}
	return session.RootKey{}, false
}

// rootRemovalsKey keeps the keys that hosts still have to drop, by host id
// (V0.root-any-host): a host that is away when a key is removed would
// otherwise let a lost phone run as root there once it is back.
const rootRemovalsKey = "front.rootRemovals"

const rootRemovalTick = 30 * time.Second

func (f *Front) rootRemovals() map[string][]string {
	m := map[string][]string{}
	if f.opt.Store == nil {
		return m
	}
	raw, err := f.opt.Store.GetKV(rootRemovalsKey)
	if err != nil {
		log.Printf("root: removals: %v", err)
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			log.Printf("root: removals: %v", err)
		}
	}
	return m
}

// editRootRemovals changes the kept removals of one host.
func (f *Front) editRootRemovals(host string, ids []string, owed bool) {
	if f.opt.Store == nil || host == "" {
		return
	}
	f.rootRemMu.Lock()
	defer f.rootRemMu.Unlock()
	m := f.rootRemovals()
	was := len(m[host])
	keep := slices.DeleteFunc(m[host], func(id string) bool { return slices.Contains(ids, id) })
	if owed {
		keep = append(keep, ids...)
	} else if len(keep) == was {
		return
	}
	if m[host] = keep; len(keep) == 0 {
		delete(m, host)
	}
	b, _ := json.Marshal(m)
	if err := f.opt.Store.SetKV(rootRemovalsKey, string(b)); err != nil {
		log.Printf("root: removals: %v", err)
	}
}

// retryRootRemovals sends each host that is online the removals it owes.
func (f *Front) retryRootRemovals() {
	f.rootRemMu.Lock()
	m := f.rootRemovals()
	f.rootRemMu.Unlock()
	for host, ids := range m {
		l := f.byID(host)
		if l == nil {
			continue // it may be paired again
		}
		f.mu.Lock()
		online := l.online
		f.mu.Unlock()
		if online && f.dropRootKeys(l, ids) {
			f.editRootRemovals(host, ids, false)
		}
	}
}

// watchRootRemovals retries until ctx ends.
func (f *Front) watchRootRemovals(ctx context.Context) {
	t := time.NewTicker(rootRemovalTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f.retryRootRemovals()
		}
	}
}

// dropRootKeys takes keys out of one host's helper; false when it did not.
func (f *Front) dropRootKeys(l *link, ids []string) bool {
	var out struct {
		Removed int    `json:"removed"`
		Error   string `json:"error"`
	}
	code, err := f.postHostJSON(context.Background(), l, principal.Principal{}, "", "/api/root/forget", map[string]any{"ids": ids}, hostCallTimeout, &out)
	switch {
	case err != nil:
		log.Printf("root: %s did not answer; it drops a removed Run as root key once it is back: %v", l.name(), err)
		return false
	case code != 200:
		log.Printf("root: %s kept a removed Run as root key (%d), Fyr tries again: %s", l.name(), code, out.Error)
		return false
	case out.Removed > 0:
		log.Printf("root: %s took %d removed Run as root keys out of its helper", l.name(), out.Removed)
	}
	return true
}

// forgetRootKeysEverywhere takes Run as root keys (a signed-out client's, or
// one the owner removed) out of this machine's helper and out of the helper
// of every host this front follows (0051 3). A host that does not answer
// owes the removal, which is kept across a restart and sent when it is back
// (V0.root-any-host); it returns those hosts' names.
func (f *Front) forgetRootKeysEverywhere(ids []string) []string {
	for _, id := range ids {
		if c, err := roothelper.Dial(f.rootSocket()); err == nil {
			_ = c.Remove(id)
		}
	}
	f.rootView.mu.Lock()
	f.rootView.at = time.Time{}
	f.rootView.mu.Unlock()
	later := []string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, l := range f.all() {
		f.mu.Lock()
		id, online := f.idOfLocked(l), l.online
		f.mu.Unlock()
		f.editRootRemovals(id, ids, true) // owed until the host says it is gone
		wg.Add(1)
		go func() {
			defer wg.Done()
			if online && f.dropRootKeys(l, ids) {
				f.editRootRemovals(id, ids, false)
				return
			}
			mu.Lock()
			later = append(later, l.name())
			mu.Unlock()
		}()
	}
	wg.Wait()
	slices.Sort(later)
	return later
}
