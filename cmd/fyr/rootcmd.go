package main

// fyr root (decision 0051, V0.root-helper): the owner's side of the
// root-owned helper fyr-root. Listing and removing a key go over the
// helper's socket as the owner's user; adding one asks for root's own
// proof (the password, through sudo or pkexec), because no Fyr page or
// session may add one.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/session"
)

const rootUsage = `usage:
  fyr root status                  whether this host has the helper, and its keys
  fyr root key list                the keys that may approve Run as root
  fyr root key add [KEY|FILE|-]    let the phone or computer whose key waits here (Set up passkey on a
                                   Run card, or in Settings → Sign-in) approve root commands on this
                                   machine; KEY is its fingerprint or name; asks for your password
  fyr root key export [NAME]       print a phone's key as JSON, to add it on another machine
  fyr root key remove ID|NAME      take a key out (no password: removing takes less trust)
  -socket PATH                     the helper's socket (default ` + roothelper.DefaultSocket + `)
  -data DIR                        Fyr's data folder (its owner socket)
`

func rootCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fl := flag.NewFlagSet("fyr root", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	sock := fl.String("socket", roothelper.DefaultSocket, "")
	home, _ := os.UserHomeDir()
	data := fl.String("data", filepath.Join(home, ".local", "share", "fyr"), "")
	if err := fl.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			io.WriteString(stdout, rootUsage)
			return errPrintedHelp
		}
		return err
	}
	a := fl.Args()
	word := strings.Join(a[:min(2, len(a))], " ")
	switch {
	case len(a) == 1 && a[0] == "status":
		c, err := roothelper.Dial(*sock)
		if err != nil {
			fmt.Fprintf(stdout, "no helper on %s: Run as root goes through pkexec on the host's screen\n", *sock)
			return nil
		}
		fmt.Fprintf(stdout, "fyr-root %s answers on %s (protocol %d)\n", c.Helper, *sock, roothelper.Version)
		ks, err := c.Keys()
		if err != nil {
			return err
		}
		roothelper.WriteKeys(stdout, ks)
		return nil
	case word == "key list" && len(a) == 2:
		c, err := roothelper.Dial(*sock)
		if err != nil {
			return err
		}
		ks, err := c.Keys()
		if err != nil {
			return err
		}
		roothelper.WriteKeys(stdout, ks)
		return nil
	case word == "key remove" && len(a) == 3:
		c, err := roothelper.Dial(*sock)
		if err != nil {
			return err
		}
		if err := c.Remove(a[2]); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "removed %s\n", a[2])
		return nil
	case word == "key add" && len(a) <= 3:
		arg := ""
		if len(a) == 3 {
			arg = a[2]
		}
		if arg == "-" || isFile(arg) {
			k, raw, err := readKey(arg, stdin)
			if err != nil {
				return err
			}
			return rootKeyAdd(k, raw, arg == "-", stdout, stderr)
		}
		have := map[string]bool{}
		if c, err := roothelper.Dial(*sock); err == nil {
			ks, _ := c.Keys()
			for _, k := range ks {
				have[k.ID] = true
			}
		}
		k, err := waitingKey(*data, arg, have, time.Now())
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(k)
		return rootKeyAdd(k, raw, false, stdout, stderr)
	case word == "key export" && len(a) <= 3:
		arg := ""
		if len(a) == 3 {
			arg = a[2]
		}
		k, err := madeKey(*data, arg, false)
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(k, "", "  ")
		fmt.Fprintf(stdout, "%s\n", b)
		return nil
	}
	io.WriteString(stderr, rootUsage)
	return errPrintedHelp
}

// readKey reads and checks a key, from a file or from stdin ("-").
func readKey(file string, stdin io.Reader) (roothelper.Key, []byte, error) {
	var k roothelper.Key
	var raw []byte
	var err error
	if file == "-" {
		raw, err = io.ReadAll(io.LimitReader(stdin, 64<<10))
	} else {
		raw, err = os.ReadFile(file)
	}
	if err != nil {
		return k, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&k); err != nil {
		return k, nil, fmt.Errorf("the key: %v", err)
	}
	return k, raw, k.Check()
}

// describeKey is what the owner reads before typing the password.
func describeKey(k roothelper.Key) string {
	s := fmt.Sprintf("Adding a key that may approve Run as root on this machine:\n  name        %s\n  fingerprint %s\n  for         %s %v\n", k.Name, roothelper.Fingerprint(k.PublicKey), k.RPID, k.Origins)
	if k.Synced {
		s += "  synced      yes: the phone's platform account keeps this passkey, and then also guards root\n"
	}
	return s + "Check that the fingerprint is the one your phone shows. Your password adds it.\n"
}

