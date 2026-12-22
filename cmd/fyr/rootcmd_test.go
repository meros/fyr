package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/webauthn/softkey"
)

// helperSocket serves a helper on a real Unix socket, with the peer's uid
// from the kernel, as systemd's socket does.
func helperSocket(t *testing.T, owner int) (string, roothelper.Store) {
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
	srv := &roothelper.Server{Store: st, Owner: owner}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			uid, err := roothelper.PeerUID(c.(*net.UnixConn))
			if err != nil {
				c.Close()
				continue
			}
			go srv.Serve(c, uid)
		}
	}()
	return sock, st
}

func phoneKey(name string) roothelper.Key {
	k := softkey.New()
	b := b64url
	return roothelper.Key{ID: b(k.ID), Name: name, PublicKey: b(k.COSE()), RPID: "phone.example.ts.net", Origins: []string{"https://phone.example.ts.net"}}
}

func TestFyrRootListsAndRemovesKeysOverTheHelpersSocket(t *testing.T) {
	sock, st := helperSocket(t, os.Getuid())
	if err := st.Add(phoneKey("phone"), time.Now()); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if err := rootCommand([]string{"-socket", sock, "key", "list"}, nil, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "phone  ") {
		t.Fatalf("list: %q", out.String())
	}
	out.Reset()
	if err := rootCommand([]string{"-socket", sock, "key", "remove", "phone"}, nil, &out, &errb); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	rootCommand([]string{"-socket", sock, "status"}, nil, &out, &errb)
	if !strings.Contains(out.String(), "answers on") || !strings.Contains(out.String(), "no keys") {
		t.Fatalf("status: %q", out.String())
	}
}

func TestTheHelperRefusesAnotherUsersSocket(t *testing.T) {
	sock, _ := helperSocket(t, os.Getuid()+1)
	var out, errb bytes.Buffer
	err := rootCommand([]string{"-socket", sock, "key", "list"}, nil, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "not the owner") {
		t.Fatalf("got %v", err)
	}
}

func TestFyrRootStatusWithoutAHelperNamesPkexec(t *testing.T) {
	var out, errb bytes.Buffer
	if err := rootCommand([]string{"-socket", filepath.Join(t.TempDir(), "none"), "status"}, nil, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "pkexec") {
		t.Fatalf("status: %q", out.String())
	}
}

func TestAddingAKeyShowsItsFingerprintAndChecksItFirst(t *testing.T) {
	k := phoneKey("phone")
	k.Synced = true
	d := describeKey(k)
	if !strings.Contains(d, roothelper.Fingerprint(k.PublicKey)) || !strings.Contains(d, "synced") {
		t.Fatalf("%s", d)
	}
	bad := filepath.Join(t.TempDir(), "k.json")
	os.WriteFile(bad, []byte(`{"id":"x","name":"p","publicKey":"AA","rpId":"a","origins":["https://a"],"extra":1}`), 0o600)
	if _, _, err := readKey(bad, nil); err == nil {
		t.Fatal("an unknown field was read")
	}
}

func b64url(p []byte) string { return base64.RawURLEncoding.EncodeToString(p) }

// V0.root-key: fyr root key add with no file takes the key a phone made from
// Fyr's owner socket: the only one that waits, or the one its fingerprint
// names; one the helper has already is skipped.
func TestFyrRootKeyAddTakesThePhonesKey(t *testing.T) {
	data, err := os.MkdirTemp("", "fyrcli")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(data)
	ln, err := net.Listen("unix", session.SocketPath(data, session.OwnerSocket))
	if err != nil {
		t.Fatal(err)
	}
	a, b := phoneKey("phone · a.example"), phoneKey("tablet · a.example")
	view := func(k roothelper.Key, added bool) map[string]any {
		return map[string]any{"id": k.ID, "publicKey": k.PublicKey, "rpId": k.RPID, "origin": k.Origins[0], "name": k.Name,
			"fingerprint": roothelper.Fingerprint(k.PublicKey), "added": added}
	}
	keys := []any{view(a, false)}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"helper": true, "keys": keys})
	})}
	go srv.Serve(ln)
	defer srv.Close()
	k, err := madeKey(data, "", true)
	if err != nil || k.ID != a.ID || k.Origins[0] != a.Origins[0] || k.Check() != nil {
		t.Fatalf("the only one: %+v %v", k, err)
	}
	keys = []any{view(a, false), view(b, false)}
	if _, err := madeKey(data, "", true); err == nil || !strings.Contains(err.Error(), "2 keys wait") {
		t.Fatalf("two: %v", err)
	}
	if k, err := madeKey(data, roothelper.Fingerprint(b.PublicKey), true); err != nil || k.ID != b.ID {
		t.Fatalf("by fingerprint: %+v %v", k, err)
	}
	keys = []any{view(a, true)}
	if _, err := madeKey(data, "", true); err == nil || !strings.Contains(err.Error(), "no key waits") {
		t.Fatalf("added already: %v", err)
	}
	if k, err := madeKey(data, "", false); err != nil || k.ID != a.ID {
		t.Fatalf("export: %+v %v", k, err)
	}
}

// V0.root-any-host: a key offered to this host is found without an owner
// socket (a host that serves no web page has none); one the helper has is not.
func TestFyrRootKeyAddTakesAKeyOfferedToThisHost(t *testing.T) {
	data := t.TempDir()
	k := phoneKey("phone")
	if err := roothelper.WriteOffers(filepath.Join(data, roothelper.OffersFile), []roothelper.Offer{{Key: k, At: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	got, err := waitingKey(data, roothelper.AddArg(roothelper.Fingerprint(k.PublicKey)), nil, time.Now())
	if err != nil || got.ID != k.ID {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := waitingKey(data, "", map[string]bool{k.ID: true}, time.Now()); err == nil {
		t.Fatal("a key the helper has still waits")
	}
}
