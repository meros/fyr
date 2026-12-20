package front

// Browser sessions (SPEC V0.130, V0.157, decision 0030 3.4, 5.1): every
// browser is a device with a session cookie. Ways to get one: a one-time link
// (fyr open, fyr device add, Add a device), the owner's tailnet node through
// Serve's socket (the node is looked up, approved or blocked), an approval
// code. Each way in has a stored mode. In observe a request without a session
// is served the old way and counted; in enforce it is refused. Nothing but the
// owner, by hand or by the install's own rule (three clean days), moves a mode.

import (
	"context"
	"github.com/meros/fyr/internal/httpguard"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/tailnet"
)

// NodeAuth is tailscaled's whois for the node at an address (decision 0030
// 3.4); tailnet.Peers implements it.
type NodeAuth interface {
	Node(ctx context.Context, remoteAddr string) (tailnet.NodeInfo, error)
}

type deviceKey struct{}

// DeviceOf is the device whose session a request carries, or nil.
func DeviceOf(r *http.Request) *session.Device {
	d, _ := r.Context().Value(deviceKey{}).(*session.Device)
	return d
}

// sessionID is the id of the session a request carries, "" with none. The
// principal is its client: what is asked of one session (its age, whether it
// still lives) is asked by this.
func sessionID(r *http.Request) string {
	if d := DeviceOf(r); d != nil {
		return d.ID
	}
	return ""
}

type pendingKey struct{}

// signedIn: the request's principal is a real device (a session), not the
// legacy one of observe mode.
func signedIn(r *http.Request) (principal.Principal, bool) {
	p := principalOf(r)
	return p, p.Kind == principal.KindDevice && p.How != principal.HowLegacy
}

// exempt: what a request without a session may still reach in enforce mode.
// The client's own files (a page that says how to sign in must load), the
// sign-in routes, the well-known answer, and a preview's files: a sandboxed
// page has no cookie, and the 80-bit id in its URL is its key (V0.19).
func exempt(r *http.Request) bool {
	p := r.URL.Path
	switch {
	case p == "/.well-known/fyr":
		return true
	case !strings.HasPrefix(p, "/api/"):
		// The client's files, by what they are, not by what the browser says it is
		// asking for: a service worker that refetches a navigation does not say
		// "document", and the page itself (/, /index.html, a path the client
		// routes) must never go out without a session.
		return (r.Method == http.MethodGet || r.Method == http.MethodHead) && staticFile(p)
	case hostPreviewPath(p): // /api/h/<id>/previews/…
		return r.Method == http.MethodGet || r.Method == http.MethodHead
	}
	return false
}

// previewRead: a GET or HEAD of a preview's page or one of its files.
func previewRead(r *http.Request) bool {
	p := r.URL.Path
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && hostPreviewPath(p)
}

// staticFile: the path names an asset of the built client, not a page.
func staticFile(p string) bool {
	i := strings.LastIndexByte(p, '.')
	if i < 0 || i < strings.LastIndexByte(p, '/') {
		return false
	}
	switch strings.ToLower(p[i:]) {
	case ".js", ".mjs", ".css", ".map", ".woff", ".woff2", ".png", ".jpg", ".jpeg", ".webp", ".svg", ".ico", ".webmanifest", ".json", ".txt":
		return true
	}
	return false
}

// isDocument: a browser navigation, which gets the sign-in page in enforce.
func isDocument(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Mode") == "navigate" {
		return true
	}
	if d := r.Header.Get("Sec-Fetch-Dest"); d != "" {
		if d == "document" || d == "iframe" {
			return true
		}
		// V0.sw-navigate-fetch: an older service worker that refetched a navigation
		// with a RequestInit resets Sec-Fetch-Dest to "empty" while keeping
		// Accept: text/html; non-API GETs still get the sign-in page instead of JSON.
		if d != "empty" {
			return false
		}
	}
	return r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") && strings.Contains(r.Header.Get("Accept"), "text/html")
}

