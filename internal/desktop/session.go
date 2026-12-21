package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/meros/fyr/internal/session"
)

// V0.app-session-at-start: the app has a session before its first page, and
// does not wait for a 401 to learn that it has none (an install that observes
// answers no 401, so the app ran there without a session for ever).

// sessionWait bounds the whole question, so a fyrd that hangs does not hold
// the window's page back for long.
const sessionWait = 4 * time.Second

// Session makes sure the app is signed in at origin. have is the session
// cookie the window holds ("" for none). It returns a new cookie when fyrd
// does not know have, and "" when have works. An error means it could not
// tell or could not sign in: the window then loads as it is, and a 401 or a
// failed load takes the ways they had before.
func (o Owner) Session(origin, have, agent string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sessionWait)
	defer cancel()
	c := &http.Client{Transport: loopbackTransport()}
	call := func(method, path string, body []byte) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Fyr", "1")
		req.Header.Set("User-Agent", agent) // names the device in Settings
		if have != "" {
			req.AddCookie(&http.Cookie{Name: session.Cookie, Value: have})
		}
		return c.Do(req)
	}
	resp, err := call("GET", "/auth/status", nil)
	if err != nil {
		return "", err
	}
	var st struct{ State string }
	err = json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	switch {
	case err != nil || resp.StatusCode != 200 || st.State == "":
		return "", fmt.Errorf("%s/auth/status: %s", origin, resp.Status)
	case st.State == "in":
		return "", nil
	}
	link, err := o.Once()
	if err != nil {
		return "", err
	}
	if OriginOf(link) != origin {
		return "", fmt.Errorf("fyrd is at %s now, not at %s", OriginOf(link), origin)
	}
	_, token, _ := strings.Cut(link, "#")
	body, _ := json.Marshal(map[string]string{"token": token})
	if resp, err = call("POST", "/auth/once", body); err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 {
		for _, ck := range resp.Cookies() {
			if ck.Name == session.Cookie && ck.Value != "" {
				return ck.Value, nil
			}
		}
	}
	return "", errors.New("the one-time link gave no session: " + resp.Status)
}

// loopbackTransport dials a *.localhost name on loopback itself, as Chromium
// does (not every resolver knows those names), and uses no proxy: the request
// carries the owner's token.
func loopbackTransport() *http.Transport {
	return &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if h, port, err := net.SplitHostPort(addr); err == nil && strings.HasSuffix(h, ".localhost") {
			addr = net.JoinHostPort("localhost", port)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
}

// ensureSession gives the window its session before its first page loads.
// next is that page: a one-time link signs the window in by itself.
func (w *Chrome) ensureSession(c *cdpConn, sid, ua, next string) {
	o := w.origin()
	if w.Session == nil || o == "" {
		return
	}
	if u, err := url.Parse(next); err == nil && strings.HasPrefix(u.Path, "/auth/") {
		return
	}
	var jar struct {
		Cookies []struct{ Name, Value string } `json:"cookies"`
	}
	if err := c.call(sid, "Network.getCookies", map[string]any{"urls": []string{o + "/"}}, &jar); err != nil {
		return
	}
	have := ""
	for _, ck := range jar.Cookies {
		if ck.Name == session.Cookie {
			have = ck.Value
		}
	}
	if ua == "" {
		ua = "Mozilla/5.0 (X11; Linux x86_64) FyrDesktop/linux"
	}
	cookie, err := w.Session(have, ua)
	if err != nil {
		log.Printf("fyr-desktop: sign in at start: %v", err)
		return
	}
	if cookie == "" {
		return
	}
	// As the front sets it (internal/front/authmw.go setSession).
	if err := c.call(sid, "Network.setCookie", map[string]any{"name": session.Cookie, "value": cookie, "url": o + "/", "path": "/",
		"httpOnly": true, "secure": strings.HasPrefix(o, "https://"), "sameSite": "Strict", "expires": time.Now().Add(400 * 24 * time.Hour).Unix()}, nil); err != nil {
		log.Printf("fyr-desktop: keep the session: %v", err)
	}
}

// sessionCookie is the session's cookie name, for code where a CDP session id
// named session hides the package.
const sessionCookie = session.Cookie
