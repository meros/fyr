package authtest_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/testkit/authtest"
	"github.com/meros/fyr/internal/webauthn/softkey"
)

// V0.passkey-step-up (0030 Amendment 2 (4)): a full computer's session,
// however old, adds or approves no device and pairs no install until its
// passkey confirmed it. The owner socket opens its window to set one up, and
// is never asked itself.
func TestAddingADeviceNeedsAPasskey(t *testing.T) {
	t.Parallel()
	f, err := authtest.Start(authtest.Options{Name: "passkey-step-up", Extra: map[string]any{"stepUpMinutes": 5}})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Stop()
	link, err := f.OwnerOnce()
	if err != nil {
		t.Fatal(err)
	}
	cookie, err := authtest.Redeem(f.URL(), link)
	if err != nil {
		t.Fatal(err)
	}
	origin := f.URL()
	call := func(path, body string) (int, string) {
		t.Helper()
		r, err := authtest.Do(f.URL(), authtest.Request{Method: "POST", Path: path, Cookie: cookie, Header: map[string]string{"Origin": origin}, Body: strings.NewReader(body)})
		if err != nil {
			t.Fatal(err)
		}
		return r.Status, string(r.Body)
	}
	trust := map[string]string{"/api/front/auth/add": `{"name":"x"}`, "/api/front/peer/invite": `{}`}
	refused := func(what, passkey string) {
		t.Helper()
		for path, body := range trust {
			if code, b := call(path, body); code != 403 || !strings.Contains(b, `"stepUp":true`) || !strings.Contains(b, `"passkey":`+passkey) {
				t.Errorf("%s: %s: %d %.200s", what, path, code, b)
			}
		}
	}
	refused("no passkey", "false")

	type options struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
			RP        struct {
				ID string `json:"id"`
			} `json:"rp"`
			RPID                   string         `json:"rpId"`
			AuthenticatorSelection map[string]any `json:"authenticatorSelection"`
		} `json:"publicKey"`
	}
	challenge := func(purpose string) (int, options) {
		code, b := call("/api/front/auth/passkey/challenge", `{"purpose":"`+purpose+`"}`)
		var o options
		json.Unmarshal([]byte(b), &o)
		return code, o
	}
	raw := func(s string) []byte {
		b, _ := base64.RawURLEncoding.DecodeString(s)
		return b
	}
	post := func(path string, v any) (int, string) {
		b, _ := json.Marshal(v)
		return call(path, string(b))
	}
	// The session fyr open made (the owner socket's link) may set up its first
	// passkey; fyr device unlock-setup opens a full device's window too.
	r, err := authtest.Do(f.URL(), authtest.Request{Path: "/api/front/auth/state", Cookie: cookie})
	if err != nil {
		t.Fatal(err)
	}
	var me struct{ You string }
	json.Unmarshal(r.Body, &me)
	if out, err := f.Fyr("device", "unlock-setup", me.You); err != nil {
		t.Fatalf("fyr device unlock-setup: %v %s", err, out)
	}
	key := softkey.New()
	code, o := challenge("enrol")
	if code != 200 {
		t.Fatalf("enrol challenge: %d", code)
	}
	if _, platform := o.PublicKey.AuthenticatorSelection["authenticatorAttachment"]; platform {
		t.Error("a computer's passkey is held to a built-in authenticator")
	}
	rp := o.PublicKey.RP.ID
	if code, b := post("/api/front/auth/passkey/enrol", key.Create(raw(o.PublicKey.Challenge), origin, rp)); code != 200 {
		t.Fatalf("enrol: %d %s", code, b)
	}
	refused("a passkey, not confirmed", "true")

	// Confirm, and the trust calls go through.
	code, o = challenge("confirm")
	if code != 200 || o.PublicKey.RPID != rp {
		t.Fatalf("confirm challenge: %d %+v", code, o)
	}
	if code, b := post("/api/front/auth/confirm", key.Get(raw(o.PublicKey.Challenge), "https://evil.example", rp)); code != 403 {
		t.Fatalf("a confirmation from another origin: %d %s", code, b)
	}
	_, o = challenge("confirm")
	if code, b := post("/api/front/auth/confirm", key.Get(raw(o.PublicKey.Challenge), origin, rp)); code != 200 {
		t.Fatalf("confirm: %d %s", code, b)
	}
	for path, body := range trust {
		if code, b := call(path, body); code != 200 {
			t.Errorf("%s after confirming: %d %.200s", path, code, b)
		}
	}
	if r, _ := authtest.Do(f.URL(), authtest.Request{Path: "/api/front/state", Cookie: cookie}); !strings.Contains(string(r.Body), `"confirmed"`) {
		t.Errorf("the state does not say the session is confirmed: %d", r.Status)
	}
	// The desktop apps: the owner socket confirms the window's own session (a
	// session fyr open made), with no passkey.
	app, err := authtest.Redeem(f.URL(), mustOnce(t, f))
	if err != nil {
		t.Fatal(err)
	}
	appCall := func(path, body string) int {
		r, _ := authtest.Do(f.URL(), authtest.Request{Method: "POST", Path: path, Cookie: app, Header: map[string]string{"Origin": origin}, Body: strings.NewReader(body)})
		return r.Status
	}
	if code := appCall("/api/front/auth/add", `{}`); code != 403 {
		t.Fatalf("the app before the socket confirmed: %d", code)
	}
	if _, err := f.OwnerCall("POST", "/session/confirm", map[string]string{"cookie": app}); err != nil {
		t.Fatalf("POST /session/confirm: %v", err)
	}
	if code := appCall("/api/front/auth/add", `{}`); code != 200 {
		t.Errorf("the app after the socket confirmed: %d", code)
	}
	if _, err := f.OwnerCall("POST", "/session/confirm", map[string]string{"cookie": "not-a-session"}); err == nil {
		t.Error("the socket confirmed a session it never made")
	}

	// The machine's own commands never need a passkey or a browser: they switch
	// a device to read-only and back, add one, and reset a lost passkey.
	for _, args := range [][]string{
		{"device", "readonly", me.You, "on"},
		{"device", "readonly", me.You, "off"},
		{"device", "add", "-name", "y"},
		{"device", "unlock-remove", me.You},
		{"device", "unlock-setup", me.You},
	} {
		out, err := f.Fyr(args...)
		// V0.device-add-origin: with no tls and no Serve, device add says a phone has no address, which is no passkey prompt.
		if err != nil && args[1] == "add" && strings.Contains(out, "No address a phone can reach") {
			continue
		}
		if err != nil {
			t.Errorf("fyr %s: %v %s", strings.Join(args, " "), err, out)
		}
	}
	if r, _ := authtest.Do(f.URL(), authtest.Request{Path: "/api/front/state", Cookie: cookie}); strings.Contains(string(r.Body), `"readOnly":true`) || strings.Contains(string(r.Body), `"unlock":true`) {
		t.Errorf("after the machine's commands the device is not full with its passkey reset: %.300s", r.Body)
	}
	// The removed passkey confirms nothing; the window the command opened lets
	// the device set up a new one.
	_, o = challenge("confirm")
	if code, _ := post("/api/front/auth/confirm", key.Get(raw(o.PublicKey.Challenge), origin, rp)); code == 200 {
		t.Error("a removed passkey confirmed")
	}
	if code, _ := challenge("enrol"); code != 200 {
		t.Errorf("fyr device unlock-setup opened no window: %d", code)
	}
}

func mustOnce(t *testing.T, f *authtest.Fyrd) string {
	t.Helper()
	l, err := f.OwnerOnce()
	if err != nil {
		t.Fatal(err)
	}
	return l
}