// rootKeyAdd shows the key, then runs fyr-root key add as root with it on
// stdin. On a terminal the password prompt is sudo's, else pkexec's.
func rootKeyAdd(k roothelper.Key, raw []byte, fromStdin bool, stdout, stderr io.Writer) error {
	helper := roothelper.Bin()
	if helper == "" {
		return fmt.Errorf("fyr-root is not installed (looked in %s): enable services.fyr.rootHelper, or run scripts/install-linux.sh --root-helper", strings.Join(roothelper.BinPaths, ", "))
	}
	io.WriteString(stdout, describeKey(k))
	elevate := "pkexec"
	if fromStdin || isTerminal(os.Stdin) {
		elevate = "sudo"
	}
	cmd := exec.Command(elevate, helper, "key", "add")
	cmd.Stdin = bytes.NewReader(raw)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

func isFile(p string) bool {
	if p == "" {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// madeKey is a Run as root key a client made (V0.root-key), from Fyr's
// owner socket: the one named by its name, id or fingerprint, else the only
// one; notAdded skips the ones this machine's helper has.
func madeKey(data, name string, notAdded bool) (roothelper.Key, error) {
	ks, err := madeKeys(data, notAdded)
	if err != nil {
		return roothelper.Key{}, err
	}
	return pickKey(ks, name)
}

func madeKeys(data string, notAdded bool) ([]roothelper.Key, error) {
	out, err := ownerCall(data, "GET", session.OwnerPathRootKeys, nil)
	if err != nil {
		return nil, err
	}
	var st struct {
		Keys []struct {
			ID     string `json:"id"`
			Key    string `json:"publicKey"`
			RPID   string `json:"rpId"`
			Origin string `json:"origin"`
			Synced bool   `json:"synced"`
			Name   string `json:"name"`
			Added  bool   `json:"added"`
		} `json:"keys"`
	}
	b, _ := json.Marshal(out)
	json.Unmarshal(b, &st)
	var ks []roothelper.Key
	for _, k := range st.Keys {
		if notAdded && k.Added {
			continue
		}
		ks = append(ks, roothelper.Key{ID: k.ID, Name: k.Name, PublicKey: k.Key, RPID: k.RPID, Origins: []string{k.Origin}, Synced: k.Synced})
	}
	return ks, nil
}

// waitingKey is the key to add here (V0.root-any-host): one a front sent to
// this host (the offers in the data folder), or one a client made on this
// machine's own front. have are the ids the helper has already. A host that
// serves no web page has no owner socket, and an offer is enough.
func waitingKey(data, name string, have map[string]bool, now time.Time) (roothelper.Key, error) {
	offers, oerr := roothelper.ReadOffers(filepath.Join(data, roothelper.OffersFile), now)
	made, merr := madeKeys(data, true)
	var ks []roothelper.Key
	seen := map[string]bool{}
	add := func(k roothelper.Key) {
		if !have[k.ID] && !seen[k.ID] {
			ks, seen[k.ID] = append(ks, k), true
		}
	}
	for _, o := range offers {
		add(o.Key)
	}
	for _, k := range made {
		add(k)
	}
	if len(ks) == 0 && (oerr != nil || merr != nil) {
		return roothelper.Key{}, errors.Join(oerr, merr)
	}
	return pickKey(ks, name)
}

// pickKey is the one key name means (its name, id or fingerprint), else the
// only one.
func pickKey(ks []roothelper.Key, name string) (roothelper.Key, error) {
	var hit []roothelper.Key
	var names []string
	for _, k := range ks {
		fp := roothelper.Fingerprint(k.PublicKey)
		if name != "" && k.ID != name && k.Name != name && !roothelper.SameFingerprint(fp, name) {
			continue
		}
		hit = append(hit, k)
		names = append(names, fmt.Sprintf("  %s  %s", roothelper.AddArg(fp), k.Name))
	}
	const how = "on your phone press Set up passkey on a Run as root card, or in Settings → Sign-in → Run as root"
	switch {
	case len(hit) == 1:
		return hit[0], nil
	case len(hit) == 0 && name != "":
		return roothelper.Key{}, fmt.Errorf("no key %q waits to be added: %s", name, how)
	case len(hit) == 0:
		return roothelper.Key{}, fmt.Errorf("no key waits to be added: %s, then run this again", how)
	}
	return roothelper.Key{}, fmt.Errorf("%d keys wait; name one by its fingerprint or name:\n%s", len(hit), strings.Join(names, "\n"))
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
