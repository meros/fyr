package front

import (
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/push"
	"github.com/meros/fyr/internal/session"
)

// SetLANOrigin is the https://host:port a phone reaches this front at (decision 0030
// 3.5); fyr device add makes its QR link there. "" is none.
func (f *Front) SetLANOrigin(o string) { f.lanOrigin.Store(&o) }

// SetServeOrigin is the https://<node>.ts.net:port Tailscale Serve publishes
// serve.sock at; fyr device add links there when no LAN origin is set
// (V0.device-add-origin). "" is none.
func (f *Front) SetServeOrigin(o string) { f.serveOrigin.Store(&o) }

// phoneOrigin is the HTTPS origin a phone off this machine reaches the front
// at: the LAN one (tls), else Tailscale Serve's; "" when there is neither.
func (f *Front) phoneOrigin() string {
	for _, p := range []*atomic.Pointer[string]{&f.lanOrigin, &f.serveOrigin} {
		if o := p.Load(); o != nil && *o != "" {
			return strings.TrimRight(*o, "/")
		}
	}
	return ""
}

// noPhoneOrigin is what fyr device add and Settings → Add a device say when
// the only link they can make is a loopback one (V0.device-add-origin).
const noPhoneOrigin = "No address a phone can reach is set up: Fyr is served on this computer only. " +
	"Publish it with Tailscale Serve or set `tls` (docs/INSTALL.md, \"The phone\"), " +
	"or open Fyr on the phone and type the code it shows into `fyr device approve CODE` or Settings → Sign-in."

// addLink makes Add a device's one-time link at origin, else the phone's
// origin, else at loopback with a note that a phone cannot open it.
func (f *Front) addLink(origin, loopback, name, by string) map[string]any {
	if origin == "" {
		origin = f.phoneOrigin()
	}
	reachable := origin != ""
	if !reachable {
		origin = strings.TrimRight(loopback, "/")
	}
	out := f.oneTimeLink(func(tok string) string { return origin + "/auth/once#" + tok }, session.HowLink, nameOr(name, "a new device"), by, 10*time.Minute)
	out["reachable"] = reachable
	if !reachable {
		out["note"] = noPhoneOrigin
	}
	return out
}

// OwnerHandler serves the owner socket (V0.130 (1), V0.157): the one local
// channel, which no mode gates. fyr open, fyr device add|approve|revoke|allow|list
// and fyr auth status come through it. The device operations are deviceOps,
// mounted here with the owner socket's guard.
func (f *Front) OwnerHandler(origin string) http.Handler {
	mux := http.NewServeMux()
	link := func(tok string) string { return strings.TrimRight(origin, "/") + "/auth/once#" + tok }
	authed := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if f.ownerHasAuth(w) {
				h(w, r)
			}
		}
	}
	mux.HandleFunc("POST "+session.OwnerPathSessionOnce, authed(func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"url": link(f.opt.Auth.Once(session.HowLocal, "on "+f.opt.Name))})
	}))
	// V0.passkey-step-up: a desktop app confirms its own window's session here
	// instead of with a passkey (its web view has none to use). The phone
	// confirms with its passkey; the reason for the difference is the web view,
	// not the owner's choice of device.
	mux.HandleFunc("POST "+session.OwnerPathSessionConfirm, authed(api.Handle(httpguard.SmallBody, api.ShapeFail,
		func(r *http.Request, b struct{ Cookie string }) (map[string]any, error) {
			until, err := f.opt.Auth.ConfirmLocal(b.Cookie)
			if err != nil {
				return nil, api.WithStatus(http.StatusForbidden, err)
			}
			return map[string]any{"ok": true, "until": until.UTC()}, nil
		})))
	for _, op := range deviceOps {
		if p, _ := op.paths(); p != "" {
			mux.HandleFunc("POST "+p, op.ownerHandler(f, origin))
		}
	}
	// V0.root-key: the Run as root keys clients made, and whether this
	// machine's helper has each (fyr root key add reads it).
	mux.HandleFunc("GET "+session.OwnerPathRootKeys, authed(func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, f.rootState("", true))
	}))
	mux.HandleFunc("GET "+session.OwnerPathDeviceList, authed(func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"devices": f.opt.Auth.List(), "blocked": f.opt.Auth.Blocked()})
	}))
	mux.HandleFunc("GET "+session.OwnerPathAuthStatus, authed(func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, f.authState())
	}))
	if f.opt.HostBusy != nil {
		mux.HandleFunc("GET "+session.OwnerPathHostBusy, func(w http.ResponseWriter, r *http.Request) {
			api.WriteJSON(w, 200, f.opt.HostBusy())
		})
	}
	nativeRoutes(mux, f.opt.Push)
	if f.opt.OwnerRoutes != nil {
		f.opt.OwnerRoutes(mux)
	}
	return mux
}

// HostBusy is what runs on this install's own host, not the hosts it
// follows (V0.owner-host-busy): a local script restarts fyrd only when all
// three are zero. Runs: threads whose agent is in a turn or starting. Tasks:
// threads with a background task or a heavy job running. Deploy: a deploy
// builds, tests, drains or waits out its probation.
type HostBusy struct {
	Runs   int  `json:"runs"`
	Tasks  int  `json:"tasks"`
	Deploy bool `json:"deploy"`
}

// NativePusher is the part of a Pusher that serves native devices
// (*push.Pusher implements it; V0.mac-notify).
type NativePusher interface {
	NewNative(user, endpoint, device string) (string, error)
	Listen(endpoint string) (<-chan []byte, func())
}

// nativeRoutes serve Fyr.app on the owner socket (decision 0037,
// V0.mac-notify): POST /push/native stores the app as a device, keeping the
// endpoint it already holds, and GET /push/native/stream?endpoint= sends its
// pushes as one JSON line each, an empty line every 30 s to show the link
// lives.
func nativeRoutes(mux *http.ServeMux, p Pusher) {
	np, ok := p.(NativePusher)
	if !ok {
		return
	}
	mux.HandleFunc("POST "+session.OwnerPathPushNative, api.Handle(httpguard.SmallBody, api.ShapeFail,
		func(r *http.Request, b struct{ Endpoint, Device string }) (map[string]any, error) {
			ep, err := np.NewNative(core.Owner, b.Endpoint, nameOr(b.Device, "Fyr.app"))
			if err != nil {
				return nil, err // 500
			}
			return map[string]any{"ok": true, "endpoint": ep}, nil
		}))
	mux.HandleFunc("GET "+session.OwnerPathPushNativeStream, func(w http.ResponseWriter, r *http.Request) {
		ep := r.URL.Query().Get("endpoint")
		if !push.IsNative(ep) || !p.Known(ep) {
			api.Fail(w, http.StatusNotFound, "no such native device")
			return
		}
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(200)
		if fl != nil {
			fl.Flush()
		}
		ch, stop := np.Listen(ep)
		defer stop()
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case b, ok := <-ch:
				if !ok {
					return // another listener took over, or the device was removed
				}
				w.Write(append(b, '\n'))
			case <-tick.C:
				w.Write([]byte("\n"))
			}
			if fl != nil {
				fl.Flush()
			}
		}
	})
}

func nameOr(n, d string) string {
	if n = strings.TrimSpace(n); n != "" {
		return n
	}
	return d
}
