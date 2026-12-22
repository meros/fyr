package front

// V0.passkey-unlock (decision 0042 4, slice 2): a read-only client sets up a
// passkey inside the window a full client opened for it, and unlocks writes
// for 5 minutes with it. The front that holds the session checks the passkey
// (0042 3: the host trusts the front's access=unlocked, as it trusts the
// principal it names).

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/push"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/webauthn"
)

// rpIDOf is the relying party id of a request: the host name the browser
// reached the front by, without its port (0042 Consequences: a passkey
// belongs to an address).
func rpIDOf(r *http.Request) string {
	h := r.Host
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(h, "."))
}

// LockState is what the web client reads of its own lock in the front's state:
// when its unlock ends, whether it can unlock at this address, and when its
// window to set one up ends.
//
// V0.passkey-step-up: a full client reads the same: Unlock says it has a
// passkey here to confirm with, SetupUntil when it may set one up, and
// Confirmed when its confirmation ends.
type LockState struct {
	Until      *time.Time `json:"until,omitempty"`
	Unlock     bool       `json:"unlock,omitempty"`
	SetupUntil *time.Time `json:"setupUntil,omitempty"`
	Confirmed  *time.Time `json:"confirmed,omitempty"`
	// RootKeys are this client's Run as root keys at this address (V0.root-run):
	// a root card offers its passkey when there is one.
	RootKeys []string `json:"rootKeys,omitempty"`
}

