package roothelper

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/webauthn/softkey"
)

// V0.root-any-host: offers are the owner's user's file, end after a day, and
// hold only keys the helper could use.
func TestOffersEndAndDropWhatDoesNotCheck(t *testing.T) {
	p := filepath.Join(t.TempDir(), OffersFile)
	now := time.Now()
	if got, err := ReadOffers(p, now); err != nil || len(got) != 0 {
		t.Fatalf("no file: %v %v", got, err)
	}
	k := softkey.New()
	good := Key{ID: b64.EncodeToString(k.ID), Name: "phone", PublicKey: b64.EncodeToString(k.COSE()), RPID: "a.example", Origins: []string{"https://a.example"}}
	bad := good
	bad.Origins = []string{"http://a.example"}
	if err := WriteOffers(p, []Offer{{good, now.Add(-OfferTTL)}, {bad, now}, {good, now}}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadOffers(p, now)
	if err != nil || len(got) != 1 || !got[0].At.Equal(now) {
		t.Fatalf("%v %v", got, err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestSameFingerprint(t *testing.T) {
	if !SameFingerprint("ab12 cd34 ef56 7890", AddArg("AB12 cd34 ef56 7890")) {
		t.Fatal("the same one reads as another")
	}
	if SameFingerprint("", "") || SameFingerprint("ab12", "ab12 cd34") {
		t.Fatal("an empty or a short one matched")
	}
}
