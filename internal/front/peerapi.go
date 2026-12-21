package front

// Settings → Hosts (decision 0030 3.6, V0.159): the installs this one is paired
// with and how each came in, the tailnet nodes that are not (and why), and the
// owner's invite, both ways: Pair (open an invite here) and Add (type one from
// another install). Desktop and phone from the same page.

import (
	"net/http"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/qr"
)

func (f *Front) peerAPI(mux muxer) {
	p := f.opt.Peer
	if p == nil {
		return
	}
	need := func(w http.ResponseWriter, r *http.Request) bool {
		if _, ok := signedIn(r); !ok {
			api.WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "sign in first: run fyr open on the machine that runs Fyr"})
			return false
		}
		return true
	}
	// wide: pairing widens trust, so the session must have lived a while (step-up).
	wide := func(w http.ResponseWriter, r *http.Request) bool {
		if !need(w, r) {
			return false
		}
		if f.opt.Auth != nil {
			if err := f.opt.Auth.StepUp(sessionID(r)); err != nil {
				api.WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": err.Error()})
				return false
			}
		}
		return true
	}
	mux.HandleFunc("GET /api/front/peer/state", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := signedIn(r); !ok && f.opt.Auth != nil && f.opt.Auth.Mode("browser") == "enforce" {
			f.signedOut(w, r, false, nil)
			return
		}
		out := PeerState{Members: p.Members(), Candidates: p.Candidates(r.Context()), Ignored: p.IgnoredList(r.Context()), WhoisLinkUses: f.WhoisLinkUses(), OldLink: f.oldLink(r.Context())}
		if f.opt.ConfigNote != nil {
			out.ConfigChanged = f.opt.ConfigNote()
		}
		if until, ok := p.Invites.Open(); ok {
			out.InviteUntil = &until
		}
		_, out.SignedIn = signedIn(r)
		api.WriteJSON(w, 200, out)
	})
	mux.HandleFunc("POST /api/front/peer/invite", func(w http.ResponseWriter, r *http.Request) {
		if !wide(w, r) {
			return
		}
		code, until := p.NewInvite()
		out := map[string]any{"ok": true, "code": code, "until": until, "link": originOf(r) + "/?dialog=settings&page=hosts&settings=hosts&pair=" + code}
		if m, err := qr.Encode(code); err == nil {
			out["svg"] = m.SVG()
		}
		api.WriteJSON(w, 200, out)
	})
	mux.HandleFunc("POST /api/front/peer/remove", func(w http.ResponseWriter, r *http.Request) {
		if !need(w, r) { // ending trust needs no step-up: a lost phone is removed at once
			return
		}
		var b struct{ ID string }
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		if err := p.Remove(b.ID); err != nil {
			api.WriteJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		api.WriteJSON(w, 200, map[string]any{"ok": true})
	})
	// #259: Ignore hides a found install from Not paired; Show ignored brings it
	// back (on: false). Local to this install; the owner's signed-in session only.
	mux.HandleFunc("POST /api/front/peer/ignore", func(w http.ResponseWriter, r *http.Request) {
		if !need(w, r) {
			return
		}
		var b struct {
			ID string
			On *bool
		}
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		if err := p.SetIgnored(b.ID, b.On == nil || *b.On); err != nil {
			api.WriteJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		api.WriteJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/front/peer/join", func(w http.ResponseWriter, r *http.Request) {
		if !wide(w, r) {
			return
		}
		var b struct{ Code, Addr string }
		if !api.DecodeBody(w, r, &b, httpguard.SmallBody) {
			return
		}
		res, err := p.Join(r.Context(), b.Code, b.Addr)
		if err != nil {
			api.WriteJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		api.WriteJSON(w, 200, map[string]any{"ok": true, "name": res.Name, "addr": res.Addr})
	})
}

// PeerState is GET /api/front/peer/state (Settings → Hosts): the members, the
// hosts found nearby, the ignored ones, and an open invite's end.
type PeerState struct {
	Members       []peer.MemberView  `json:"members"`
	Candidates    []peer.Candidate   `json:"candidates"`
	Ignored       []peer.IgnoredView `json:"ignored"`
	WhoisLinkUses int64              `json:"whoisLinkUses"`
	// OldLink is what still needs the old link between installs; absent when nothing does.
	OldLink       *OldLink   `json:"oldLink,omitempty"`
	ConfigChanged string     `json:"configChanged,omitempty"`
	InviteUntil   *time.Time `json:"inviteUntil,omitempty"`
	SignedIn      bool       `json:"signedIn"`
}
