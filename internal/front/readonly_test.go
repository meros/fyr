package front

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/session"
)

// V0.readonly-client (decision 0042 3.1, rule 5): the front that holds a
// read-only client's session refuses its writes before it forwards anything,
// by the class of the call, and names it access=read on every hop. It reads,
// changes its own view, and may sign itself out; it may not sign out another
// device, add one, or switch itself back.
func TestTheFrontRefusesAReadOnlyClientsWrites(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var seen []string
	fh := &fakeHost{name: "desk", id: idOne, frames: make(chan string, 16)}
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/state" && r.URL.Path != "/api/stream" {
			mu.Lock()
			seen = append(seen, r.Method+" "+r.URL.Path+" | "+r.Header.Get(principal.Header))
			mu.Unlock()
		}
		fh.serve(w, r)
	}))
	fh.srv = host
	t.Cleanup(func() { host.CloseClientConnections(); host.Close() })
	a, err := session.Open(&memKV{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	phoneTok, phone := a.Mint(session.HowLink, "phone")
	_, laptop := a.Mint(session.HowLink, "laptop")
	f := New(Options{ID: "FRNT-0000-0000-0000", Name: "front", BuildID: "b", Auth: a, Store: &memKV{}, MinBackoff: 50 * time.Millisecond,
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>Fyr</title>")}}}, []HostConfig{{Name: "desk", URL: host.URL}})
	ctx, cancel := context.WithCancel(context.Background())
	go f.Run(ctx)
	fs := httptest.NewServer(f.Handler())
	t.Cleanup(func() { cancel(); fs.Close() })
	hostID := idOne
	send := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, fs.URL+path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: session.Cookie, Value: phoneTok})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Fyr", "1")
		req.Header.Set("Origin", fs.URL)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	eventually(t, "the host online", func() bool {
		_, b := send("GET", "/api/front/state", "")
		return strings.Contains(b, `"online":true`)
	})
	if _, err := a.SetReadOnly(phone.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	h := "/api/h/" + hostID
	refused := map[string][2]string{
		"a message":            {"POST", h + "/command|" + `{"commandId":"c1","action":"thread.send","threadId":"t_1","args":{"text":"x"}}`},
		"a merge":              {"POST", h + "/command|" + `{"commandId":"c2","action":"pr.merge","threadId":"t_1"}`},
		"a root press, bare":   {"POST", h + "/command|" + `{"commandId":"c7","action":"action.run","threadId":"t_1","args":{"on":"thread","action":"run-1","digest":"d"}}`},
		"a command not in it":  {"POST", h + "/command|" + `{"commandId":"c3","action":"thread.someday"}`},
		"a search":             {"POST", h + "/search|" + `{"q":"x"}`},
		"an upload":            {"POST", h + "/attachments|x"},
		"a front command":      {"POST", "/api/front/command|" + `{"commandId":"c4","action":"front.projectAdd","args":{}}`},
		"a forward":            {"POST", "/api/front/forward|" + `{"host":"` + hostID + `","threadId":"t_1","port":3000}`},
		"another's sign-out":   {"POST", "/api/front/auth/revoke|" + `{"ID":"` + laptop.ID + `"}`},
		"adding a device":      {"POST", "/api/front/auth/add|{}"},
		"its own switch":       {"POST", "/api/front/auth/readonly|" + `{"id":"` + phone.Client() + `","on":false}`},
		"pairing an install":   {"POST", "/api/front/peer/invite|{}"},
		"a route nobody knows": {"DELETE", h + "/threads/t_1|"},
	}
	// V0.passkey-unlock: a change of who is trusted is refused as such (403
	// trust): no unlock would help, so the client asks for none.
	trust := map[string]bool{"another's sign-out": true, "adding a device": true, "its own switch": true, "pairing an install": true}
	for what, c := range refused {
		path, body, _ := strings.Cut(c[1], "|")
		want := `"locked":true`
		if trust[what] {
			want = `"trust":true`
		}
		if code, b := send(c[0], path, body); code != http.StatusForbidden || !strings.Contains(b, want) {
			t.Errorf("%s: %d %s (want 403 %s)", what, code, b, want)
		}
	}
	mu.Lock()
	if len(seen) != 0 {
		t.Errorf("a refused write reached the host: %v", seen)
	}
	mu.Unlock()
	if !a.ReadOnly(phone.Client()) || !a.Has(laptop.ID) {
		t.Fatal("a refused write changed a record")
	}
	for what, c := range map[string][2]string{
		"a read":      {"GET", h + "/threads/t_same|"},
		"a read mark": {"POST", h + "/command|" + `{"commandId":"c5","action":"thread.markSeen","threadId":"t_1"}`},
		"presence":    {"POST", "/api/front/presence|" + `{"device":"d1"}`},
		"a focus":     {"POST", h + "/threads/t_same/focus|{}"},
		// V0.root-run (decision 0051 2): a root card's challenge, and its press
		// with the passkey's answer, the one write a locked client may send.
		"a root press, proven": {"POST", h + "/command|" + `{"commandId":"c6","action":"action.run","threadId":"t_1","args":{"on":"thread","action":"run-1","digest":"d","rootToken":"t","assertion":{"id":"a","clientDataJSON":"b","authenticatorData":"c","signature":"d"}}}`},
	} {
		path, body, _ := strings.Cut(c[1], "|")
		if code, b := send(c[0], path, body); code >= 400 {
			t.Errorf("%s: %d %s", what, code, b)
		}
	}
	// The fake host has no root helper route; the front must not refuse it.
	if code, b := send("POST", h+"/threads/t_1/root/begin", `{"on":"thread","action":"run-1","digest":"d"}`); code == http.StatusForbidden {
		t.Errorf("a root challenge: %d %s", code, b)
	}
	mu.Lock()
	for _, s := range seen {
		if !strings.HasSuffix(s, "access=read") {
			t.Errorf("the hop does not say read-only: %s", s)
		}
	}
	if len(seen) < 3 {
		t.Errorf("the reads did not reach the host: %v", seen)
	}
	mu.Unlock()
	if code, b := send("POST", "/api/front/auth/revoke", `{"ID":"`+phone.ID+`"}`); code != 200 {
		t.Errorf("its own sign-out: %d %s", code, b)
	}
	if a.Has(phone.ID) {
		t.Error("it could not sign itself out")
	}
}

// 0042 Amendment 1 (4): a forward's open connections end when the client
// whose request dialed them is switched to read-only; another client's stay.
func TestLockingAClientEndsItsForwards(t *testing.T) {
	t.Parallel()
	f := New(Options{ID: "FRNT-0000-0000-0000", Name: "front", Store: &memKV{}}, nil)
	conn := func(client string) (*streamConn, *io.PipeReader) {
		pr, pw := io.Pipe()
		up, _ := io.Pipe()
		c := &streamConn{r: up, w: pw, cancel: func() {}}
		f.fwConns.add(client, c)
		return c, pr
	}
	_, phoneUp := conn("node:nPHONE")
	_, laptopUp := conn("dev_laptop")
	f.lockForwards("node:nPHONE")
	if _, err := phoneUp.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("the phone's forward is still open: %v", err)
	}
	done := make(chan error, 1)
	go func() { _, err := laptopUp.Read(make([]byte, 1)); done <- err }()
	select {
	case err := <-done:
		t.Errorf("the laptop's forward ended too: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	f.fwConns.mu.Lock()
	n := len(f.fwConns.by)
	f.fwConns.mu.Unlock()
	if n != 1 {
		t.Errorf("%d clients still listed, want the laptop", n)
	}
}
