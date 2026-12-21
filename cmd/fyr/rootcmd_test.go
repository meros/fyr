package main

import (
	"bytes"
	"encoding/base64"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/roothelper"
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
