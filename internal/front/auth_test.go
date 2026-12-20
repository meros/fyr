package front

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/meros/fyr/internal/httpguard"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/stream"
)

type kv map[string]string

func (k kv) GetKV(key string) (string, error) { return k[key], nil }
func (k kv) SetKV(key, v string) error        { k[key] = v; return nil }

func authFront(t *testing.T) (*Front, *session.Store) {
	st, err := session.Open(kv{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := newHost(t, "desk")
	f := New(Options{Name: "desk", BuildID: "b", OwnerLogin: "me@example.com", Auth: st,
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>Fyr</title>")}}, MinBackoff: 50 * time.Millisecond},
		[]HostConfig{{Name: "desk", URL: h.hs.URL}})
	ctx, cancel := context.WithCancel(context.Background())
	go f.Run(ctx)
	t.Cleanup(cancel)
	return f, st
}

func sessionCookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == session.Cookie {
			return c
		}
	}
	return nil
}

func serveOne(h http.Handler, r *http.Request) *http.Response {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Result()
}

// SPEC V0.130 (2): the owner socket's one-time link, opened on
// fyr.localhost, sets an HttpOnly, SameSite=Strict session once.
func TestV130OnceLinkSetsTheSession(t *testing.T) {
	t.Parallel()
	f, st := authFront(t)
	h := f.Handler()
	// The owner socket hands out the link.
	r := httptest.NewRequest("POST", "http://owner/session/once", nil)
	resp := serveOne(f.OwnerHandler("http://fyr.localhost:7777"), r)
	var got struct{ URL string }
	json.NewDecoder(resp.Body).Decode(&got)
	pre := "http://fyr.localhost:7777/auth/once#"
	if resp.StatusCode != 200 || !strings.HasPrefix(got.URL, pre) {
		t.Fatalf("owner socket: %d %q", resp.StatusCode, got.URL)
	}
	tok := strings.TrimPrefix(got.URL, pre)

	page := serveOne(h, httptest.NewRequest("GET", "http://fyr.localhost:7777/auth/once", nil))
	if page.StatusCode != 200 || !strings.Contains(page.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("the page: %d", page.StatusCode)
	}
	post := func() *http.Response {
		r := httptest.NewRequest("POST", "http://fyr.localhost:7777/auth/once", bytes.NewBufferString(`{"token":"`+tok+`"}`))
		r.Header.Set("X-Fyr", "1")
		r.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Chrome/140.0")
		return serveOne(h, r)
	}
	resp = post()
	c := sessionCookie(resp)
	if resp.StatusCode != 200 || c == nil || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Fatalf("redeem: %d %+v", resp.StatusCode, c)
	}
	if d, ok := st.Lookup(c.Value); !ok || d.How != session.HowLocal || !strings.HasPrefix(d.Name, "Chrome on Linux") {
		t.Fatalf("device %+v", d)
	}
	if again := post(); again.StatusCode != http.StatusGone || sessionCookie(again) != nil {
		t.Fatalf("a used link: %d", again.StatusCode)
	}
}

// SPEC V0.130 (3): through Serve's socket the owner's login mints a tailnet
// session (Secure: the browser is on HTTPS); with it, no second one.
func TestV130ServeSocketMintsATailnetSession(t *testing.T) {
	t.Parallel()
	f, st := authFront(t)
	h := httpguard.ViaServe(f.Handler())
	req := func(c *http.Cookie) *http.Request {
		r := httptest.NewRequest("GET", "http://desk.tail.ts.net/api/front/state", nil)
		r.Host = "desk.tail.ts.net"
		r.Header.Set("Tailscale-User-Login", "me@example.com")
		r.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 15; Pixel 9) Chrome/140.0 Mobile")
		if c != nil {
			r.AddCookie(c)
		}
		return r
	}
	resp := serveOne(h, req(nil))
	c := sessionCookie(resp)
	if resp.StatusCode != 200 || c == nil || !c.Secure || !c.HttpOnly {
		t.Fatalf("serve: %d %+v", resp.StatusCode, c)
	}
	if d, ok := st.Lookup(c.Value); !ok || d.How != session.HowTailnet || !strings.HasPrefix(d.Name, "Chrome on Android") {
		t.Fatalf("device %+v", d)
	}
	if again := serveOne(h, req(c)); sessionCookie(again) != nil || len(st.Devices()) != 1 {
		t.Fatalf("a second session for a browser that has one (%d devices)", len(st.Devices()))
	}
}

