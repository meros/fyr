package roothelper

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/webauthn/softkey"
)

func TestAKeyIsCheckedBeforeItIsAdded(t *testing.T) {
	r := newRig(t)
	good := r.keyRecord(softkey.New(), "tablet")
	bad := map[string]func(k *Key){
		"no id":                 func(k *Key) { k.ID = "" },
		"no name":               func(k *Key) { k.Name = "" },
		"a name of two lines":   func(k *Key) { k.Name = "a\nb" },
		"a key that is no key":  func(k *Key) { k.PublicKey = b64.EncodeToString([]byte{0xa0}) },
		"no origins":            func(k *Key) { k.Origins = nil },
		"an http origin":        func(k *Key) { k.Origins = []string{"http://phone.example.ts.net"} },
		"an origin with a path": func(k *Key) { k.Origins = []string{origin + "/x"} },
		"an origin off the RP":  func(k *Key) { k.Origins = []string{"https://evil.example"} },
		"an RP ID with a port":  func(k *Key) { k.RPID = "phone.example.ts.net:443" },
	}
	for name, spoil := range bad {
		k := good
		k.Origins = append([]string(nil), good.Origins...)
		spoil(&k)
		if err := r.srv.Store.Add(k, time.Now()); err == nil {
			t.Errorf("%s: added", name)
		}
	}
	if err := r.srv.Store.Add(good, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := r.srv.Store.Add(good, time.Now()); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("a second add of the same id: %v", err)
	}
	// A port on the origin and a sub-domain of the RP ID are fine.
	k := r.keyRecord(softkey.New(), "laptop")
	k.Origins = []string{"https://phone.example.ts.net:7443", "https://a.phone.example.ts.net"}
	if err := r.srv.Store.Add(k, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestTheStateIsRootsAloneAndKeepsTheHelperID(t *testing.T) {
	r := newRig(t)
	id1, _ := r.srv.Store.HelperID()
	id2, _ := r.srv.Store.HelperID()
	if len(id1) != 32 || id1 != id2 {
		t.Fatalf("helper ids %q %q", id1, id2)
	}
	for _, p := range []string{r.srv.Store.Dir, r.srv.Store.path()} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm()&0o077 != 0 {
			t.Fatalf("%s is %v", p, fi.Mode())
		}
	}
}

func TestAKeyFromTheSystemConfigurationIsUsedAndCanBeRemoved(t *testing.T) {
	r := newRig(t)
	r.srv.Store.Remove("phone")
	k := r.keyRecord(r.key, "from-nix")
	b, _ := json.Marshal(map[string]any{"keys": []Key{k}})
	os.WriteFile(r.srv.Store.Fixed, b, 0o644)
	ks, _ := r.srv.Store.List()
	if len(ks) != 1 || !ks[0].Fixed {
		t.Fatalf("keys %+v", ks)
	}
	if _, _, err := r.approve("true", r.good); err != nil {
		t.Fatal(err)
	}
	if _, err := r.srv.Store.Remove("from-nix"); err != nil {
		t.Fatal(err)
	}
	if ks, _ := r.srv.Store.List(); len(ks) != 0 {
		t.Fatalf("still listed: %+v", ks)
	}
	if _, _, err := r.approve("true", r.good); err == nil {
		t.Fatal("a removed fixed key approves")
	}
	// Adding it again at the machine brings it back.
	if err := r.srv.Store.Add(k, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.approve("true", r.good); err != nil {
		t.Fatal(err)
	}
}

func TestRemovingByANameTwoKeysShareIsRefused(t *testing.T) {
	r := newRig(t)
	r.srv.Store.Add(r.keyRecord(softkey.New(), "phone"), time.Now())
	if _, err := r.srv.Store.Remove("phone"); err == nil || !strings.Contains(err.Error(), "by its id") {
		t.Fatalf("got %v", err)
	}
	ks, _ := r.srv.Store.List()
	if _, err := r.srv.Store.Remove(ks[0].ID); err != nil {
		t.Fatal(err)
	}
}
