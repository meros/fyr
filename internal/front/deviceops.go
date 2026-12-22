package front

import (
	"errors"
	"net/http"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/session"
)

// The browser's paths of the device operations (Settings → Sign-in, desktop
// and phone).
const (
	browserPathApprove      = "/api/front/auth/approve"
	browserPathRevoke       = "/api/front/auth/revoke"
	browserPathAllow        = "/api/front/auth/allow"
	browserPathAdd          = "/api/front/auth/add"
	browserPathReadOnly     = "/api/front/auth/readonly"
	browserPathUnlockSetup  = "/api/front/auth/unlock-setup"
	browserPathUnlockRemove = "/api/front/auth/unlock-remove"
	browserPathMode         = "/api/front/auth/mode"
)

// deviceOps are the operations on the clients that both the owner socket and
// a signed-in browser call. Each is declared once and mounted twice, with the
// guard of its side:
//
//   - the owner socket (OwnerHandler): the machine's own command. Whoever can
//     open the socket is the owner, so nothing more is asked; a front that
//     keeps no sessions answers 503.
//   - the browser (authAPI): a signed-in session; one that widens trust
//     (approve, allow, add, unlock-setup, readonly off) also needs the passkey
//     step-up (V0.passkey-step-up). The front's lock gate runs before either
//     and refuses a read-only client by the route's access class.
//
// Where the two sides answer differently (who is in the audit trail, a status
// the CLI reads), the operation says so by caller.owner.
var deviceOps = []deviceOp{
	deviceRoute[struct{ Code, ID string }]{
		owner: session.OwnerPathDeviceApprove, browser: browserPathApprove, step: stepAlways,
		do: func(f *Front, r *http.Request, c deviceCaller, b struct{ Code, ID string }) (any, error) {
			st := f.opt.Auth
			var d *session.Device
			var err error
			if !c.owner && b.ID != "" { // the Allow button of a waiting device; fyr device approve takes a code only
				d, err = st.ApproveDevice(b.ID, c.session)
			} else {
				d, err = st.ApproveCode(b.Code, c.session)
			}
			if err != nil {
				return nil, api.WithStatus(http.StatusConflict, err)
			}
			if c.owner {
				return map[string]any{"ok": true, "device": d.Name, "id": d.ID}, nil
			}
			return map[string]any{"ok": true, "device": d.Name}, nil
		},
	},
	// Ending trust needs no step-up: a lost phone is signed out at once.
	deviceRoute[struct{ ID string }]{
		owner: session.OwnerPathDeviceRevoke, browser: browserPathRevoke, step: stepNever,
		do: func(f *Front, r *http.Request, c deviceCaller, b struct{ ID string }) (any, error) {
			gone := f.opt.Auth.Revoke(b.ID, c.by)
			if c.owner { // fyr device revoke reads a miss by its status
				if len(gone) == 0 {
					return nil, api.Errorf(http.StatusNotFound, "no such device")
				}
				return map[string]any{"ok": true, "revoked": gone}, nil
			}
			return map[string]any{"ok": len(gone) > 0, "revoked": gone}, nil
		},
	},
	// Allowing a signed-out client again widens trust, as approving one does.
	deviceRoute[struct{ ID string }]{
		owner: session.OwnerPathDeviceAllow, browser: browserPathAllow, step: stepAlways,
		do: func(f *Front, r *http.Request, c deviceCaller, b struct{ ID string }) (any, error) {
			cl, ok := f.opt.Auth.Allow(b.ID, c.by)
			if !ok {
				status := http.StatusConflict
				if c.owner {
					status = http.StatusNotFound
				}
				return nil, api.WithStatus(status, errors.New(notBlocked))
			}
			return map[string]any{"ok": true, "device": cl.Name}, nil
		},
	},
	deviceRoute[struct{ Name string }]{
		owner: session.OwnerPathDeviceAdd, browser: browserPathAdd, step: stepAlways, optional: true,
		do: func(f *Front, r *http.Request, c deviceCaller, b struct{ Name string }) (any, error) {
			// A phone is far from the owner socket's own origin: its link is an
			// HTTPS one. The browser links at its own origin when a phone can
			// reach it too (Serve, LAN); on fyr.localhost at the phone's origin,
			// as fyr device add (V0.device-add-origin).
			origin, loopback := "", c.origin
			if !c.owner {
				origin = originOf(r)
				loopback = origin
				if httpguard.LocalHost(r.Host) {
					origin = ""
				}
			}
			return f.addLink(origin, loopback, b.Name, c.client), nil
		},
	},
	// V0.readonly-client: the owner socket is the way back from read-only
	// that needs no other device (decision 0042, Threats: lockout). A browser
	// switches a client to read-only with its session; back to full, which
	// widens trust, with the step-up (0030 Amendment 2 (4)). A read-only
	// client never reaches it: it is a write (rule 5).
	deviceRoute[readOnlyReq]{
		owner: session.OwnerPathDeviceReadOnly, browser: browserPathReadOnly,
		check: func(b readOnlyReq) error {
			if b.ID == "" || b.On == nil {
				return api.Errorf(http.StatusBadRequest, "id and on are required")
			}
			return nil
		},
		stepIf: func(b readOnlyReq) bool { return !*b.On },
		do: func(f *Front, r *http.Request, c deviceCaller, b readOnlyReq) (any, error) {
			cl, err := f.opt.Auth.SetReadOnly(b.ID, *b.On, c.by)
			if err != nil {
				return nil, api.WithStatus(http.StatusNotFound, err)
			}
			return readOnlyReply(f.opt.Auth, cl, *b.On), nil
		},
	},
	// V0.passkey-unlock: a read-only client may set up its unlock, or loses it.
	deviceRoute[struct{ ID string }]{
		owner: session.OwnerPathDeviceUnlockSetup, browser: browserPathUnlockSetup, step: stepAlways,
		do: func(f *Front, r *http.Request, c deviceCaller, b struct{ ID string }) (any, error) {
			until, name, err := f.allowUnlockSetup(b.ID, c.by)
			if err != nil {
				return nil, api.WithStatus(http.StatusConflict, err)
			}
			return map[string]any{"ok": true, "device": name, "until": until.UTC()}, nil
		},
	},
	deviceRoute[struct{ ID string }]{
		owner: session.OwnerPathDeviceUnlockRemove, browser: browserPathUnlockRemove, step: stepNever,
		do: func(f *Front, r *http.Request, c deviceCaller, b struct{ ID string }) (any, error) {
			cl, err := f.opt.Auth.RemovePasskeys(b.ID, c.by)
			if err != nil {
				return nil, api.WithStatus(http.StatusNotFound, err)
			}
			return map[string]any{"ok": true, "device": cl.Name}, nil
		},
	},
	// V0.observe-gone: there are no modes to set; fyr auth observe and enforce
	// and an old client hear so.
	deviceRoute[struct{}]{
		owner: session.OwnerPathAuthMode, browser: browserPathMode, step: stepNever, noBody: true,
		do: func(f *Front, r *http.Request, c deviceCaller, _ struct{}) (any, error) {
			return nil, api.WithStatus(http.StatusGone, session.ErrNoModes)
		},
	},
}