// V0.one-device-per-browser (1), (2): another install's probe of
// /.well-known/fyr and a file of the client make no device; the requests a page
// sends together without a cookie make one.
func TestServeSocketMakesOneDevicePerBrowser(t *testing.T) {
	t.Parallel()
	f, st := authFront(t)
	h := httpguard.ViaServe(f.Handler())
	get := func(path, agent string) *http.Response {
		r := httptest.NewRequest("GET", "http://desk.tail.ts.net"+path, nil)
		r.Host = "desk.tail.ts.net"
		r.Header.Set("Tailscale-User-Login", "me@example.com")
		r.Header.Set("User-Agent", agent)
		return serveOne(h, r)
	}
	for i := 0; i < 5; i++ {
		for _, p := range []string{"/.well-known/fyr", "/assets/app.js"} {
			if resp := get(p, "Go-http-client/2.0"); sessionCookie(resp) != nil {
				t.Fatalf("%s set a session", p)
			}
		}
	}
	if n := len(st.Devices()); n != 0 {
		t.Fatalf("%d devices from requests that need no session", n)
	}
	// Without tailscaled (this front) the node is unknown: each such request
	// still gets its own session, as before.
	if resp := get("/api/front/state", "Go-http-client/2.0"); resp.StatusCode != 200 || sessionCookie(resp) == nil {
		t.Fatalf("an API request through Serve: %d", resp.StatusCode)
	}
}

// SPEC V0.130 (3), (5): the same header over TCP mints nothing, and is refused
// (V0.observe-gone).
func TestV130HeaderOverTCPMintsNothing(t *testing.T) {
	t.Parallel()
	f, st := authFront(t)
	r := httptest.NewRequest("GET", "http://desk.tail.ts.net/api/front/state", nil)
	r.Host = "desk.tail.ts.net"
	r.Header.Set("Tailscale-User-Login", "me@example.com")
	resp := serveOne(f.Handler(), r)
	if resp.StatusCode != 400 || sessionCookie(resp) != nil || len(st.Devices()) != 0 {
		t.Fatalf("tcp header: %d, %d devices", resp.StatusCode, len(st.Devices()))
	}
}

// SPEC V0.130 (4): fyr.localhost is a loopback name for the guard: a request
// there reaches the sign-in check (401), not the guard's 403.
func TestV130FyrLocalhostPassesTheGuard(t *testing.T) {
	t.Parallel()
	f, _ := authFront(t)
	resp := serveOne(f.Handler(), httptest.NewRequest("GET", "http://fyr.localhost:7777/api/front/state", nil))
	var b struct{ SignedOut bool }
	json.NewDecoder(resp.Body).Decode(&b)
	if resp.StatusCode != 401 || !b.SignedOut {
		t.Fatalf("fyr.localhost: %d %+v", resp.StatusCode, b)
	}
}

