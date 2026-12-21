package authtest_test

// V0.one-client-per-device: a phone is one entry however many sessions it has,
// and signing it out on one install ends it on every install.

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/testkit/authtest"
)

const (
	androidChrome  = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 Chrome/143.0.0.0 Mobile Safari/537.36"
	androidFirefox = "Mozilla/5.0 (Android 15; Mobile; rv:145.0) Gecko/145.0 Firefox/145.0"
)

type clientRow struct {
	ID, Name, Agent, Node string
	Count                 int
	Hosts                 []string
	Pending               bool
}

type authView struct {
	Devices []clientRow
	Blocked []clientRow
}

func (v authView) phones() (out []clientRow) {
	for _, d := range v.Devices {
		if d.Name == "phone" || strings.Contains(d.Name, "Android") {
			out = append(out, d)
		}
	}
	return out
}

func stateOf(t *testing.T, n *authtest.MeshNode) authView {
	t.Helper()
	out, err := n.Fyrd.OwnerCall("GET", "/auth/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	var v authView
	json.Unmarshal(b, &v)
	return v
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out: " + what)
		}
	}
}

// deviceStatements counts what an install's roster on disk says of devices.
func deviceStatements(t *testing.T, n *authtest.MeshNode) (c int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(n.Fyrd.Data, "roster.json"))
	if err != nil {
		t.Fatal(err)
	}
	var l []struct{ Kind string }
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	for _, s := range l {
		if strings.HasPrefix(s.Kind, "device-") || strings.HasPrefix(s.Kind, "client-") {
			c++
		}
	}
	return c
}

// signIn opens the phone's browser at an install with no cookie, and uses the
// session it gets. A node the install has not approved waits (a new install
// enforces, V0.app-session-at-start): the owner approves its code at n, as
// from the shell.
func signIn(t *testing.T, n *authtest.MeshNode, s *authtest.Serve, agent string) string {
	t.Helper()
	r := status(t, s.URL, authtest.Request{Path: "/api/front/state", Header: map[string]string{"User-Agent": agent}})
	if r.Session() == "" || r.Status != 200 && r.Status != 401 {
		t.Fatalf("the phone's sign-in: %d %s", r.Status, r.Body)
	}
	c := r.Session()
	if r.Status == 401 {
		st := status(t, s.URL, authtest.Request{Path: "/auth/status", Cookie: c})
		var sb struct{ State, Code string }
		json.Unmarshal(st.Body, &sb)
		if sb.State != "waiting" || sb.Code == "" {
			t.Fatalf("the phone waits without a code: %s", st.Body)
		}
		if out, err := n.Fyrd.Fyr("device", "approve", sb.Code); err != nil {
			t.Fatalf("fyr device approve: %v %s", err, out)
		}
	}
	if r := status(t, s.URL, authtest.Request{Path: "/api/front/state", Cookie: c}); r.Status != 200 {
		t.Fatalf("the phone's session: %d", r.Status)
	}
	return c
}

