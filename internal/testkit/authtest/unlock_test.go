package authtest_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/testkit/authtest"
	"github.com/meros/fyr/internal/webauthn/softkey"
)

// V0.passkey-unlock (decision 0042 slice 2): a new phone starts read-only
// (V0.readonly-default) and sets up a passkey in the window its approval opened, and unlocks writes for
// 5 minutes on every host, through its front and over the link. It never
// changes who is trusted, unlocked or not; every write in the window is in
// the audit trail; an assertion is good once; Lock ends the window; five
// failed unlocks lock the unlock.
func TestAPasskeyUnlocksAReadOnlyPhoneOnEveryHost(t *testing.T) {
	m := mesh(t, authtest.MeshSpec{Name: "a", UserID: 1}, authtest.MeshSpec{Name: "b", UserID: 1})
	a, b := m.Node("a"), m.Node("b")
	waitOthers(t, a, "b")
	waitOthers(t, b, "a")
	ph, err := m.AddPhone("phone", "100.64.1.52")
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
	origin := "https://" + a.Node.Name + ":7443"
	phone := func(method, path, body string) (int, string) {
		r := status(t, ph.Serve["a"].URL, authtest.Request{Method: method, Path: path, Cookie: tok,
			Header: map[string]string{"Origin": origin, "User-Agent": androidChrome}, Body: strings.NewReader(body)})
		return r.Status, string(r.Body)
	}
	type options struct {
		OK        bool   `json:"ok"`
		Error     string `json:"error"`
		PublicKey struct {
			Challenge string `json:"challenge"`
			RP        struct {
				ID string `json:"id"`
			} `json:"rp"`
			RPID string `json:"rpId"`
		} `json:"publicKey"`
	}
	challenge := func(purpose string) (int, options) {
		code, body := phone("POST", "/api/front/auth/passkey/challenge", `{"purpose":"`+purpose+`"}`)
		var o options
		json.Unmarshal([]byte(body), &o)
		return code, o
	}
	raw := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatalf("challenge %q: %v", s, err)
		}
		return b
	}
	post := func(path string, v any) (int, string) {
		b, _ := json.Marshal(v)
		return phone("POST", path, string(b))
	}
	send := func(host string) (int, string) {
		return phone("POST", "/api/h/"+host+"/command", `{"commandId":"un-`+host+`","action":"thread.send","threadId":"t_none","args":{"text":"x"}}`)
	}
	locked := func(what string, host string) {
		t.Helper()
		code, body := send(host)
		if code != 403 || !strings.Contains(body, `"locked":true`) {
			t.Errorf("%s: %d %.200s (want 403 locked)", what, code, body)
		}
	}

	// V0.readonly-default: a new phone starts read-only, and the approval that
	// let it in opened its window to set up the unlock.
	if code, body := phone("GET", "/api/front/state", ""); !strings.Contains(body, `"readOnly":true`) || !strings.Contains(body, `"setupUntil"`) {
		var st struct {
			ReadOnly bool            `json:"readOnly"`
			Lock     json.RawMessage `json:"lock"`
		}
		json.Unmarshal([]byte(body), &st)
		t.Fatalf("a new phone is not read-only with its setup window open: %d readOnly=%v lock=%s", code, st.ReadOnly, st.Lock)
	}
	locked("a send before the unlock", bKey.ID())

	// The phone makes its passkey.
	key := softkey.New()
	code, o := challenge("enrol")
	if code != 200 || o.PublicKey.RP.ID == "" {
		t.Fatalf("enrol challenge: %d %+v", code, o)
	}
	rpID := o.PublicKey.RP.ID
	if code, body := post("/api/front/auth/passkey/enrol", key.Create(raw(o.PublicKey.Challenge), origin, rpID)); code != 200 {
		t.Fatalf("enrol: %d %s", code, body)
	}
	if code, _ := challenge("enrol"); code != 403 {
		t.Errorf("the window stayed open after one passkey: %d", code)
	}
	if code, body := phone("GET", "/api/front/state", ""); !strings.Contains(body, `"unlock":true`) {
		t.Errorf("the state does not say the phone can unlock: %d %.300s", code, body)
	}

	// A wrong challenge, and then the right one.
	_, o = challenge("unlock")
	if code, body := post("/api/front/auth/unlock", key.Get(make([]byte, 32), origin, rpID)); code != 403 {
		t.Errorf("an assertion over another challenge: %d %s", code, body)
	}
	_, o = challenge("unlock")
	if o.PublicKey.RPID != rpID {
		t.Fatalf("unlock challenge: %+v", o)
	}
	assertion := key.Get(raw(o.PublicKey.Challenge), origin, rpID)
	if code, body := post("/api/front/auth/unlock", assertion); code != 200 || !strings.Contains(body, `"until"`) {
		t.Fatalf("unlock: %d %s", code, body)
	}
	if code, body := post("/api/front/auth/unlock", assertion); code != 403 {
		t.Errorf("the same assertion again: %d %s", code, body)
	}

	// Unlocked: it writes to both hosts, never changes who is trusted.
	for _, h := range []string{bKey.ID(), aKey.ID()} {
		if code, body := send(h); code == 403 {
			t.Errorf("an unlocked send to %s: %d %s", h, code, body)
		}
	}
	for _, p := range []string{"/api/front/auth/add", "/api/front/auth/readonly", "/api/front/auth/unlock-setup", "/api/front/peer/invite"} {
		if code, body := phone("POST", p, `{"id":"`+id+`","on":false}`); code != 403 || !strings.Contains(body, `"trust":true`) {
			t.Errorf("unlocked %s: %d %.200s (want 403 trust)", p, code, body)
		}
	}
	if code, body := phone("GET", "/api/front/state", ""); !strings.Contains(body, `"until"`) {
		t.Errorf("the state does not say until when: %d %.300s", code, body)
	}
	if _, body := phone("GET", "/api/front/auth/state", ""); !strings.Contains(body, "unlocked-write") || !strings.Contains(body, `"unlock"`) {
		t.Errorf("the audit trail does not have the unlocked writes: %.500s", body)
	}

	// Lock ends it on every host.
	if code, body := phone("POST", "/api/front/auth/lock", ""); code != 200 {
		t.Fatalf("lock: %d %s", code, body)
	}
	locked("a send to b after Lock", bKey.ID())

	// Five failed unlocks lock the unlock, the right passkey too.
	for i := range 5 {
		_, o = challenge("unlock")
		bad := key.Get(raw(o.PublicKey.Challenge), "https://evil.example", rpID)
		code, body := post("/api/front/auth/unlock", bad)
		if want := 403; i == 4 {
			want = 429
			if code != want {
				t.Fatalf("failed unlock %d: %d %s", i+1, code, body)
			}
		} else if code != want {
			t.Fatalf("failed unlock %d: %d %s", i+1, code, body)
		}
	}
	_, o = challenge("unlock")
	if code, body := post("/api/front/auth/unlock", key.Get(raw(o.PublicKey.Challenge), origin, rpID)); code != 429 {
		t.Errorf("an unlock while locked out: %d %s", code, body)
	}

	// Switched back to full and read-only again, the phone keeps its passkey;
	// the owner socket removes it.
	if out, err := a.Fyrd.Fyr("device", "unlock-remove", id); err != nil || !strings.Contains(out, "no longer unlock") {
		t.Fatalf("fyr device unlock-remove: %v %s", err, out)
	}
	if code, _ := challenge("unlock"); code != 409 {
		t.Errorf("an unlock challenge with no passkey: %d", code)
	}
}
