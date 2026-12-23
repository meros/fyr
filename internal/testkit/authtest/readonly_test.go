package authtest_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/front"
	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/testkit/authtest"
)

// concrete is a mux pattern as a request: its method ("" for a pattern of
// any method) and a path with each wildcard filled in.
func concrete(pat string) (method, path string) {
	method, path, ok := strings.Cut(pat, " ")
	if !ok {
		method, path = "", pat
	}
	path = regexp.MustCompile(`\{[a-z]+\.\.\.\}`).ReplaceAllString(path, "a")
	path = regexp.MustCompile(`\{port\}`).ReplaceAllString(path, "3000")
	path = regexp.MustCompile(`\{seq\}`).ReplaceAllString(path, "1")
	path = regexp.MustCompile(`\{[a-z]+\}`).ReplaceAllString(path, "t_none")
	return method, path
}

// V0.readonly-client (decision 0042 slice 1, rule 2's second test): a phone
// switched to read-only on one install, with the owner socket there, is
// read-only on the other install too. Every write command and every write
// route it sends, to its own host or to the other host over the link, is 403
// and changes no record; it still reads and marks read. A front that does not
// say the phone is read-only is refused by the host, which knows it from the
// roster. Switched back on the other install, it writes again.
func TestAReadOnlyPhoneWritesNothingOnAnyHost(t *testing.T) {
	m := mesh(t, authtest.MeshSpec{Name: "a", UserID: 1}, authtest.MeshSpec{Name: "b", UserID: 1})
	a, b := m.Node("a"), m.Node("b")
	waitOthers(t, a, "b")
	waitOthers(t, b, "a")
	ph, err := m.AddPhone("phone", "100.64.1.51")
	if err != nil {
		t.Fatal(err)
	}
	owner := ownerFronts(t, a)
	waitHost(t, a, owner, "b")
	bKey, _ := identity.Load(b.Fyrd.Data)
	aKey, _ := identity.Load(a.Fyrd.Data)
	tok := signIn(t, a, ph.Serve["a"], androidChrome)
	var id string
	until(t, "a to list the phone", func() bool {
		if ps := stateOf(t, a).phones(); len(ps) == 1 {
			id = ps[0].ID
		}
		return id != ""
	})
	if out, err := a.Fyrd.Fyr("device", "readonly", id, "on"); err != nil || !strings.Contains(out, "read-only on every host") {
		t.Fatalf("fyr device readonly: %v %s", err, out)
	}
	silent := "v=1; kind=device; id=" + id + "; how=tailnet; front=" + aKey.ID()
	cmd := func(n string) string {
		return `{"commandId":"ro-` + n + `","action":"` + n + `","threadId":"t_none","args":{}}`
	}
	until(t, "b's roster to say the phone is read-only", func() bool {
		code, _ := peerDo(t, a, b, "POST", "/api/command", silent, strings.NewReader(cmd("thread.send")))
		return code == 403
	})
	index := func() string {
		// The records a write could change; the rest of the state (load, quota, the
		// clock) moves by itself.
		_, body := peerDo(t, a, b, "GET", "/api/state", "v=1; kind=install; id=front; how=link", nil)
		var st map[string]any
		if err := json.Unmarshal([]byte(body), &st); err != nil {
			t.Fatalf("b's state: %v %.200s", err, body)
		}
		out, _ := json.Marshal([]any{st["threads"], st["projects"], st["goals"], st["projectGroups"], st["hostMarks"]})
		return string(out)
	}
	// V0.readonly-roster-settled: the phone's read-only switch is said before its
	// add (V0.readonly-from-the-start), so b can refuse it while the add is still
	// on its way from a. The count is taken once b holds all a said of devices.
	until(t, "b to hold every device statement a holds", func() bool {
		return deviceStatements(t, b) == deviceStatements(t, a)
	})
	beforeIndex, beforeRoster := index(), deviceStatements(t, b)

	phone := func(method, path, body string) (int, string) {
		r := status(t, ph.Serve["a"].URL, authtest.Request{Method: method, Path: path, Cookie: tok,
			Header: map[string]string{"Origin": "https://" + a.Node.Name + ":7443"}, Body: strings.NewReader(body)})
		return r.Status, string(r.Body)
	}
	locked := func(what string, code int, body string) {
		t.Helper()
		if code != 403 || !strings.Contains(body, `"locked":true`) {
			t.Errorf("%s: %d %.200s (want 403 locked)", what, code, body)
		}
	}
	n := 0
	for kind, c := range access.Kinds() {
		if !c.IsWrite() || strings.HasPrefix(kind, "front.") {
			continue
		}
		n++
		code, body := phone("POST", "/api/h/"+bKey.ID()+"/command", cmd(kind))
		locked(kind+" through a's front to b", code, body)
		code, body = phone("POST", "/api/h/"+aKey.ID()+"/command", cmd(kind))
		locked(kind+" through a's front to a", code, body)
		code, body = peerDo(t, a, b, "POST", "/api/command", silent, strings.NewReader(cmd(kind)))
		locked(kind+" at b from a front that does not say so", code, body)
	}
	if n < 80 {
		t.Fatalf("only %d write kinds walked", n)
	}
	for _, r := range server.Routes().Routes() {
		pat, c := r.Pattern, r.Class
		method, path := concrete(pat)
		if !c.IsWrite() || method == "" {
			continue
		}
		code, body := phone(method, "/api/h/"+bKey.ID()+strings.TrimPrefix(path, "/api"), "{}")
		locked(pat+" through a's front to b", code, body)
		code, body = peerDo(t, a, b, method, path, silent, strings.NewReader("{}"))
		locked(pat+" at b from a front that does not say so", code, body)
	}
	// A change of who is trusted is refused as such: no unlock would help
	// (V0.passkey-unlock, rule 5), so the client opens no unlock sheet for it.
	refused := func(what string, c access.Class, code int, body string) {
		t.Helper()
		if c != access.Trust {
			locked(what, code, body)
		} else if code != 403 || !strings.Contains(body, `"trust":true`) {
			t.Errorf("%s: %d %.200s (want 403 trust)", what, code, body)
		}
	}
	for _, r := range front.Routes().Routes() {
		pat, c := r.Pattern, r.Class
		method, path := concrete(pat)
		if !c.IsWrite() || method == "" {
			continue
		}
		code, body := phone(method, path, "{}")
		refused(pat+" at a", c, code, body)
	}
	for kind, c := range access.Kinds() {
		if c.IsWrite() && strings.HasPrefix(kind, "front.") {
			code, body := phone("POST", "/api/front/command", `{"commandId":"f-`+kind+`","action":"`+kind+`","args":{}}`)
			refused(kind+" at a", c, code, body)
		}
	}
	if got := index(); got != beforeIndex {
		t.Errorf("b's records changed:\n%s\n%s", beforeIndex, got)
	}
	if got := deviceStatements(t, b); got != beforeRoster {
		t.Errorf("b's roster changed: %d statements of devices, %d before", got, beforeRoster)
	}

	// It reads, and changes its own view.
	if code, body := phone("GET", "/api/h/"+bKey.ID()+"/state", ""); code != 200 {
		t.Errorf("a read of b: %d %.200s", code, body)
	}
	if code, body := phone("POST", "/api/h/"+bKey.ID()+"/command", cmd("thread.markSeen")); code == 403 {
		t.Errorf("a read mark at b: %d %.200s", code, body)
	}
	if code, body := phone("GET", "/api/front/state", ""); code != 200 || !strings.Contains(body, `"readOnly":true`) {
		t.Errorf("the front's state does not say read-only: %d %.200s", code, body)
	}

	// Switched back at b, by its owner socket: it writes again everywhere.
	if out, err := b.Fyrd.Fyr("device", "readonly", id, "off"); err != nil {
		t.Fatalf("fyr device readonly off at b: %v %s", err, out)
	}
	until(t, "a to take b's switch back", func() bool {
		code, _ := phone("POST", "/api/h/"+bKey.ID()+"/command", cmd("thread.send"))
		return code != 403
	})
	if code, body := peerDo(t, a, b, "POST", "/api/command", silent, strings.NewReader(cmd("thread.send"))); code == 403 {
		t.Errorf("b still refuses the phone: %d %s", code, body)
	}
}