func TestSigningOutAPhoneEndsItOnEveryInstall(t *testing.T) {
	m := mesh(t, authtest.MeshSpec{Name: "a", UserID: 1}, authtest.MeshSpec{Name: "b", UserID: 1})
	a, b := m.Node("a"), m.Node("b")
	waitOthers(t, a, "b")
	waitOthers(t, b, "a")
	ph, err := m.AddPhone("phone", "100.64.1.50")
	if err != nil {
		t.Fatal(err)
	}
	owner := ownerFronts(t, b) // the owner's computer, signed in at b
	until(t, "a to learn the owner's computer", func() bool { return len(stateOf(t, a).Devices) == 1 })

	// Two browsers of one phone at a: one entry, and nothing new in the roster.
	a1 := signIn(t, a, ph.Serve["a"], androidChrome)
	before := deviceStatements(t, a)
	a2 := signIn(t, a, ph.Serve["a"], androidFirefox)
	if a1 == a2 {
		t.Fatal("the fixture needs two sessions")
	}
	if got := deviceStatements(t, a); got != before {
		t.Errorf("a second session of one phone wrote to the roster: %d statements, then %d", before, got)
	}
	if ps := stateOf(t, a).phones(); len(ps) != 1 || ps[0].Name != "phone" || ps[0].Count != 2 {
		t.Fatalf("a lists the phone as %+v (want one entry, two sessions)", ps)
	}
	// b, where the phone never was, lists it too, and says where it is signed in.
	until(t, "b to list the phone", func() bool { return len(stateOf(t, b).phones()) > 0 })
	if ps := stateOf(t, b).phones(); len(ps) != 1 || strings.Join(ps[0].Hosts, ",") != "a" {
		t.Fatalf("b lists the phone as %+v (want one entry, signed in on a)", ps)
	}
	b1 := signIn(t, b, ph.Serve["b"], androidChrome)
	if ps := stateOf(t, b).phones(); len(ps) != 1 || ps[0].Count != 1 {
		t.Fatalf("b lists the phone as %+v", ps)
	}

	for _, n := range []*authtest.MeshNode{a, b} {
		if err := n.Fyrd.SetMode("browser", "enforce"); err != nil {
			t.Fatal(err)
		}
	}
	// A stream the phone has open at a.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ph.Serve["a"].URL+"/api/front/stream", nil)
	req.AddCookie(&http.Cookie{Name: session.Cookie, Value: a1})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rd := bufio.NewReader(resp.Body)
	if line, _ := rd.ReadString('\n'); !strings.HasPrefix(line, "event: hello") {
		t.Fatalf("stream: %q", line)
	}
	closed := make(chan struct{})
	go func() {
		for {
			if _, err := rd.ReadString('\n'); err != nil {
				close(closed)
				return
			}
		}
	}()

	// Sign it out at b.
	id := stateOf(t, b).phones()[0].ID
	r := status(t, b.Fyrd.URL(), authtest.Request{Method: "POST", Path: "/api/front/auth/revoke", Cookie: owner,
		Header: map[string]string{"Origin": b.Fyrd.URL()}, Body: strings.NewReader(`{"id":"` + id + `"}`)})
	if r.Status != 200 || !strings.Contains(string(r.Body), `"ok":true`) {
		t.Fatalf("sign out: %d %s", r.Status, r.Body)
	}
	select {
	case <-closed:
	case <-time.After(30 * time.Second):
		t.Fatal("the phone's stream at a stayed open after it was signed out at b")
	}
	// A dead session, or none, gets nothing anywhere, and no new session.
	for name, c := range map[string]struct{ serve, cookie string }{
		"a, first session": {"a", a1}, "a, second session": {"a", a2}, "a, no session": {"a", ""}, "b, its session": {"b", b1}, "b, no session": {"b", ""},
	} {
		r := status(t, ph.Serve[c.serve].URL, authtest.Request{Path: "/api/front/state", Cookie: c.cookie})
		if r.Status != 401 || r.Session() != "" || !strings.Contains(string(r.Body), `"signedOut":true`) {
			t.Errorf("%s after the sign-out: %d %s", name, r.Status, r.Body)
		}
	}
	// A host refuses the client whichever front speaks for it.
	if got := peerCall(t, b, a, "/api/profiles", "v=1; kind=device; id="+id+"; how=tailnet"); got != 401 {
		t.Errorf("the phone over the link to a: %d (want 401)", got)
	}
	for _, n := range []*authtest.MeshNode{a, b} {
		if v := stateOf(t, n); len(v.phones()) != 0 || len(v.Blocked) != 1 || v.Blocked[0].ID != id {
			t.Errorf("%s after the sign-out: %+v", n.Name, v)
		}
	}

	// Allow it again, at the other install this time: it signs in on both.
	if out, err := a.Fyrd.Fyr("device", "allow", id); err != nil || !strings.Contains(out, "may sign in") {
		t.Fatalf("fyr device allow: %v %s", err, out)
	}
	for _, at := range []string{"a", "b"} {
		until(t, "the phone to sign in again at "+at, func() bool {
			r := status(t, ph.Serve[at].URL, authtest.Request{Path: "/api/front/state"})
			return r.Status == 200 && r.Session() != ""
		})
	}
	if r := status(t, a.Fyrd.URL(), authtest.Request{Path: "/api/front/state", Cookie: a1}); r.Status != 401 {
		t.Errorf("an old session came back to life: %d", r.Status)
	}
}

// The cause of a phone's many sessions: a page opened from another site or app
// arrives without the SameSite=Strict cookie. It must not cost the browser the
// session it holds: the page opens itself again, and only then is a browser
// that has no session signed in.
func TestAPageOpenedFromAnotherSiteKeepsTheSession(t *testing.T) {
	l := live(t)
	for name, dest := range map[string]string{"a page": "document", "a page through the service worker": "empty"} {
		r := status(t, l.Phones.URL, authtest.Request{Path: "/?open=x", Header: map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": dest, "Accept": "text/html"}})
		if r.Session() != "" {
			t.Errorf("%s: the browser's session was replaced", name)
		}
		// Not a 2xx: the service worker would keep it as the app's page.
		if !strings.Contains(string(r.Body), "location.replace") || r.Status != 401 {
			t.Errorf("%s: %d %.100s (want the page that opens itself again)", name, r.Status, r.Body)
		}
	}
	// The second arrival says same-origin: with no cookie it signs in as before.
	if r := status(t, l.Phones.URL, authtest.Request{Path: "/api/front/state", Header: map[string]string{"Sec-Fetch-Site": "same-origin"}}); r.Status != 200 || r.Session() == "" {
		t.Errorf("a browser with no session, same-origin: %d", r.Status)
	}
	// Nothing else from another site gets in.
	if r := status(t, l.Phones.URL, authtest.Request{Path: "/api/front/state", Cookie: l.Tailnet, Header: map[string]string{"Sec-Fetch-Site": "cross-site"}}); r.Status != 403 {
		t.Errorf("a cross-site API call: %d (want 403)", r.Status)
	}
}
