// fyr is the launcher (SPEC 0.5 V0.13). It runs ~/.local/share/fyr/current/fyrd,
// switches to a new build when the daemon exits with 75, and rolls back when
// the new build does not come up. Keep it small: it is the part that cannot
// replace itself.
//
//	fyr [-data DIR] [fyrd flags…]
//	fyr install BUILD_DIR   make BUILD_DIR/fyrd the current build
//	fyr --version           the launcher's version and the current build's (V0.versioned-releases)
//	fyr open [-app]         sign this machine's browser in and open Fyr (V0.130)
//	fyr auth status|owner [LOGIN]   sign-in and the Tailscale owner login (V0.157, V0.owner-without-tailnet)
//	fyr device add|approve CODE|revoke ID|list   the signed-in devices (V0.157)
//	fyr pair [CODE [-addr host:port]]   open an invite, or join with one (V0.159)
//	fyr host list|busy|remove ID|drive ID on|off   (V0.158, V0.160, V0.owner-host-busy)
//	fyr rotate-key          move this install to a new key (V0.160)
//	fyr host list|drive ID on|off   the installs this one is paired with (V0.158)
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/meros/fyr/internal/deploy"
	"github.com/meros/fyr/internal/fsutil"
	"github.com/meros/fyr/internal/runner"
)

const fyrUsage = `Fyr — control room for coding agents.

Usage:
  fyr [-data DIR] [-seed PATH] [-- fyrd flags…]   Run the Fyr daemon
  fyr open [-app] [-data DIR]                     Sign this browser in and open Fyr
  fyr auth status | owner [LOGIN]
  fyr root status | key list | key add FILE | key remove ID   Keys that approve Run as root (fyr-root)
  fyr device add [-name N] | approve CODE | revoke ID | list
  fyr host list | busy | remove ID | drive ID on|off
  fyr pair [CODE [-addr host:port]]               Open an invite or pair with one
  fyr rotate-key                                  Rotate this install's key
  fyr install BUILD_DIR                           Make BUILD_DIR/fyrd the current build
  fyr version                                     Show launcher and current build versions
  fyr help                                        Show this help
`

func die(w io.Writer, code int, err error) int {
	fmt.Fprintf(w, "fyr: %v\n", err)
	return code
}

func runSubcommand(args []string, stdout, stderr io.Writer) (handled bool, code int) {
	if len(args) == 0 {
		return false, 0
	}
	home, _ := os.UserHomeDir()
	defaultData := filepath.Join(home, ".local", "share", "fyr")
	newFS := func(name string) *flag.FlagSet {
		fl := flag.NewFlagSet(name, flag.ContinueOnError)
		fl.SetOutput(io.Discard)
		return fl
	}
	switch args[0] {
	case "--help", "-h", "-help", "help":
		io.WriteString(stdout, fyrUsage)
		return true, 0
	case "--version", "-version", "version":
		fl := newFS("fyr version")
		data := fl.String("data", defaultData, "data directory")
		if err := fl.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				io.WriteString(stdout, "usage: fyr version [-data DIR]\n")
				return true, 0
			}
			return true, die(stderr, 2, err)
		}
		io.WriteString(stdout, versionLines(*data))
		return true, 0
	case "install":
		fl := newFS("fyr install")
		data := fl.String("data", defaultData, "data directory")
		if err := fl.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				io.WriteString(stdout, "usage: fyr install [-data DIR] BUILD_DIR\n")
				return true, 0
			}
			return true, die(stderr, 2, err)
		}
		if fl.NArg() != 1 {
			return true, die(stderr, 2, errors.New("usage: fyr install BUILD_DIR"))
		}
		if err := install(*data, fl.Arg(0)); err != nil {
			return true, die(stderr, 1, err)
		}
		return true, 0
	case "auth", "device", "host", "pair", "rotate-key": // V0.157: through the owner socket
		if err := authCommand(args[0], args[1:]); err != nil {
			if errors.Is(err, errPrintedHelp) {
				return true, 0
			}
			return true, die(stderr, 1, err)
		}
		return true, 0
	case "root": // V0.root-helper: the root-owned helper fyr-root
		if err := rootCommand(args[1:], os.Stdin, stdout, stderr); err != nil {
			if errors.Is(err, errPrintedHelp) {
				return true, 0
			}
			return true, die(stderr, 1, err)
		}
		return true, 0
	case "open":
		fl := newFS("fyr open")
		data := fl.String("data", defaultData, "data directory")
		app := fl.Bool("app", false, "open Fyr in a Chrome app window")
		if err := fl.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				io.WriteString(stdout, "usage: fyr open [-app] [-data DIR]\n")
				return true, 0
			}
			return true, die(stderr, 2, err)
		}
		if fl.NArg() > 0 {
			return true, die(stderr, 2, errors.New("usage: fyr open [-app] [-data DIR]"))
		}
		if err := open(*data, *app); err != nil {
			return true, die(stderr, 1, err)
		}
		return true, 0
	default:
		if !strings.HasPrefix(args[0], "-") {
			return true, die(stderr, 2, fmt.Errorf("unknown command %q (run \"fyr --help\" for usage)", args[0]))
		}
		return false, 0
	}
}

