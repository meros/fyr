package front

import (
	"context"
	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/httpguard"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/qr"
	"github.com/meros/fyr/internal/session"
)

// authRoutes: /auth/once (a one-time link), /auth/code (ask for an approval
// code) and /auth/status (what happened to it).
func (f *Front) authRoutes(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/auth/once":
		f.authOnce(w, r)
	case "/auth/code":
		f.authCode(w, r)
	case "/auth/status":
		f.authStatus(w, r)
	default:
		http.NotFound(w, r)
	}
}

// authOnce: GET is a page that posts the link's token (in the fragment, so
// it is in no log or Referer); POST redeems it for a session.
func (f *Front) authOnce(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Write([]byte(oncePage))
	case http.MethodPost:
		var body struct{ Token string }
		if !api.DecodeBody(w, r, &body, httpguard.SmallBody) {
			return
		}
		token, d, err := f.opt.Auth.Redeem(body.Token, cookieOf(r), BrowserName(r.UserAgent()))
		if err != nil {
			api.Fail(w, http.StatusGone, err.Error())
			return
		}
		if token != "" {
			setSession(w, token, r.TLS != nil || httpguard.IsViaServe(r))
			log.Printf("auth: %s signed in by a link", d.Name)
		}
		api.WriteJSON(w, 200, map[string]any{"ok": true, "device": d.Name})
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
	}
}

// authCode: a browser with no session asks to be let in. It gets a session
// that waits and an 8-character code, valid 5 minutes, which the owner types on
// a signed-in device or to `fyr device approve`. A browser that already waits
// gets its code again.
func (f *Front) authCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	st := f.opt.Auth
	if d, ok := st.Lookup(cookieOf(r)); ok {
		if d.Pending {
			api.WriteJSON(w, 200, codeBody(d))
		} else {
			api.WriteJSON(w, 200, map[string]any{"ok": true, "signedIn": true})
		}
		return
	}
	token, d, err := st.Pending(session.HowCode, BrowserName(r.UserAgent()), "")
	if err != nil {
		api.Fail(w, http.StatusTooManyRequests, err.Error())
		return
	}
	setSession(w, token, r.TLS != nil || httpguard.IsViaServe(r))
	log.Printf("auth: %s asks to be let in, code %s", d.Name, d.Code)
	api.WriteJSON(w, 200, codeBody(d))
}

func codeBody(d *session.Device) map[string]any {
	return map[string]any{"ok": true, "pending": true, "code": d.Code, "until": d.CodeUntil}
}

// authStatus tells a waiting browser whether it was let in.
func (f *Front) authStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	d, ok := f.opt.Auth.Lookup(cookieOf(r))
	switch {
	case !ok:
		api.WriteJSON(w, 200, map[string]any{"state": "none"})
	case d.Pending:
		api.WriteJSON(w, 200, map[string]any{"state": "waiting", "code": d.Code, "until": d.CodeUntil})
	default:
		api.WriteJSON(w, 200, map[string]any{"state": "in"})
	}
}

