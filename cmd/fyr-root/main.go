// Command fyr-root is the root-owned helper of decision 0051
// (V0.root-helper): it runs one Run as root script once, after the owner
// approved exactly that script with a passkey. internal/roothelper is the
// helper; this is its entry point.
//
//	fyr-root serve --owner USER      one connection on fd 0 (systemd Accept=yes)
//	fyr-root key add [FINGERPRINT]   as root: add the key read from stdin, only if its fingerprint is this one
//	fyr-root key list                as root: the keys in force
//	fyr-root key remove ID|NAME      as root: take a key out of force
//
// It is installed by the NixOS module or scripts/install-linux.sh, owned by
// root. Fyr's updater never installs or replaces it.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/meros/fyr/internal/roothelper"
)

var version = "dev"

const usage = `usage:
  fyr-root serve --owner USER [--state DIR] [--keys FILE] [--path PATH]
  fyr-root key add [--state DIR] [--keys FILE] [FINGERPRINT]   (as root; the key as JSON on stdin)
  fyr-root key list [--state DIR] [--keys FILE]
  fyr-root key remove [--state DIR] [--keys FILE] ID|NAME
  fyr-root --version`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 64
	}
	switch args[0] {
	case "--version", "version":
		fmt.Fprintf(stdout, "fyr-root %s, protocol %d, %s\n", version, roothelper.Version, roothelper.ChecksFingerprint)
		return 0
	case "serve":
		return serve(args[1:], stderr)
	case "key":
		if len(args) < 2 {
			fmt.Fprintln(stderr, usage)
			return 64
		}
		return key(args[1], args[2:], stdin, stdout, stderr)
	}
	fmt.Fprintln(stderr, usage)
	return 64
}

func storeFlags(fs *flag.FlagSet) (*string, *string) {
	return fs.String("state", "/var/lib/fyr-root", "the helper's state folder (root's, 0700)"),
		fs.String("keys", "/etc/fyr-root/keys.json", "keys from the system's configuration (read only)")
}

func serve(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state, keys := storeFlags(fs)
	owner := fs.String("owner", "", "the user whose connections are served")
	path := fs.String("path", roothelper.SystemPath, "the PATH scripts run with")
	if fs.Parse(args) != nil || *owner == "" {
		fmt.Fprintln(stderr, usage)
		return 64
	}
	log.SetFlags(0)
	log.SetOutput(stderr)
	uid, err := lookupUID(*owner)
	if err != nil {
		log.Printf("owner: %v", err)
		return 1
	}
	if err := checkOwnedByRoot(); err != nil {
		log.Printf("refusing to serve: %v", err)
		return 1
	}
	// systemd passes the accepted connection as fd 0 (StandardInput=socket).
	f := os.NewFile(0, "socket")
	c, err := net.FileConn(f)
	f.Close()
	if err != nil {
		log.Printf("fd 0 is not a socket: %v", err)
		return 1
	}
	uc, ok := c.(*net.UnixConn)
	if !ok {
		log.Printf("fd 0 is not a Unix socket")
		return 1
	}
	peer, err := roothelper.PeerUID(uc)
	if err != nil {
		log.Printf("peer: %v", err)
		return 1
	}
	s := &roothelper.Server{Store: roothelper.Store{Dir: *state, Fixed: *keys, Warn: log.Printf}, Owner: uid, Path: *path}
	s.Serve(uc, peer)
	return 0
}

func lookupUID(name string) (int, error) {
	if n, err := strconv.Atoi(name); err == nil {
		return n, nil
	}
	u, err := user.Lookup(name)
	if err != nil {
		return -1, err
	}
	return strconv.Atoi(u.Uid)
}

// checkOwnedByRoot refuses to run as root from a file another user could
// change: a root service that runs a file the user can write gives that
// user root (0051 1). It checks the binary and every folder above it.
func checkOwnedByRoot() error {
	if os.Geteuid() != 0 {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	for p := exe; ; p = filepath.Dir(p) {
		fi, err := os.Stat(p)
		if err != nil {
			return err
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return fmt.Errorf("%s: no owner", p)
		}
		// A sticky folder (/nix/store, /tmp) lets no one replace another's file.
		if st.Uid != 0 || fi.Mode().Perm()&0o022 != 0 && fi.Mode()&os.ModeSticky == 0 {
			return fmt.Errorf("%s is not root's alone (owner %d, mode %v)", p, st.Uid, fi.Mode())
		}
		if p == "/" {
			return nil
		}
	}
}

func key(op string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("key "+op, flag.ContinueOnError)
	fs.SetOutput(stderr)
	state, keys := storeFlags(fs)
	if fs.Parse(args) != nil {
		return 64
	}
	st := roothelper.Store{Dir: *state, Fixed: *keys, Warn: func(f string, a ...any) { fmt.Fprintf(stderr, f+"\n", a...) }}
	switch op {
	case "add":
		if fs.NArg() > 1 {
			fmt.Fprintln(stderr, usage)
			return 64
		}
		if os.Geteuid() != 0 {
			fmt.Fprintln(stderr, "fyr-root key add runs as root: adding a key takes root's own proof (decision 0051 3)")
			return 1
		}
		var k roothelper.Key
		dec := json.NewDecoder(io.LimitReader(stdin, 64<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&k); err != nil {
			fmt.Fprintf(stderr, "the key on stdin: %v\n", err)
			return 1
		}
		// V0.root-any-host: the password prompt showed this fingerprint, so
		// the key that came on stdin must be that one.
		if want := fs.Arg(0); want != "" && !roothelper.SameFingerprint(want, roothelper.Fingerprint(k.PublicKey)) {
			fmt.Fprintf(stderr, "not added: the key's fingerprint is %s, not %s\n", roothelper.Fingerprint(k.PublicKey), want)
			return 1
		}
		k.Added = time.Time{}
		if err := st.Add(k, time.Now()); err != nil {
			fmt.Fprintf(stderr, "not added: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "added %q for %s %v, fingerprint %s%s\n", k.Name, k.RPID, k.Origins, roothelper.Fingerprint(k.PublicKey), syncedNote(k.Synced))
		log.Printf("fyr-root: key %s (%q) added by root", k.ID, k.Name)
		return 0
	case "list":
		ks, err := st.List()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		roothelper.WriteKeys(stdout, ks)
		return 0
	case "remove":
		if fs.NArg() != 1 {
			fmt.Fprintln(stderr, usage)
			return 64
		}
		k, err := st.Remove(fs.Arg(0))
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "removed %q (%s)\n", k.Name, k.ID)
		return 0
	}
	fmt.Fprintln(stderr, usage)
	return 64
}

func syncedNote(synced bool) string {
	if synced {
		return "; the passkey is synced by the phone's platform account, which then also guards root"
	}
	return ""
}
