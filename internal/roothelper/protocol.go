// Package roothelper is fyr-root (decision 0051, V0.root-helper): a small
// program that runs as root, started by a systemd socket, and runs one
// script once after the owner approved exactly that script with a passkey.
//
// fyrd and everything else of the owner's user only ask. The helper keeps
// the request it was sent, makes a challenge over it, checks the passkey's
// assertion against its own list of keys (root's, in its state folder), and
// runs the copy it kept. It has no network and reads no Fyr data.
//
// The protocol is one JSON object per line over a Unix stream socket. The
// helper speaks first with its Hello; a client that finds no helper, or a
// version it does not know, keeps the pkexec way (0051 1).
//
//	helper: {"fyrRoot":1,"helper":"…"}
//	client: {"op":"keys"}                      → {"keys":[…]}
//	client: {"op":"remove","id":"…"}           → {"ok":true}
//	client: {"op":"run","run":{argv,dir,timeoutSec}}
//	                                           → {"challenge":…,"digest":…,"expires":…,"keys":[…]}
//	client: {"op":"assert","assertion":{…}}    → {"ok":true}, then {"out":"…"}…, then {"exit":N}
//
// Any step may answer {"error":"…"} and close. Closing the connection while
// the script runs stops it (Stop on the card).
package roothelper

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"
)

// Version is the protocol version this build speaks.
const Version = 1

// DefaultSocket is where the systemd socket listens (nix/module.nix,
// scripts/install-linux.sh).
const DefaultSocket = "/run/fyr-root.sock"

// ChallengeTTL is how long a challenge is good for (0051 2.2).
const ChallengeTTL = 2 * time.Minute

// Limits on what the helper reads.
const (
	maxLine    = 1 << 20 // one protocol line
	maxArgs    = 64
	maxArgLen  = 256 << 10
	maxTimeout = 24 * 60 * 60
)

// Hello is the helper's first line.
type Hello struct {
	FyrRoot int    `json:"fyrRoot"`
	Helper  string `json:"helper"` // the helper's random id, hex
}

// Request is the exact thing the owner approves: what runs, where, and for
// how long at most. Its digest is in the challenge.
type Request struct {
	Argv       []string `json:"argv"`
	Dir        string   `json:"dir"`
	TimeoutSec int      `json:"timeoutSec"`
}

// Check refuses a request the helper will not run.
func (r Request) Check() error {
	switch {
	case len(r.Argv) == 0 || r.Argv[0] == "":
		return errors.New("the request has no command")
	case len(r.Argv) > maxArgs:
		return fmt.Errorf("the request has more than %d arguments", maxArgs)
	case !filepath.IsAbs(r.Dir) || filepath.Clean(r.Dir) != r.Dir:
		return fmt.Errorf("the folder %q is not a clean absolute path", r.Dir)
	case r.TimeoutSec <= 0 || r.TimeoutSec > maxTimeout:
		return fmt.Errorf("the time limit %d s is not between 1 s and 24 h", r.TimeoutSec)
	}
	n := 0
	for _, a := range r.Argv {
		n += len(a)
	}
	if n > maxArgLen {
		return fmt.Errorf("the request is longer than %d bytes", maxArgLen)
	}
	return nil
}

// Digest is SHA-256 over a fixed label and the request's JSON. Go encodes a
// struct's fields in their order, so the bytes are the same on both sides.
func (r Request) Digest() [32]byte {
	b, _ := json.Marshal(r)
	return sha256.Sum256(append([]byte("fyr-root request v1\x00"), b...))
}

// Challenge is what the passkey signs (0051 2.2): SHA-256 over a fixed
// label, the helper's id, a nonce, the expiry and the request's digest.
func Challenge(helper, nonce []byte, expires time.Time, digest [32]byte) []byte {
	h := sha256.New()
	h.Write([]byte("fyr-root challenge v1\x00"))
	h.Write(helper)
	h.Write(nonce)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(expires.Unix())))
	h.Write(digest[:])
	return h.Sum(nil)
}

// Msg is one line from the client.
type Msg struct {
	Op        string     `json:"op"`
	ID        string     `json:"id,omitempty"`
	Run       *Request   `json:"run,omitempty"`
	Assertion *Assertion `json:"assertion,omitempty"`
}

// Assertion is the answer of navigator.credentials.get, base64url without
// padding, as the web client sends it (softkey.Response's fields).
type Assertion struct {
	ID                string `json:"id"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData"`
	Signature         string `json:"signature"`
}

// KeyInfo is a key as the owner's user may see it: no secret is in a public
// key, but the user reads only what it needs.
type KeyInfo struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	RPID        string    `json:"rpId"`
	Origins     []string  `json:"origins"`
	Synced      bool      `json:"synced,omitempty"`
	Fixed       bool      `json:"fixed,omitempty"` // from the system's configuration
	Added       time.Time `json:"added,omitzero"`
	Fingerprint string    `json:"fingerprint"`
}

// Reply is one line from the helper.
type Reply struct {
	Error     string    `json:"error,omitempty"`
	OK        bool      `json:"ok,omitempty"`
	Keys      []KeyInfo `json:"keys,omitempty"`
	Challenge string    `json:"challenge,omitempty"` // base64url
	Digest    string    `json:"digest,omitempty"`    // hex
	Expires   int64     `json:"expires,omitempty"`   // unix seconds
	Out       string    `json:"out,omitempty"`
	Exit      *int      `json:"exit,omitempty"`
}

// WriteKeys writes one line per key, for fyr root key list and fyr-root key
// list.
func WriteKeys(w io.Writer, ks []KeyInfo) {
	if len(ks) == 0 {
		fmt.Fprintln(w, "no keys: Run as root goes through pkexec on the host's screen")
		return
	}
	for _, k := range ks {
		extra := ""
		if k.Synced {
			extra += "  synced"
		}
		if k.Fixed {
			extra += "  (system configuration)"
		}
		fmt.Fprintf(w, "%s  %s  %s %v  id %s%s\n", k.Name, k.Fingerprint, k.RPID, k.Origins, k.ID, extra)
	}
}
