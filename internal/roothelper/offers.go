package roothelper

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// An offer is a Run as root key a front sent to this host for the owner to
// add here (V0.root-any-host). It approves nothing: the file is the owner's
// user's, and only root's own proof puts a key in the helper's list.

const (
	// OffersFile is the offers' file in Fyr's data folder; fyr root key add
	// reads it, so a host that serves no web page can add a key too.
	OffersFile = "root-offers.json"
	// OfferTTL is how long an offer waits to be added.
	OfferTTL  = 24 * time.Hour
	maxOffers = 16
)

// Offer is one key that waits.
type Offer struct {
	Key Key       `json:"key"`
	At  time.Time `json:"at"`
}

// ReadOffers are the offers in the file at path that are still good at now;
// no file is no offers. One that fails Check is dropped.
func ReadOffers(path string, now time.Time) ([]Offer, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []Offer
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	var out []Offer
	for _, o := range all {
		if now.Sub(o.At) < OfferTTL && o.Key.Check() == nil {
			out = append(out, o)
		}
	}
	return out, nil
}

// WriteOffers replaces the file, the newest maxOffers of them.
func WriteOffers(path string, offers []Offer) error {
	if n := len(offers); n > maxOffers {
		offers = offers[n-maxOffers:]
	}
	b, err := json.MarshalIndent(offers, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AddArg is a fingerprint as one argument of fyr-root key add, "ab12-cd34-…":
// polkit's dialog shows the command line, so the owner reads it there.
func AddArg(fingerprint string) string { return strings.ReplaceAll(fingerprint, " ", "-") }

// SameFingerprint compares two fingerprints whatever separates their groups.
func SameFingerprint(a, b string) bool {
	plain := func(s string) string {
		return strings.ToLower(strings.NewReplacer(" ", "", "-", "", ":", "").Replace(s))
	}
	return plain(a) != "" && subtle.ConstantTimeCompare([]byte(plain(a)), []byte(plain(b))) == 1
}

// ChecksFingerprint is in fyr-root --version from the version whose key add
// takes the fingerprint; an older helper refuses the argument, and Fyr's
// updater never replaces it.
const ChecksFingerprint = "key add checks a fingerprint"

// BinPaths are where the NixOS module and scripts/install-linux.sh put
// fyr-root, both root's.
var BinPaths = []string{"/run/current-system/sw/bin/fyr-root", "/usr/local/libexec/fyr-root"}

// Bin is the installed fyr-root, or "".
func Bin() string {
	for _, p := range BinPaths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