// refuseTailscale: in enforce, a Tailscale-* header on any listener but
// serve.sock is a local process's (way B), and is refused with 400 before
// anything else is looked at. Only tailscaled, through Serve's socket, sets one.
func (f *Front) refuseTailscale(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if httpguard.IsViaLAN(r) || (f.opt.Auth != nil && !httpguard.IsViaServe(r) && f.opt.Auth.Mode(session.WayBrowser) == session.ModeEnforce) {
			for k := range r.Header {
				if strings.HasPrefix(strings.ToLower(k), "tailscale-") {
					refuse(w, r, "this listener does not take Tailscale headers", http.StatusBadRequest)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// browserRules (decision 0030 3.2): before the cookie is looked at, a request
// with an Origin that is not this front's own is refused (a page on another
// site, DNS rebinding), and so is a credentialed /api/ call the browser says
// is cross-site. In enforce a call that changes things must carry the Origin.
func (f *Front) browserRules(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if previewRead(r) {
			// A preview's page and its files are read by a sandboxed frame,
			// which has no origin: its requests say cross-site (and a module
			// script's Origin is "null"). They carry no cookie and change
			// nothing; the 80-bit id in the URL is the key (V0.19, V0.47).
			next.ServeHTTP(w, r)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != originOf(r) {
			refuse(w, r, "this request comes from another origin", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			switch r.Header.Get("Sec-Fetch-Site") {
			case "", "same-origin":
			default:
				refuse(w, r, "this request comes from another site", http.StatusForbidden)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") == "" &&
				(httpguard.IsViaLAN(r) || f.opt.Auth != nil && f.opt.Auth.Mode(session.WayBrowser) == session.ModeEnforce) {
				refuse(w, r, "missing Origin", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// withAuth finds each request's device by its cookie, enrols the owner's
// tailnet node through Serve's socket, applies the browser way's mode, and
// names the caller (decision 0030 3.2).
func (f *Front) withAuth(next http.Handler) http.Handler {
	st := f.opt.Auth
	if st == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/auth/") {
			f.authRoutes(w, r)
			return
		}
		var have string
		if c, err := r.Cookie(session.Cookie); err == nil {
			have = c.Value
		}
		d, ok := st.Lookup(have)
		pending := ok && d.Pending
		if pending {
			ok = false
		}
		enforce := st.Mode(session.WayBrowser) == session.ModeEnforce || httpguard.IsViaLAN(r) // the LAN is never observed
		// V0.one-client-per-device: a page opened from another site or app comes
		// without the cookie, which is SameSite=Strict, also when the browser holds
		// one. Signing it in here would replace that session with a new one, each
		// time. The page opens itself again from this origin instead; that request
		// carries the cookie, or shows that there is none.
		if !ok && have == "" && !exempt(r) && openedFromAnotherSite(r) {
			bounce(w, http.StatusUnauthorized, "Opening Fyr.")
			return
		}
		// V0.one-device-per-browser: a request that is served without a session
		// (another install's probe of /.well-known/fyr, a file of the client) makes
		// no device.
		if !ok && !exempt(r) && httpguard.IsViaServe(r) && f.ownerLogin() != "" && r.Header.Get("Tailscale-User-Login") == f.ownerLogin() {
			if nd, p, refused := f.enrolTailnet(w, r, enforce); refused {
				return
			} else if nd != nil {
				d, ok, pending = nd, !p, p
			}
		} else if ok && httpguard.IsViaServe(r) && d.Node == "" && d.How != session.HowLocal && f.opt.Tailnet != nil {
			// A session with no node (a V0.130 record, a link or a code): it goes under its
			// node's client. One that signed in through the tailnet during observe has its
			// node approved (5.2). A local session's cookie is fyr.localhost's: it is not a
			// browser on the tailnet.
			if d, ok = f.bindNode(r, d, d.How == session.HowTailnet && !enforce); !ok {
				f.refuseBlocked(w, r)
				return
			}
		}
		if ok {
			r = r.WithContext(context.WithValue(r.Context(), deviceKey{}, d))
			r = r.WithContext(principal.With(r.Context(), principal.Principal{Kind: principal.KindDevice, ID: d.Client(), How: principal.How(d.How)}))
			st.Success(session.WayBrowser, d.How)
		} else {
			r = r.WithContext(principal.With(r.Context(), legacy))
			if pending {
				r = r.WithContext(context.WithValue(r.Context(), pendingKey{}, d))
			}
			if !exempt(r) {
				if enforce {
					f.signedOut(w, r, pending, d)
					return
				}
				// Observe (decision 0030 5.1): served the old way, counted.
				st.WouldRefuse(session.WayBrowser)
				f.wouldRefuse(r)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// signedOut answers a request that has no session in enforce mode: the sign-in
// page for a browser navigation, a 401 for everything else.
func (f *Front) signedOut(w http.ResponseWriter, r *http.Request, pending bool, d *session.Device) {
	drain(r)
	w.Header().Set("Cache-Control", "no-store")
	if isDocument(r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(signedOutPage))
		return
	}
	body := map[string]any{"ok": false, "error": "this device is not signed in", "signedOut": true, "pending": pending}
	api.WriteJSON(w, http.StatusUnauthorized, body)
}

// enrolTailnet is serve.sock's door (decision 0030 3.4): whois says which node
// the request came from. refused: the answer is already written.
func (f *Front) enrolTailnet(w http.ResponseWriter, r *http.Request, enforce bool) (d *session.Device, pending, refused bool) {
	st := f.opt.Auth
	agent := BrowserName(r.UserAgent())
	if f.opt.Tailnet == nil { // no tailscaled to ask: the V0.130 way
		token, nd := st.Mint(session.HowTailnet, agent)
		setSession(w, token, true)
		log.Printf("auth: %s signed in through the tailnet as %s", nd.Name, f.ownerLogin())
		return nd, false, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), tailnetLookupTimeout)
	defer cancel()
	node, err := f.opt.Tailnet.Node(ctx, forwardedFor(r))
	switch {
	case err != nil && !enforce:
		// Observe serves the old way when tailscaled cannot say which node it was.
		token, nd := st.Mint(session.HowTailnet, agent)
		setSession(w, token, true)
		log.Printf("auth (observe): %s signed in through the tailnet; whois failed: %v", nd.Name, err)
		return nd, false, false
	case err != nil:
		http.Error(w, "tailscaled could not say which device this is", http.StatusServiceUnavailable)
		return nil, false, true
	case len(node.Tags) > 0 || node.Shared || node.Login != f.ownerLogin():
		// A tagged node, a node shared in from another tailnet, or another
		// user's: never the owner's device through this door.
		http.Error(w, "this node is not the owner's", http.StatusForbidden)
		return nil, false, true
	}
	token, nd, res := st.EnrolTailnet(node.StableID, node.Name, agent, enforce)
	switch res {
	case session.EnrolRefused:
		f.refuseBlocked(w, r)
		return nil, false, true
	case session.EnrolPending:
		setSession(w, token, true)
		log.Printf("auth: %s (%s) waits for approval, code %s", nd.Name, node.Name, nd.Code)
		return nd, true, false
	}
	setSession(w, token, true)
	log.Printf("auth: %s signed in through the tailnet as %s from %s", nd.Name, f.ownerLogin(), node.Name)
	return nd, false, false
}

// openedFromAnotherSite: a navigation another site or app started. The service
// worker sends a page's navigation on with Sec-Fetch-Dest "empty", so a frame's
// is not told apart there; the answer takes no frame (its policy).
func openedFromAnotherSite(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	dest := r.Header.Get("Sec-Fetch-Dest")
	return r.Header.Get("Sec-Fetch-Site") == "cross-site" && r.Header.Get("Sec-Fetch-Mode") == "navigate" && (dest == "document" || dest == "empty" || dest == "")
}

// refuseBlocked answers a client the owner signed out: a 401 that tells an open
// page to reload, and for that page what to do about it.
func (f *Front) refuseBlocked(w http.ResponseWriter, r *http.Request) {
	const msg = "This device was signed out. To use it again, allow it in Settings → Sign-in on a signed-in device, or with fyr device allow on a machine that runs Fyr."
	drain(r)
	w.Header().Set("Cache-Control", "no-store")
	if isDocument(r) {
		http.Error(w, msg, http.StatusForbidden)
		return
	}
	api.WriteJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": msg, "signedOut": true, "blocked": true})
}

// bindNode puts a session under the client of the tailnet node it comes from.
// It stays as it is when that is not a node of the owner's (a guest who got a
// link); such a session is looked up again at most once a minute. ok is false
// when the owner signed that client out.
func (f *Front) bindNode(r *http.Request, d *session.Device, approve bool) (*session.Device, bool) {
	f.refusedMu.Lock()
	if time.Since(f.unboundAt[d.ID]) < time.Minute {
		f.refusedMu.Unlock()
		return d, true
	}
	f.refusedMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), tailnetLookupTimeout)
	defer cancel()
	node, err := f.opt.Tailnet.Node(ctx, forwardedFor(r))
	if err != nil || len(node.Tags) > 0 || node.Shared || node.Login != f.ownerLogin() {
		f.refusedMu.Lock()
		if f.unboundAt == nil {
			f.unboundAt = map[string]time.Time{}
		}
		f.unboundAt[d.ID] = time.Now()
		f.refusedMu.Unlock()
		return d, true
	}
	b, ok := f.opt.Auth.BindNode(d.ID, node.StableID, node.Name, approve)
	return &b, ok
}

// forwardedFor is the address Serve saw the browser at: the first of
// X-Forwarded-For, which tailscaled sets itself on serve.sock.
func forwardedFor(r *http.Request) string {
	v, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	return h
}

func setSession(w http.ResponseWriter, token string, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: session.Cookie, Value: token, Path: "/", HttpOnly: true,
		Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: 400 * 24 * 3600})
}

func cookieOf(r *http.Request) string {
	if c, err := r.Cookie(session.Cookie); err == nil {
		return c.Value
	}
	return ""
}

// wouldRefuse logs, at most once per way in every 10 minutes, a request the
// enforce mode will refuse for want of a session.
func (f *Front) wouldRefuse(r *http.Request) {
	way := "loopback"
	switch {
	case httpguard.IsViaServe(r):
		way = "Serve's socket"
	case r.Header.Get("Tailscale-User-Login") != "":
		way = "a tailnet header over TCP"
	}
	f.refusedMu.Lock()
	defer f.refusedMu.Unlock()
	if f.refusedLast == nil {
		f.refusedLast = map[string]time.Time{}
	}
	if time.Since(f.refusedLast[way]) < 10*time.Minute {
		return
	}
	f.refusedLast[way] = time.Now()
	log.Printf("auth (observe): %s %s from %s has no session; browser enforce will refuse it (run fyr open, or sign in through the tailnet)", r.Method, r.URL.Path, way)
}

// BrowserName names a browser from its User-Agent: "Chrome on Android".
func BrowserName(ua string) string {
	b := "A browser"
	// Decision 0038: the Linux app's window first; it runs on WebKit, so its
	// user agent also says Safari.
	for _, c := range []struct{ key, name string }{{"FyrDesktop/", "The Fyr app"}, {"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(ua, c.key) {
			b = c.name
			break
		}
	}
	for _, c := range []struct{ key, name string }{{"Android", "Android"}, {"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Mac OS X", "macOS"}, {"Windows", "Windows"}, {"Linux", "Linux"}} {
		if strings.Contains(ua, c.key) {
			return b + " on " + c.name
		}
	}
	return b
}

// drain reads what a request that is about to be refused has sent of its body
// (at most 64 KB), so the refusal reaches a proxy that is still writing it
// (Tailscale Serve answers a browser 502 when the host closes first).
func drain(r *http.Request) {
	if r.Body != nil && r.Body != http.NoBody {
		io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
	}
}

// refuse is http.Error after draining the body.
func refuse(w http.ResponseWriter, r *http.Request, msg string, code int) {
	drain(r)
	http.Error(w, msg, code)
}

// ownerLogin is the owner's tailnet login: the config's, else the roster's.
func (f *Front) ownerLogin() string {
	if f.opt.OwnerLogin != "" {
		return f.opt.OwnerLogin
	}
	if f.opt.OwnerFn != nil {
		return f.opt.OwnerFn()
	}
	return ""
}

func (f *Front) ownerSource() string {
	if f.opt.OwnerLogin != "" {
		return "config"
	}
	if f.opt.OwnerFn != nil && f.opt.OwnerFn() != "" {
		return "roster"
	}
	return ""
}
