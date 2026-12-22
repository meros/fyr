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

	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/session"
)

const rootUsage = `usage:
  fyr root status                  whether this host has the helper, and its keys
  fyr root key list                the keys that may approve Run as root
  fyr root key add [NAME|FILE|-]   add the key your phone made (Settings → Sign-in → Run as root),
                                   or one from a file; asks for your password
  fyr root key export [NAME]       print a phone's key as JSON, to add it on another machine
  fyr root key remove ID|NAME      take a key out (no password: removing takes less trust)
  -socket PATH                     the helper's socket (default ` + roothelper.DefaultSocket + `)
  -data DIR                        Fyr's data folder (its owner socket)
`

// helperPaths are where the NixOS module and scripts/install-linux.sh put
// fyr-root, both root's.
var helperPaths = []string{"/run/current-system/sw/bin/fyr-root", "/usr/local/libexec/fyr-root"}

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
		k, err := madeKey(*data, arg, true)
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
	helper := ""
	for _, p := range helperPaths {
		if _, err := os.Stat(p); err == nil {
			helper = p
			break
		}
	}
	if helper == "" {
		return fmt.Errorf("fyr-root is not installed (looked in %s): enable services.fyr.rootHelper, or run scripts/install-linux.sh --root-helper", strings.Join(helperPaths, ", "))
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
	out, err := ownerCall(data, "GET", session.OwnerPathRootKeys, nil)
	if err != nil {
		return roothelper.Key{}, err
	}
	var st struct {
		Helper bool `json:"helper"`
		Keys   []struct {
			ID          string `json:"id"`
			Key         string `json:"publicKey"`
			RPID        string `json:"rpId"`
			Origin      string `json:"origin"`
			Synced      bool   `json:"synced"`
			Name        string `json:"name"`
			Fingerprint string `json:"fingerprint"`
			Added       bool   `json:"added"`
		} `json:"keys"`
	}
	b, _ := json.Marshal(out)
	json.Unmarshal(b, &st)
	squash := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	var hit []roothelper.Key
	var names []string
	for _, k := range st.Keys {
		if notAdded && k.Added {
			continue
		}
		if name != "" && k.ID != name && k.Name != name && squash(k.Fingerprint) != squash(name) {
			continue
		}
		hit = append(hit, roothelper.Key{ID: k.ID, Name: k.Name, PublicKey: k.Key, RPID: k.RPID, Origins: []string{k.Origin}, Synced: k.Synced})
		names = append(names, fmt.Sprintf("  %s  %s", k.Fingerprint, k.Name))
	}
	switch {
	case len(hit) == 1:
		return hit[0], nil
	case len(hit) == 0 && name != "":
		return roothelper.Key{}, fmt.Errorf("no key %q waits to be added: make one on your phone in Settings → Sign-in → Run as root", name)
	case len(hit) == 0:
		return roothelper.Key{}, errors.New("no key waits to be added: make one on your phone in Settings → Sign-in → Run as root, then run this again")
	}
	return roothelper.Key{}, fmt.Errorf("%d keys wait; name one by its fingerprint or name:\n%s", len(hit), strings.Join(names, "\n"))
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
