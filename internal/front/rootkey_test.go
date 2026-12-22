package front

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/webauthn/softkey"
)

// testHelper serves fyr-root's protocol on a real socket as this user, as
// systemd would for the owner.
func testHelper(t *testing.T) (string, roothelper.Store) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("fyr-root is Linux only")
	}
	dir, err := os.MkdirTemp("", "fyrroot")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	st := roothelper.Store{Dir: filepath.Join(dir, "state")}
	srv := &roothelper.Server{Store: st, Owner: os.Getuid()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			uid, _ := roothelper.PeerUID(c.(*net.UnixConn))
			go srv.Serve(c, uid)
		}
	}()
	return sock, st
}

// V0.root-key (decision 0051 3): a read-only phone, locked, makes a Run as
// root key. The front keeps its public half and shows its fingerprint; the
// owner socket lists it for fyr root key add; it is "added" once the
// helper has it; forgetting it takes it out of the helper too.
func TestAPhoneMakesARootKeyThatTheMachineAdds(t *testing.T) {
	sock, helper := testHelper(t)
	a, err := session.Open(&memKV{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, phone := a.Mint(session.HowLink, "phone")
	a.SetReadOnly(phone.Client(), true, "test")
	f := New(Options{ID: "FRNT-0000-0000-0000", Name: "front", BuildID: "b", Auth: a, Store: &memKV{}, RootSocket: sock, MinBackoff: 50 * time.Millisecond,
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>Fyr</title>")}}}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	go f.Run(ctx)
	fs := httptest.NewServer(f.Handler())
	t.Cleanup(func() { cancel(); fs.Close() })
	origin := fs.URL
	rp := "127.0.0.1"
	send := func(method, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, fs.URL+path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: session.Cookie, Value: tok})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Fyr", "1")
		req.Header.Set("Origin", origin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		return resp.StatusCode, m
	}
	code, m := send("POST", "/api/front/root/key/challenge", "{}")
	if code != 200 {
		t.Fatalf("challenge: %d %v", code, m)
	}
	pk := m["publicKey"].(map[string]any)
	if sel := pk["authenticatorSelection"].(map[string]any); sel["userVerification"] != "required" {
		t.Fatalf("selection %v", sel)
	}
	ch, _ := base64.RawURLEncoding.DecodeString(pk["challenge"].(string))
	k := softkey.New()
	body, _ := json.Marshal(k.Create(ch, origin, rp))
	code, m = send("POST", "/api/front/root/key", string(body))
	if code != 200 {
		t.Fatalf("make: %d %v", code, m)
	}
	made := m["key"].(map[string]any)
	fp := made["fingerprint"].(string)
	if fp != roothelper.Fingerprint(made["publicKey"].(string)) || made["rpId"] != rp {
		t.Fatalf("key %v", made)
	}
	state := func() map[string]any {
		_, s := send("GET", "/api/front/auth/state", "")
		r, _ := s["root"].(map[string]any)
		return r
	}
	root := state()
	keys, _ := root["keys"].([]any)
	if root["helper"] != true || len(keys) != 1 || keys[0].(map[string]any)["added"] == true {
		t.Fatalf("state root %v", root)
	}
	// The owner socket's list, for fyr root key add.
	rec := httptest.NewRecorder()
	f.OwnerHandler("").ServeHTTP(rec, httptest.NewRequest("GET", "/root/keys", nil))
	if !strings.Contains(rec.Body.String(), fp) {
		t.Fatalf("owner list: %s", rec.Body.String())
	}
	// Root adds it (as fyr-root key add would); the page then says added.
	helper.Add(roothelper.Key{ID: made["id"].(string), Name: made["name"].(string), PublicKey: made["publicKey"].(string), RPID: "phone.example.ts.net", Origins: []string{"https://phone.example.ts.net"}}, time.Now())
	if got := f.rootState(phone.Client(), true); !got.Keys[0].Added {
		t.Fatalf("after add: %+v", got)
	}
	// Forgetting it takes it out of the helper.
	if code, m := send("POST", "/api/front/root/key/forget", `{"ID":"`+made["id"].(string)+`"}`); code != 200 {
		t.Fatalf("forget: %d %v", code, m)
	}
	if ks, _ := helper.List(); len(ks) != 0 {
		t.Fatalf("still in the helper: %+v", ks)
	}

	// V0.root-run (0051 3): signing the phone out takes its keys out of the
	// helper too, and the front forgets them.
	code, m = send("POST", "/api/front/root/key/challenge", "{}")
	if code != 200 {
		t.Fatalf("challenge: %d %v", code, m)
	}
	ch, _ = base64.RawURLEncoding.DecodeString(m["publicKey"].(map[string]any)["challenge"].(string))
	body, _ = json.Marshal(softkey.New().Create(ch, origin, rp))
	if code, m = send("POST", "/api/front/root/key", string(body)); code != 200 {
		t.Fatalf("make: %d %v", code, m)
	}
	made = m["key"].(map[string]any)
	helper.Add(roothelper.Key{ID: made["id"].(string), Name: "phone again", PublicKey: made["publicKey"].(string), RPID: "phone.example.ts.net", Origins: []string{"https://phone.example.ts.net"}}, time.Now())
	a.Revoke(phone.Client(), "owner.sock")
	eventually(t, "the signed-out phone's key leaves the helper", func() bool {
		ks, _ := helper.List()
		return len(ks) == 0
	})
	if got := a.RootKeys(phone.Client()); len(got) != 0 {
		t.Fatalf("the front kept %+v", got)
	}
}
