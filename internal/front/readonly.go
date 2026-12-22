package front

// V0.readonly-client (decision 0042, slice 1): a client the owner switched to
// read-only reads everything and changes only its own view. The front that
// holds its session refuses its writes before it forwards anything, by the
// class of the call in the one table (internal/access), and names it
// access=read to every host, which refuses them too.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/session"
)

// maxCommandBody is how much of a locked client's command the front reads to
// find its kind: the host's own limit of a command.
const maxCommandBody = 64 << 20

// devicePrincipal is who a signed-in session acts as: its client, read-only
// when the owner switched it so, unlocked inside the 5 minutes a passkey gave
// this session (V0.passkey-unlock).
func (f *Front) devicePrincipal(d *session.Device) principal.Principal {
	p := principal.Principal{Kind: principal.KindDevice, ID: d.Client(), How: principal.How(d.How)}
	if f.opt.Auth != nil && f.opt.Auth.ReadOnly(p.ID) {
		p.Access = principal.AccessRead
		if _, ok := f.opt.Auth.Unlocked(d.Hash); ok {
			p.Access = principal.AccessUnlocked
		}
	}
	return p
}

// lockedRefusal is the 403 of a read-only client's write (decision 0042 6):
// locked says why, so the client keeps what was typed and says so.
func lockedRefusal(w http.ResponseWriter) {
	api.WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "locked": true,
		"error": "This device is read-only: it reads and changes its own view. Switch it back from a full device or with fyr device readonly."})
}

// trustRefusal is the 403 of a change of who is trusted from an unlocked
// read-only client (rule 5): no unlock helps, so the client opens no unlock
// sheet for it.
func trustRefusal(w http.ResponseWriter) {
	api.WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "trust": true,
		"error": "A read-only device never changes who is trusted, unlocked or not: do it from a full device or on the machine that runs Fyr."})
}

// lockGate refuses a read-only client's write before the mux runs it. A
// command's kind is read from its body, which is put back for the handler.
// The one write it is allowed is to sign itself out (rule 5). Inside its
// unlocked 5 minutes it may write, but never change who is trusted, and
// each write is written to the audit trail.
func (f *Front) lockGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := signedIn(r)
		if !ok || (p.Access != principal.AccessRead && p.Access != principal.AccessUnlocked) {
			next.ServeHTTP(w, r)
			return
		}
		unlocked := p.Access == principal.AccessUnlocked
		allows := access.Class.Allows
		if unlocked {
			allows = access.Class.AllowsUnlocked
		}
		refuse := func(c access.Class) {
			if unlocked || c == access.Trust {
				trustRefusal(w)
				return
			}
			lockedRefusal(w)
		}
		c := routeAccess(r.Method, r.URL.Path)
		what := r.Method + " " + r.URL.Path
		switch {
		case allows(c):
		case c == access.ByKind:
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCommandBody))
			if err != nil {
				api.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "the command is too large"})
				return
			}
			var cmd struct {
				Action string         `json:"action"`
				Args   map[string]any `json:"args"`
			}
			json.Unmarshal(body, &cmd)
			c = access.Kind(cmd.Action)
			// V0.root-run: a Run as root press that carries the passkey's
			// answer to the root helper is the one write a locked client
			// may send; the helper checks the passkey (decision 0051 2).
			if !allows(c) && !access.RootProof(cmd.Action, cmd.Args) {
				refuse(c)
				return
			}
			what = cmd.Action
			if !allows(c) {
				f.opt.Auth.AuditRootPress(p.ID, "a Run as root card, approved with a passkey")
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		case r.Method == http.MethodPost && r.URL.Path == "/api/front/auth/revoke" && f.revokesItself(w, r, p):
		default:
			drain(r)
			refuse(c)
			return
		}
		if unlocked && c.IsWrite() {
			f.opt.Auth.AuditWrite(p.ID, what)
		}
		next.ServeHTTP(w, r)
	})
}

// revokesItself: the sign-out names the client that asks, or one of its
// sessions. The body is put back.
func (f *Front) revokesItself(w http.ResponseWriter, r *http.Request, p principal.Principal) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, httpguard.SmallBody))
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		return false
	}
	var b struct{ ID string }
	json.Unmarshal(body, &b)
	if b.ID == "" {
		return false
	}
	if b.ID == p.ID {
		return true
	}
	for _, d := range f.opt.Auth.Signed() {
		if d.ID == b.ID {
			return d.Client() == p.ID
		}
	}
	return false
}

// readOnlyRoute is Settings → Sign-in's switch: POST
// /api/front/auth/readonly {id, on}. A read-only client never reaches it (it
// is a write, rule 5). Switching a client back to full widens trust: it needs
// step-up, as approving a device does (0030 Amendment 2 (4)).
func (f *Front) readOnlyRoute(mux muxer, need, wide func(http.ResponseWriter, *http.Request) (principal.Principal, bool)) {
	st := f.opt.Auth
	mux.HandleFunc("POST /api/front/auth/readonly", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID string `json:"id"`
			On *bool  `json:"on"`
		}
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		if b.ID == "" || b.On == nil {
			api.WriteJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "id and on are required"})
			return
		}
		check := need
		if !*b.On {
			check = wide
		}
		p, ok := check(w, r)
		if !ok {
			return
		}
		c, err := st.SetReadOnly(b.ID, *b.On, "device:"+p.ID)
		if err != nil {
			api.WriteJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		api.WriteJSON(w, 200, readOnlyReply(st, c, *b.On))
	})
}

// forwardConns are the open connections of forwards, by the client whose
// request dialed them, so a client switched to read-only loses them at once
// (0042 Amendment 1 (4)).
type forwardConns struct {
	mu sync.Mutex
	by map[string]map[*streamConn]bool
}

func (fc *forwardConns) add(client string, c *streamConn) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if fc.by == nil {
		fc.by = map[string]map[*streamConn]bool{}
	}
	if fc.by[client] == nil {
		fc.by[client] = map[*streamConn]bool{}
	}
	fc.by[client][c] = true
	c.done = func() {
		fc.mu.Lock()
		defer fc.mu.Unlock()
		delete(fc.by[client], c)
		if len(fc.by[client]) == 0 {
			delete(fc.by, client)
		}
	}
}

// close ends every connection the client's requests dialed.
func (fc *forwardConns) close(client string) {
	fc.mu.Lock()
	var cs []*streamConn
	for c := range fc.by[client] {
		cs = append(cs, c)
	}
	fc.mu.Unlock()
	for _, c := range cs {
		c.Close()
	}
}

// lockForwards ends a locked client's forwards: its connections close, and
// the idle ones every forward keeps are dropped, since a kept connection is
// shared by whoever asks next.
func (f *Front) lockForwards(client string) {
	f.fwConns.close(client)
	f.fwd.mu.Lock()
	var trs []*http.Transport
	for _, fw := range f.fwd.slots {
		trs = append(trs, fw.tr)
	}
	f.fwd.mu.Unlock()
	for _, tr := range trs {
		tr.CloseIdleConnections()
	}
}

// readOnlyReply answers the read-only switch. Switched on, it says when the
// client's window to set up its unlock ends (V0.readonly-reopens-setup), so
// the caller sees the window the press opened.
func readOnlyReply(st *session.Store, c session.ClientRef, on bool) map[string]any {
	out := map[string]any{"ok": true, "id": c.ID, "device": c.Name, "readOnly": on}
	if on {
		if u := st.EnrolUntil(c.ID); !u.IsZero() {
			out["unlockSetupUntil"] = u.UTC()
		}
	}
	return out
}