func main() {
	if handled, code := runSubcommand(os.Args[1:], os.Stdout, os.Stderr); handled {
		if code != 0 {
			os.Exit(code)
		}
		return
	}
	log.SetFlags(log.LstdFlags)
	home, _ := os.UserHomeDir()
	fl := flag.NewFlagSet("fyr", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	data := fl.String("data", filepath.Join(home, ".local", "share", "fyr"), "data directory")
	seed := fl.String("seed", "", "known-good fyrd to run when there is no current build or when pinned")
	args := os.Args[1:]
	if err := fl.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Stdout.WriteString(fyrUsage)
			return
		}
		os.Exit(die(os.Stderr, 2, err))
	}
	if fl.NArg() > 0 && !strings.HasPrefix(fl.Arg(0), "-") {
		os.Exit(die(os.Stderr, 2, fmt.Errorf("unknown command %q (run \"fyr --help\" for usage)", fl.Arg(0))))
	}
	l := &deploy.Launcher{Data: *data, Seed: *seed, Args: append([]string{"serve", "-data", *data}, fl.Args()...)}
	// V0.90: the runner holds the agent processes for as long as the
	// launcher lives, so a new fyrd (a deploy, a crash) takes them over.
	// #167: only the fyrd this launcher starts may use it.
	srv, err := l.ServeRunner(log.Printf)
	if errors.Is(err, runner.ErrListening) {
		// V0.193: a second launcher's fyrd can only fail on the port, six times
		// into the live install's log.
		log.Fatalf("fyr: Fyr already runs on %s (%v); not starting a second one. `fyr open` opens it.", *data, err)
	}
	if err != nil {
		log.Printf("fyr: runner: %v; agents run as fyrd's children", err)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for s := range sig {
			// V0.180 (#264): SIGHUP (systemctl reload) restarts fyrd on its new
			// config; the runner and the agents stay. The others stop.
			if s == syscall.SIGHUP {
				log.Printf("fyr: SIGHUP: restarting fyrd; the agents keep running")
				l.Reload(s)
				continue
			}
			l.Signal(s)
			return
		}
	}()
	err = l.Run()
	if srv != nil {
		srv.Close(5 * time.Second) // the agents end with the launcher
	}
	if err != nil {
		log.Fatal(err)
	}
}

// install copies a built fyrd into builds/<stamp> and points current at it.
func install(data, buildDir string) error {
	b, err := os.ReadFile(filepath.Join(buildDir, "fyrd"))
	if err != nil {
		return err
	}
	id := time.Now().Format("20060102-150405") + "-install"
	dir := filepath.Join(data, "builds", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "fyrd"), b, 0o755); err != nil {
		return err
	}
	cur, prev := filepath.Join(data, "current"), filepath.Join(data, "previous")
	if t, err := os.Readlink(cur); err == nil {
		if err := fsutil.SymlinkAtomic(t, prev); err != nil {
			return err
		}
	}
	if err := fsutil.SymlinkAtomic(filepath.Join("builds", id), cur); err != nil {
		return err
	}
	fmt.Println("current →", dir)
	return nil
}