const oncePage = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta name="theme-color" content="#f9f6f1" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#161412" media="(prefers-color-scheme: dark)">
<title>Fyr</title><style>
body{font:16px/1.5 system-ui,-apple-system,sans-serif;max-width:30em;margin:15vh auto;padding:0 24px;color:#1f1b16;background:#f9f6f1}
p{margin:.75em 0;color:#6e665e}
button{font:500 14px/1 system-ui,-apple-system,sans-serif;margin-top:12px;padding:10px 16px;border:0;border-radius:8px;background:#292420;color:#f9f6f1;cursor:pointer}
button[hidden]{display:none}
@media(prefers-color-scheme:dark){body{color:#eee8e0;background:#161412}p{color:#a39b92}button{background:#f1ebe3;color:#161412}}
</style>
<p id="m">Signing in…</p>
<button id="r" type="button" hidden>Try again</button>
<script>
const t = location.hash.slice(1);
history.replaceState(null, "", "/auth/once");
const m = document.getElementById("m");
const r = document.getElementById("r");
const go = () => {
  if (!t) { m.textContent = "This sign-in link has no token."; return; }
  r.hidden = true;
  m.textContent = "Signing in…";
  fetch("/auth/once", {method: "POST", headers: {"Content-Type": "application/json", "X-Fyr": "1"}, body: JSON.stringify({token: t})})
    .then(res => res.json())
    .then(j => { if (j.ok) location.replace("/"); else m.textContent = j.error || "Sign-in failed."; })
    .catch(() => { m.textContent = "Fyr did not answer."; r.hidden = false; });
};
r.addEventListener("click", go);
go();
</script>`

// signedOutPage is what a browser without a session sees in enforce mode: a
// code to give the owner, and a wait that ends when it is approved. It is
// the whole page: the client is not loaded.
const signedOutPage = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta name="theme-color" content="#f9f6f1" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#161412" media="(prefers-color-scheme: dark)">
<title>Fyr</title>
<style>
body{font:16px/1.5 system-ui,-apple-system,sans-serif;max-width:30em;margin:15vh auto;padding:0 24px;color:#1f1b16;background:#f9f6f1}
h1{font-size:20px;font-weight:600;margin:0 0 12px}
p{line-height:1.5;color:#6e665e;margin:.75em 0}
code{font:13px/1.4 ui-monospace,SFMono-Regular,Menlo,monospace;padding:2px 6px;border-radius:6px;background:#f3eee7;color:#1f1b16}
#c{font:600 2em/1.2 ui-monospace,SFMono-Regular,Menlo,monospace;letter-spacing:.12em;margin:20px 0 12px;color:#1f1b16}
button{font:500 14px/1 system-ui,-apple-system,sans-serif;margin-top:8px;padding:10px 16px;border:0;border-radius:8px;background:#292420;color:#f9f6f1;cursor:pointer}
button[hidden]{display:none}
@media(prefers-color-scheme:dark){body{color:#eee8e0;background:#161412}p{color:#a39b92}code{background:#211e1b;color:#eee8e0}#c{color:#eee8e0}button{background:#f1ebe3;color:#161412}}
</style>
<h1>This device is not signed in</h1>
<p>Approve it from a device that is signed in: Settings → Sign-in, and type this code. Or run <code id="cmd">fyr device approve</code> on the machine that runs Fyr.</p>
<div id="c">…</div><p id="m"></p><button id="r" type="button" hidden>Get a new code</button>
<script>
const post = () => fetch("/auth/code", {method: "POST", headers: {"X-Fyr": "1"}}).then(r => r.json());
const status = () => fetch("/auth/status").then(r => r.json());
const codeEl = document.getElementById("c");
const cmdEl = document.getElementById("cmd");
const msgEl = document.getElementById("m");
const btn = document.getElementById("r");
let until = 0;
let poll = 0;
const show = j => {
  if (j.code) {
    const formatted = j.code.slice(0, 4) + "-" + j.code.slice(4);
    codeEl.textContent = formatted;
    cmdEl.textContent = "fyr device approve " + formatted;
    until = Date.parse(j.until);
    btn.hidden = true;
  }
};
const startPoll = () => {
  clearInterval(poll);
  poll = setInterval(() => status().then(j => {
    if (j.state === "in") { clearInterval(poll); location.replace("/"); }
    else if (j.state === "waiting") show(j);
    else if (until && Date.now() > until) {
      clearInterval(poll);
      msgEl.textContent = "The code ended.";
      btn.textContent = "Get a new code";
      btn.hidden = false;
    }
  }).catch(() => {}), 2000);
};
const requestCode = () => {
  btn.hidden = true;
  msgEl.textContent = "";
  codeEl.textContent = "…";
  cmdEl.textContent = "fyr device approve";
  until = 0;
  post().then(j => {
    if (j.signedIn) location.replace("/");
    else if (j.error) { codeEl.textContent = "—"; msgEl.textContent = j.error; btn.textContent = "Try again"; btn.hidden = false; }
    else { show(j); startPoll(); }
  }).catch(() => {
    codeEl.textContent = "—";
    msgEl.textContent = "Fyr did not answer.";
    btn.textContent = "Try again";
    btn.hidden = false;
  });
};
btn.addEventListener("click", requestCode);
requestCode();
</script>`

// oneTimeLink makes a one-time link for a device added by by ("" for the owner
// socket) with its QR code as text and as an image.
func (f *Front) oneTimeLink(link func(string) string, how, name, by string, ttl time.Duration) map[string]any {
	u := link(f.opt.Auth.OnceFor(how, name, by, ttl))
	out := map[string]any{"url": u, "expires": time.Now().Add(ttl).UTC()}
	if m, err := qr.Encode(u); err == nil {
		out["qr"], out["svg"] = m.Text(), m.SVG()
	}
	return out
}

// authState is the view of Settings → Devices and `fyr auth status`.
func (f *Front) authState() AuthState {
	st := f.opt.Auth
	audit := st.Audit()
	if len(audit) > 20 {
		audit = audit[len(audit)-20:]
	}
	return AuthState{Devices: st.List(), Blocked: st.Blocked(), Audit: audit,
		OwnerLogin: f.ownerLogin(), OwnerSource: f.ownerSource()}
}

const notBlocked = "no such signed-out device"

// signInFirst is the refusal of a browser's call that needs a session.
const signInFirst = "sign in first: run fyr open on the machine that runs Fyr"

// AuthState is GET /api/front/auth/state (Settings → Sign-in): the clients
// signed in on this install and the others, with the devices that wait; the
// ones that were signed out and can be allowed again; the newest audit lines
// and who the owner is; You is the client that asks, when it is
// signed in.
type AuthState struct {
	Devices []session.DeviceView `json:"devices"`
	// Blocked are the signed-out clients that can be allowed again.
	Blocked     []session.BlockedView `json:"blocked"`
	Audit       []session.Audit       `json:"audit"`
	OwnerLogin  string                `json:"ownerLogin"`
	OwnerSource string                `json:"ownerSource"`
	You         string                `json:"you,omitempty"`
	// Root is the asking client's Run as root keys and whether this
	// machine has the helper (V0.root-key).
	Root *RootState `json:"root,omitempty"`
}

// authAPI is Settings → Sign-in (desktop and phone): the browser's calls
// that need a signed-in device; trust-widening ones (approve, allow, add)
// need the passkey step-up. The device operations are deviceOps, mounted
// here with the browser's guard.
func (f *Front) authAPI(mux *access.Mux) {
	st := f.opt.Auth
	if st == nil {
		return
	}
	need := func(w http.ResponseWriter, r *http.Request) (principal.Principal, bool) {
		p, ok := signedIn(r)
		if !ok {
			api.Fail(w, http.StatusForbidden, signInFirst)
		}
		return p, ok
	}
	mux.HandleFunc("GET /api/front/auth/state", access.Read, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := signedIn(r); !ok {
			f.signedOut(w, r, false, nil)
			return
		}
		s := f.authState()
		if p, ok := signedIn(r); ok {
			s.You = p.ID
			rs := f.rootState(p.ID, false)
			s.Root = &rs
		}
		api.WriteJSON(w, 200, s)
	})
	wide := func(w http.ResponseWriter, r *http.Request) (principal.Principal, bool) { // trust-widening: a passkey confirmed it (V0.passkey-step-up)
		p, ok := need(w, r)
		if !ok {
			return p, false
		}
		return p, f.stepUp(w, r)
	}
	for _, op := range deviceOps { // each changes who is trusted
		if _, p := op.paths(); p != "" {
			mux.HandleFunc("POST "+p, access.Trust, op.browserHandler(f, need, wide))
		}
	}
	mux.HandleFunc("POST /api/front/auth/deny", access.Trust, guarded(need, api.Handle(httpguard.SmallBody, api.ShapeFail,
		func(r *http.Request, b struct{ ID string }) (map[string]any, error) {
			p, _ := signedIn(r)
			return map[string]any{"ok": st.Deny(b.ID, "device:"+p.ID)}, nil
		})))
	f.passkeyAPI(mux, need) // V0.passkey-unlock
	f.rootKeyAPI(mux, need) // V0.root-key
}

// guarded is h once guard let the call through; guard answers a refusal itself.
func guarded(guard browserGuard, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := guard(w, r); ok {
			h(w, r)
		}
	}
}

// streams tracks each signed-in client's open streams, so a sign-out closes them.
type streams struct {
	mu sync.Mutex
	by map[string]map[int]context.CancelFunc
	n  int
}

func (s *streams) add(device string, cancel context.CancelFunc) (remove func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.by == nil {
		s.by = map[string]map[int]context.CancelFunc{}
	}
	if s.by[device] == nil {
		s.by[device] = map[int]context.CancelFunc{}
	}
	s.n++
	id := s.n
	s.by[device][id] = cancel
	return func() { s.mu.Lock(); delete(s.by[device], id); s.mu.Unlock() }
}

func (s *streams) close(device string) {
	s.mu.Lock()
	cs := s.by[device]
	delete(s.by, device)
	s.mu.Unlock()
	for _, c := range cs {
		c()
	}
}

// watchAuth wires what a revoke ends beyond the session: the device's open
// streams and its push subscriptions (decision 0030 3.4), and drops the
// tailnet sessions no request came back with (every 10 minutes and at the start).
func (f *Front) watchAuth(ctx context.Context) {
	st := f.opt.Auth
	if st == nil {
		return
	}
	f.watchUnlock() // V0.passkey-unlock
	st.OnReadOnly(func(c session.ClientRef, on bool) {
		if on { // 0042 Amendment 1 (4): its forwards end
			f.lockForwards(c.ID)
		}
		// Its streams end, so its pages read the front's state again and show the
		// lock mark (or drop it) where they are: a reconnect, not a reload.
		f.streams.close(c.ID)
	})
	st.OnRevoke(func(g session.Gone) {
		for _, c := range g.Clients {
			f.streams.close(c.ID)
			f.notes.dropSubs(c.ID)
		}
		for _, id := range g.Sessions { // what it opened or subscribed before it was known as its node's client
			f.streams.close(id)
			f.notes.dropSubs(id)
		}
		if len(g.RootKeys) > 0 { // V0.root-run: out of every root helper this front reaches (0051 3)
			go f.forgetRootKeysEverywhere(g.RootKeys)
		}
	})
	tick := func() {
		defer f.authTicks.Add(1)
		st.DropUnused()
	}
	tick()
	t := time.NewTicker(f.authEvery())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}

func (f *Front) authEvery() time.Duration {
	if f.opt.AuthTick > 0 {
		return f.opt.AuthTick
	}
	return 10 * time.Minute
}
