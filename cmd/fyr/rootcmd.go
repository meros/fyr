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
	"strings"

	"github.com/meros/fyr/internal/roothelper"
)

const rootUsage = `usage:
  fyr root status                  whether this host has the helper, and its keys
  fyr root key list                the keys that may approve Run as root
  fyr root key add FILE|-          add a key (asks for your password)
  fyr root key remove ID|NAME      take a key out (no password: removing takes less trust)
  -socket PATH                     the helper's socket (default ` + roothelper.DefaultSocket + `)
`

// helperPaths are where the NixOS module and scripts/install-linux.sh put
// fyr-root, both root's.
var helperPaths = []string{"/run/current-system/sw/bin/fyr-root", "/usr/local/libexec/fyr-root"}

func rootCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fl := flag.NewFlagSet("fyr root", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	sock := fl.String("socket", roothelper.DefaultSocket, "")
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
	case word == "key add" && len(a) == 3:
		k, raw, err := readKey(a[2], stdin)
		if err != nil {
			return err
		}
		return rootKeyAdd(k, raw, a[2] == "-", stdout, stderr)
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

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