type readOnlyReq struct {
	ID string `json:"id"`
	On *bool  `json:"on"`
}

// deviceCaller is who calls a device operation.
type deviceCaller struct {
	// owner: the owner socket, the machine's own command.
	owner bool
	// by names the caller in the audit trail: "owner.sock" or "device:<client>".
	by string
	// client and session are the calling browser's client and session ids;
	// "" on the owner socket.
	client, session string
	// origin is the owner socket's own origin (fyr.localhost); "" for a browser.
	origin string
}

// stepRule says when a browser's call needs the passkey step-up.
type stepRule int

const (
	stepNever stepRule = iota
	stepAlways
)

// deviceOp is one entry of deviceOps.
type deviceOp interface {
	paths() (owner, browser string)
	ownerHandler(f *Front, origin string) http.HandlerFunc
	browserHandler(f *Front, need, wide browserGuard) http.HandlerFunc
}

// browserGuard lets a browser's call through and says who made it, or
// answers the refusal itself.
type browserGuard func(http.ResponseWriter, *http.Request) (principal.Principal, bool)

// deviceRoute is a device operation whose body is a Req.
type deviceRoute[Req any] struct {
	owner, browser string
	// step is the browser's step-up rule; stepIf, when set, decides it by the
	// body instead, which is then read (and checked) before the guard runs.
	step   stepRule
	stepIf func(Req) bool
	// optional: an empty body is a zero Req. noBody: the body is not read.
	optional, noBody bool
	// check refuses a body before the operation (and, with stepIf, before
	// the guard).
	check func(Req) error
	do    func(f *Front, r *http.Request, c deviceCaller, b Req) (any, error)
}

func (o deviceRoute[Req]) paths() (string, string) { return o.owner, o.browser }

// body reads the request's body into b and checks it; false when it
// answered a refusal.
func (o deviceRoute[Req]) body(w http.ResponseWriter, r *http.Request, b *Req) bool {
	switch {
	case o.noBody:
		drain(r)
	case o.optional:
		if !api.DecodeOptional(w, r, b, httpguard.SmallBody) {
			return false
		}
	default:
		if !api.DecodeBody(w, r, b, httpguard.SmallBody) {
			return false
		}
	}
	if o.check != nil {
		if err := o.check(*b); err != nil {
			api.Fail(w, api.StatusOf(err), err.Error())
			return false
		}
	}
	return true
}

func (o deviceRoute[Req]) reply(w http.ResponseWriter, f *Front, r *http.Request, c deviceCaller, b Req) {
	resp, err := o.do(f, r, c, b)
	if err != nil {
		api.Fail(w, api.StatusOf(err), err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, resp)
}

func (o deviceRoute[Req]) ownerHandler(f *Front, origin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !f.ownerHasAuth(w) {
			return
		}
		var b Req
		if !o.body(w, r, &b) {
			return
		}
		o.reply(w, f, r, deviceCaller{owner: true, by: session.OwnerSocket, origin: origin}, b)
	}
}

func (o deviceRoute[Req]) browserHandler(f *Front, need, wide browserGuard) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b Req
		var p principal.Principal
		var ok bool
		if o.stepIf != nil {
			if !o.body(w, r, &b) {
				return
			}
			guard := need
			if o.stepIf(b) {
				guard = wide
			}
			if p, ok = guard(w, r); !ok {
				return
			}
		} else {
			guard := need
			if o.step == stepAlways {
				guard = wide
			}
			if p, ok = guard(w, r); !ok {
				return
			}
			if !o.body(w, r, &b) {
				return
			}
		}
		o.reply(w, f, r, deviceCaller{by: "device:" + p.ID, client: p.ID, session: sessionID(r)}, b)
	}
}

// ownerHasAuth answers 503 on a front that keeps no sessions.
func (f *Front) ownerHasAuth(w http.ResponseWriter) bool {
	if f.opt.Auth == nil {
		api.Error(w, http.StatusServiceUnavailable, "this front keeps no sessions")
		return false
	}
	return true
}
