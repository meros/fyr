package front

// Settings → Hosts (decision 0030 3.6, V0.159): the installs this one is paired
// with and how each came in, the tailnet nodes that are not (and why), and the
// owner's invite, both ways: Pair (open an invite here) and Add (type one from
// another install). Desktop and phone from the same page.

import (
	"net/http"
	"time"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/qr"
)

func (f *Front) peerAPI(mux *access.Mux) {
	p := f.opt.Peer
	if p == nil {
		return
	}
	need := func(w http.ResponseWriter, r *http.Request) bool {
		if _, ok := signedIn(r); !ok {
			api.Fail(w, http.StatusForbidden, signInFirst)
			return false
		}
		return true
	}
	// wide: pairing widens trust, so a passkey must have confirmed the session (step-up).
	wide := func(w http.ResponseWriter, r *http.Request) bool {
		if !need(w, r) {
			return false
		}
		return f.opt.Auth == nil || f.stepUp(w, r)
	}
	mux.HandleFunc("GET /api/front/peer/state", access.Read, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := signedIn(r); !ok && f.opt.Auth != nil {
			f.signedOut(w, r, false, nil)
			return
		}
		out := PeerState{Members: p.Members(), Candidates: p.Candidates(r.Context()), Ignored: p.IgnoredList(r.Context())}
		if f.opt.ConfigNote != nil {
			out.ConfigChanged = f.opt.ConfigNote()
		}
		if until, ok := p.Invites.Open(); ok {
			out.InviteUntil = &until
		}
		_, out.SignedIn = signedIn(r)
		api.WriteJSON(w, 200, out)
	})
	mux.HandleFunc("POST /api/front/peer/invite", access.Trust, func(w http.ResponseWriter, r *http.Request) {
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
	// Ending trust needs no step-up: a lost phone is removed at once.
	mux.HandleFunc("POST /api/front/peer/remove", access.Trust, allowed(need, api.Handle(httpguard.SmallBody, api.ShapeFail,
		func(r *http.Request, b struct{ ID string }) (map[string]any, error) {
			if err := p.Remove(b.ID); err != nil {
				return nil, api.WithStatus(http.StatusConflict, err)
			}
			return map[string]any{"ok": true}, nil
		})))
	// #259: Ignore hides a found install from Not paired; Show ignored brings it
	// back (on: false). Local to this install; the owner's signed-in session only.
	mux.HandleFunc("POST /api/front/peer/ignore", access.Trust, allowed(need, api.Handle(httpguard.SmallBody, api.ShapeFail,
		func(r *http.Request, b struct {
			ID string
			On *bool
		}) (map[string]any, error) {
			if err := p.SetIgnored(b.ID, b.On == nil || *b.On); err != nil {
				return nil, api.WithStatus(http.StatusConflict, err)
			}
			return map[string]any{"ok": true}, nil
		})))
	mux.HandleFunc("POST /api/front/peer/join", access.Trust, allowed(wide, api.Handle(httpguard.SmallBody, api.ShapeFail,
		func(r *http.Request, b struct{ Code, Addr string }) (map[string]any, error) {
			res, err := p.Join(r.Context(), b.Code, b.Addr)
			if err != nil {
				return nil, api.WithStatus(http.StatusConflict, err)
			}
			return map[string]any{"ok": true, "name": res.Name, "addr": res.Addr}, nil
		})))
}

// allowed is h once guard let the call through; guard answers a refusal itself.
func allowed(guard func(http.ResponseWriter, *http.Request) bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if guard(w, r) {
			h(w, r)
		}
	}
}

// PeerState is GET /api/front/peer/state (Settings → Hosts): the members, the
// hosts found nearby, the ignored ones, and an open invite's end.
type PeerState struct {
	Members       []peer.MemberView  `json:"members"`
	Candidates    []peer.Candidate   `json:"candidates"`
	Ignored       []peer.IgnoredView `json:"ignored"`
	ConfigChanged string             `json:"configChanged,omitempty"`
	InviteUntil   *time.Time         `json:"inviteUntil,omitempty"`
	SignedIn      bool               `json:"signedIn"`
}