func TestSignInPagesHaveDarkModeUpdatedCopyAndRetry(t *testing.T) {
	t.Parallel()
	for name, page := range map[string]string{"oncePage": oncePage, "signedOutPage": signedOutPage} {
		for _, want := range []string{"#f9f6f1", "#161412", "prefers-color-scheme:dark", "color-scheme"} {
			if !strings.Contains(page, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
	if strings.Contains(signedOutPage, "Settings, Devices, Approve") {
		t.Error("signedOutPage still has stale Settings, Devices, Approve copy")
	}
	for _, want := range []string{"Settings → Sign-in", `id="cmd"`, `"fyr device approve " + formatted`, ".catch(", "Get a new code"} {
		if !strings.Contains(signedOutPage, want) {
			t.Errorf("signedOutPage missing %q", want)
		}
	}
}

// V0.sw-navigate-fetch: the front returns the HTML signed-out page for navigations
// and for older service workers that stripped Sec-Fetch-Dest to "empty" while
// keeping Accept: text/html on a non-API GET, and JSON 401 for API or non-HTML fetches.
func TestSignedOutHTMLVsJSON(t *testing.T) {
	t.Parallel()
	f, _ := authFront(t)
	h := f.Handler()
	cases := []struct {
		name     string
		method   string
		path     string
		headers  map[string]string
		wantHTML bool
	}{
		{
			name:     "browser navigation",
			method:   "GET",
			path:     "/",
			headers:  map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document", "Accept": "text/html,application/xhtml+xml"},
			wantHTML: true,
		},
		{
			name:     "older SW navigation refetch with empty dest and html accept",
			method:   "GET",
			path:     "/",
			headers:  map[string]string{"Sec-Fetch-Mode": "same-origin", "Sec-Fetch-Dest": "empty", "Accept": "text/html,application/xhtml+xml"},
			wantHTML: true,
		},
		{
			name:     "API fetch with json accept",
			method:   "GET",
			path:     "/api/front/state",
			headers:  map[string]string{"Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty", "Accept": "application/json"},
			wantHTML: false,
		},
		{
			name:     "API fetch even with html accept",
			method:   "GET",
			path:     "/api/front/state",
			headers:  map[string]string{"Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty", "Accept": "text/html"},
			wantHTML: false,
		},
		{
			name:     "non-API fetch without html accept",
			method:   "GET",
			path:     "/",
			headers:  map[string]string{"Sec-Fetch-Mode": "same-origin", "Sec-Fetch-Dest": "empty", "Accept": "*/*"},
			wantHTML: false,
		},
		{
			name:     "subresource dest with html accept",
			method:   "GET",
			path:     "/",
			headers:  map[string]string{"Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "script", "Accept": "text/html"},
			wantHTML: false,
		},
		{
			name:     "POST with empty dest and html accept",
			method:   "POST",
			path:     "/",
			headers:  map[string]string{"Origin": "http://fyr.localhost:7777", "X-Fyr": "1", "Sec-Fetch-Dest": "empty", "Accept": "text/html"},
			wantHTML: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "http://fyr.localhost:7777"+tc.path, nil)
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
			resp := serveOne(h, r)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", resp.StatusCode)
			}
			ct := resp.Header.Get("Content-Type")
			var buf bytes.Buffer
			buf.ReadFrom(resp.Body)
			body := buf.String()
			if tc.wantHTML {
				if !strings.Contains(ct, "text/html") || !strings.Contains(body, "This device is not signed in") {
					t.Fatalf("got Content-Type=%q body=%.120q, want HTML sign-in page", ct, body)
				}
			} else {
				if !strings.Contains(ct, "application/json") || !strings.Contains(body, `"signedOut":true`) {
					t.Fatalf("got Content-Type=%q body=%.120q, want JSON signedOut", ct, body)
				}
			}
		})
	}
}

// V0.revoke-stream-toctou: if a device is revoked between withAuth's Lookup and
// serveStream's streams.add, serveStream refuses it instead of leaving an open
// stream behind.
func TestServeStreamRefusesRevokedAfterAuth(t *testing.T) {
	t.Parallel()
	f, st := authFront(t)
	_, d := st.Mint(session.HowLink, "Chrome on Linux")
	st.Revoke(d.ID, "owner.sock")

	r := httptest.NewRequest("GET", "http://fyr.localhost:7777/api/front/stream", nil)
	r = r.WithContext(principal.With(r.Context(), principal.Principal{Kind: principal.KindDevice, ID: d.ID, How: principal.How(d.How)}))
	w := httptest.NewRecorder()
	f.serveStream(stream.NewHub())(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked stream after auth: got %d, want 401", w.Code)
	}
}