// lockState is the lock of the session that asks, for /api/front/state.
func (f *Front) lockState(r *http.Request, client string) LockState {
	st := f.opt.Auth
	var out LockState
	out.Unlock = len(st.UnlockIDs(client, rpIDOf(r))) > 0
	for _, k := range st.RootKeys(client) {
		if k.RPID == rpIDOf(r) {
			out.RootKeys = append(out.RootKeys, k.ID)
		}
	}
	d := DeviceOf(r)
	if d == nil {
		return out
	}
	if u, ok := st.Unlocked(d.Hash); ok {
		out.Until = &u
	}
	if u := st.EnrolOpen(d); !u.IsZero() {
		out.SetupUntil = &u
	}
	if u := st.Confirmed(d.Hash); !u.IsZero() {
		out.Confirmed = &u
	}
	return out
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// passkeyAPI is the client's own ceremonies and the owner's two switches of a
// client's unlock.
func (f *Front) passkeyAPI(mux muxer, need, wide func(http.ResponseWriter, *http.Request) (principal.Principal, bool)) {
	st := f.opt.Auth
	refuse := func(w http.ResponseWriter, code int, err error) {
		api.WriteJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
	}
	mux.HandleFunc("POST /api/front/auth/passkey/challenge", func(w http.ResponseWriter, r *http.Request) {
		p, ok := need(w, r)
		if !ok {
			return
		}
		var b struct {
			Purpose string `json:"purpose"`
		}
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		d := DeviceOf(r)
		if d == nil {
			refuse(w, http.StatusForbidden, errors.New("sign in first"))
			return
		}
		readOnly := st.ReadOnly(p.ID)
		rp := rpIDOf(r)
		switch b.Purpose {
		case session.PurposeEnrol:
			if st.EnrolOpen(d).IsZero() {
				err := session.ErrNoEnrol
				if !readOnly {
					err = session.ErrNoKeySetup
				}
				refuse(w, http.StatusForbidden, err)
				return
			}
			// A phone's unlock is its own authenticator (0042 4). A computer's
			// passkey may be any that verifies its user: a security key, or a
			// phone nearby (the owner's answer, V0.passkey-step-up).
			sel := map[string]any{"userVerification": "required", "residentKey": "preferred"}
			if readOnly {
				sel["authenticatorAttachment"] = "platform"
			}
			user := sha256.Sum256([]byte("fyr-client:" + p.ID))
			name := "Fyr · " + d.Name
			var exclude []map[string]any
			for _, id := range st.UnlockIDs(p.ID, rp) {
				exclude = append(exclude, map[string]any{"type": "public-key", "id": id})
			}
			var params []map[string]any
			for _, a := range webauthn.Algs {
				params = append(params, map[string]any{"type": "public-key", "alg": a})
			}
			api.WriteJSON(w, 200, map[string]any{"ok": true, "publicKey": map[string]any{
				"challenge":              b64(st.Challenge(d.Hash, session.PurposeEnrol)),
				"rp":                     map[string]any{"id": rp, "name": "Fyr"},
				"user":                   map[string]any{"id": b64(user[:16]), "name": name, "displayName": name},
				"pubKeyCredParams":       params,
				"excludeCredentials":     exclude,
				"authenticatorSelection": sel,
				"attestation":            "none",
				"timeout":                60000,
			}})
		case session.PurposeUnlock, session.PurposeConfirm:
			if (b.Purpose == session.PurposeUnlock) != readOnly {
				err := session.ErrNotReadOnly
				if readOnly {
					err = session.ErrIsReadOnly
				}
				refuse(w, http.StatusConflict, err)
				return
			}
			ids := st.UnlockIDs(p.ID, rp)
			if len(ids) == 0 {
				refuse(w, http.StatusConflict, session.ErrNoPasskey)
				return
			}
			allow := make([]map[string]any, 0, len(ids))
			for _, id := range ids {
				allow = append(allow, map[string]any{"type": "public-key", "id": id})
			}
			api.WriteJSON(w, 200, map[string]any{"ok": true, "publicKey": map[string]any{
				"challenge":        b64(st.Challenge(d.Hash, b.Purpose)),
				"rpId":             rp,
				"allowCredentials": allow,
				"userVerification": "required",
				"timeout":          60000,
			}})
		default:
			api.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "purpose is enrol, unlock or confirm"})
		}
	})
	mux.HandleFunc("POST /api/front/auth/passkey/enrol", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := need(w, r); !ok {
			return
		}
		var c session.Credential
		if !api.DecodeBody(w, r, &c, 64<<10) || !hasDevice(w, r) {
			return
		}
		pk, err := st.Enrol(DeviceOf(r), originOf(r), rpIDOf(r), BrowserName(r.UserAgent()), c)
		if err != nil {
			code := http.StatusForbidden
			if errors.Is(err, webauthn.ErrVerify) {
				code = http.StatusBadRequest
			}
			refuse(w, code, err)
			return
		}
		log.Printf("auth: %s set up its unlock for %s", DeviceOf(r).Name, pk.RPID)
		api.WriteJSON(w, 200, map[string]any{"ok": true, "synced": pk.Synced})
	})
	mux.HandleFunc("POST /api/front/auth/unlock", func(w http.ResponseWriter, r *http.Request) {
		p, ok := need(w, r)
		if !ok {
			return
		}
		var c session.Credential
		if !api.DecodeBody(w, r, &c, 64<<10) || !hasDevice(w, r) {
			return
		}
		until, err := st.Unlock(DeviceOf(r), originOf(r), rpIDOf(r), c)
		if err != nil {
			code := http.StatusForbidden
			if errors.Is(err, session.ErrUnlockLocked) {
				code = http.StatusTooManyRequests
			}
			refuse(w, code, err)
			return
		}
		log.Printf("auth: %s unlocked writes until %s", p.ID, until.Format(time.TimeOnly))
		api.WriteJSON(w, 200, map[string]any{"ok": true, "until": until.UTC()})
	})
	// V0.passkey-step-up: a full client confirms with its passkey, and may
	// change who is trusted for the step-up time.
	mux.HandleFunc("POST /api/front/auth/confirm", func(w http.ResponseWriter, r *http.Request) {
		p, ok := need(w, r)
		if !ok {
			return
		}
		var c session.Credential
		if !api.DecodeBody(w, r, &c, 64<<10) || !hasDevice(w, r) {
			return
		}
		until, err := st.Confirm(DeviceOf(r), originOf(r), rpIDOf(r), c)
		if err != nil {
			code := http.StatusForbidden
			if errors.Is(err, session.ErrUnlockLocked) {
				code = http.StatusTooManyRequests
			}
			refuse(w, code, err)
			return
		}
		log.Printf("auth: %s confirmed with its passkey until %s", p.ID, until.Format(time.TimeOnly))
		api.WriteJSON(w, 200, map[string]any{"ok": true, "until": until.UTC()})
	})
	mux.HandleFunc("POST /api/front/auth/lock", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := need(w, r); !ok {
			return
		}
		drain(r)
		if hasDevice(w, r) {
			api.WriteJSON(w, 200, map[string]any{"ok": st.Lock(DeviceOf(r))})
		}
	})
	// The owner's: let a read-only client set up its unlock (it widens what
	// the client can do, so it needs step-up), and take its unlock away.
	mux.HandleFunc("POST /api/front/auth/unlock-setup", func(w http.ResponseWriter, r *http.Request) {
		p, ok := wide(w, r)
		if !ok {
			return
		}
		var b struct{ ID string }
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		until, c, err := f.allowUnlockSetup(b.ID, "device:"+p.ID)
		if err != nil {
			refuse(w, http.StatusConflict, err)
			return
		}
		api.WriteJSON(w, 200, map[string]any{"ok": true, "device": c, "until": until.UTC()})
	})
	mux.HandleFunc("POST /api/front/auth/unlock-remove", func(w http.ResponseWriter, r *http.Request) {
		p, ok := need(w, r)
		if !ok {
			return
		}
		var b struct{ ID string }
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		c, err := st.RemovePasskeys(b.ID, "device:"+p.ID)
		if err != nil {
			refuse(w, http.StatusNotFound, err)
			return
		}
		api.WriteJSON(w, 200, map[string]any{"ok": true, "device": c.Name})
	})
}

// hasDevice: the request has a session of its own (a ceremony is the
// session's); else it answers 403.
func hasDevice(w http.ResponseWriter, r *http.Request) bool {
	if DeviceOf(r) == nil {
		api.WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "sign in first"})
		return false
	}
	return true
}

// allowUnlockSetup opens a client's window to set up a passkey: a read-only
// one's unlock, or a full one's confirmation (V0.passkey-step-up).
func (f *Front) allowUnlockSetup(id, by string) (time.Time, string, error) {
	st := f.opt.Auth
	for _, v := range st.List() {
		if v.ID == id && !v.Pending {
			return st.AllowEnrol(id, by), v.Name, nil
		}
	}
	return time.Time{}, "", session.ErrNoClient
}

// stepUp answers 403 {stepUp: true} when the session may not change who is
// trusted now (V0.passkey-step-up); passkey says it has one here to confirm
// with, so the web client asks for it and sends the request again.
func (f *Front) stepUp(w http.ResponseWriter, r *http.Request) bool {
	st := f.opt.Auth
	err := st.StepUp(sessionID(r))
	if err == nil {
		return true
	}
	has := false
	if d := DeviceOf(r); d != nil {
		has = len(st.UnlockIDs(d.Client(), rpIDOf(r))) > 0
	}
	api.WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": err.Error(), "stepUp": true, "passkey": has})
	return false
}

// watchUnlock wires what an unlock's end does: the client's forwards close
// (0042 Amendment 1 (4)) and its streams end, so its pages read their lock
// again; and when failed unlocks lock a client's unlock, the other devices are
// told (0042 4).
func (f *Front) watchUnlock() {
	st := f.opt.Auth
	st.OnLock(func(client string) {
		f.lockForwards(client)
		f.streams.close(client)
	})
	st.OnUnlockLocked(func(c session.ClientRef) {
		log.Printf("auth: %s: five failed unlocks; its unlock is locked for 10 minutes", c.Name)
		if f.opt.Push == nil || f.opt.Store == nil {
			return
		}
		f.subMu.Lock()
		subs := f.loadSubs()
		f.subMu.Unlock()
		pl := push.Payload{Title: "Fyr", Body: c.Name + " failed to unlock five times. Its unlock is locked for 10 minutes; sign it out in Settings → Sign-in if it is not in your hand.", State: "auth"}
		for owner, eps := range subs {
			if owner == c.ID {
				continue
			}
			for _, e := range eps {
				f.opt.Push.NotifyOne(core.Owner, e, pl)
			}
		}
	})
}
