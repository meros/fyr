// fyrd is the Fyr daemon. It runs as a host (runs threads), a
// front (serves the client from a list of hosts) or both, the default
// (decision 0016).
//
//	fyrd [serve] [-role both|host|front] [-listen 127.0.0.1:7777] [-hosts name=url,…] [-host-listen ADDR] [-data DIR] [-web DIR]
//
// This file only wires the parts together; the rules live in their packages.
package main

import (
	"context"
	"flag"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/attach"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/deploy"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/peerwire"
	"github.com/meros/fyr/internal/preview"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/runner"
	"github.com/meros/fyr/internal/server"
	"github.com/meros/fyr/internal/setup"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/web"
)

// updaterToken is the token github.env gave fyrd, for the updater only.
var updaterToken string

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("fyrd ")
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	if cmd == "loadprobe" {
		// Decision 0029 S1: the slowdown probe, a child in agents/probe/.
		cgroup.LoadProbe(os.Stdout)
		return
	}
	if cmd == rootRelayCmd {
		// V0.update-waits-for-work: holds a Run as root card's connection.
		os.Exit(roothelper.Relay(os.NewFile(4, "root helper"), os.Stdin, os.Stdout))
	}
	if cmd == "serve" && len(args) > 0 && (args[0] == "--version" || args[0] == "-version") {
		// the version, or the build on main.
		os.Stdout.WriteString(versionLine() + "\n")
		return
	}
	if cmd == "version" {
		// the deployer on live hosts reads a new build's id over a pipe
		// with `fyrd version` and checks HasPrefix(out, id); keep bare BuildID
		// on non-TTY stdout so self-updates stay compatible, while aligning
		// interactive terminal output with `fyrd --version` and `fyr version`.
		os.Stdout.WriteString(fyrdVersionOutput(isTerminal(os.Stdout)) + "\n")
		return
	}
	fl := flag.NewFlagSet(cmd, flag.ExitOnError)
	data := fl.String("data", filepath.Join(home(), ".local", "share", "fyr"), "data directory")
	cfgPath := fl.String("config", filepath.Join(home(), ".config", "fyr", "config.json"), "config file")
	listen := fl.String("listen", "", "listen address (loopback only), default from config or 127.0.0.1:7777")
	webDir := fl.String("web", "", "serve the client from this directory instead of the embedded build (development)")
	ownerLogin := fl.String("owner-login", "", "Tailscale login allowed over the tailnet (default from config ownerLogin)")
	role := fl.String("role", "", "host, front or both (default from config role, else both)")
	hostsFlag := fl.String("hosts", "", "ignored, with a note (V0.observe-gone): a front follows the hosts it is paired with")
	// the tailnet discovery that probed these is gone; the flag is
	// still accepted, so a unit that passes it starts.
	peersFlag := fl.String("peers", "", "ignored (V0.123's discovery was removed; installs pair instead)")
	runnerFlag := fl.String("runner", "", "use this runner socket even when it is not this install's launcher's (#167; development)")
	hostListen := fl.String("host-listen", "", "ignored, with a note (V0.observe-gone): other installs reach a host over its peer port")
	wellKnownListen := fl.String("well-known-listen", "", "answer only /.well-known/fyr on this loopback address, for Tailscale Serve over TCP (default from config wellKnownListen)")
	fl.Parse(args)

	// #167: the launcher's variables name the live install. Take them out
	// of the environment before anything starts, so no agent or test
	// inherits them, and keep only what belongs to this data folder and a
	// parent that is its launcher.
	if le, dropped := launchenv.Init(*data, *runnerFlag); len(dropped) > 0 {
		log.Printf("launcher: not this install's, left alone: %s", strings.Join(dropped, "; "))
	} else if le.Launcher {
		log.Printf("launcher: pid %d, runner %q", os.Getppid(), le.Runner)
	}
	// github.env's token is the updater's; take it out
	// of the environment before anything starts, so gh (Setup, polls, the
	// agents) uses its own login and `gh auth login` can run.
	updaterToken = deploy.TakeEnvToken()
	os.MkdirAll(*data, 0o700)
	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	// A systemd unit has a minimal PATH; agents need the user's tools: the
	// config's agentPath, the login shell's PATH and
	// the profile folders that exist (decision 0007).
	if u := os.Getenv("USER"); u != "" || home() != "" {
		if u == "" {
			u = filepath.Base(home())
		}
		login, err := agent.LoginPath(agent.LoginShell(u), loginShellWait)
		if err != nil {
			log.Printf("agent PATH: no login shell PATH (%v); the unit's PATH and agentPath only", err)
		}
		os.Setenv("PATH", agent.AgentPath(agent.PathInput{Config: cfg.AgentPath, Unit: os.Getenv("PATH"), Login: login,
			Home: home(), User: u, Exists: agent.DirExists}))
	}
	// Decision 0037: tools installed by the setup wizard (e.g. gh into <data>/tools).
	setup.EnsureToolsOnPath(filepath.Join(*data, "tools"))
	if err := cfg.override(*listen, *ownerLogin, *role, *hostsFlag, *hostListen); err != nil {
		log.Fatal(err)
	}
	if *peersFlag != "" || len(cfg.Peers) > 0 {
		log.Printf("peers: ignored; the old discovery is gone, installs pair instead (fyr pair; V0.retire-discovery)")
	}
	if *wellKnownListen != "" {
		cfg.WellKnownListen = *wellKnownListen
	}
	// every problem is said once, here, before any
	// wiring; a fatal one stops fyrd.
	problems := cfg.validate()
	for _, p := range problems {
		log.Printf("config: %v", p)
	}
	if err := fatalProblem(problems); err != nil {
		log.Fatalf("config: %v", err)
	}
	var webFS fs.FS = web.Dist()
	if *webDir != "" {
		webFS = os.DirFS(*webDir)
	}
	if cmd == "selftest" {
		selftest(*data, webFS)
		return
	}
	hostName, _ := os.Hostname()
	if cfg.Name != "" {
		hostName = cfg.Name
	}
	if cfg.Role == "front" {
		if cmd != "serve" {
			log.Fatalf("%s needs the host role", cmd)
		}
		serveFront(cfg, webFS, hostName, *data)
		return
	}
	// the daemon moves to server/ before it starts anything; every
	// agent then starts in agents/<thread>/. Off (and logged) without the
	// module's cgroups or a delegated cgroup.
	var tree *cgroup.Tree
	if cmd == "serve" {
		budget := cgroup.Budget{}
		if cfg.Cgroups != nil {
			budget = *cfg.Cgroups
		}
		tree = cgroup.Setup(cgroup.Options{Budget: budget, Logf: log.Printf, OomdLimit: cgroup.UnitOomdLimit})
	}
	// the launcher's runner holds the agent processes. Its list
	// comes before the restart repair, which leaves their runs live.
	var rn *kept
	if cmd == "serve" {
		rn = keptProcs(launchenv.Current().Runner)
	}
	if code := runHost(cmd, cfg, webFS, hostName, *data, tree, rn); code != 0 {
		os.Exit(code)
	}
}

// runHost opens the host store and runs cmd, returning the exit code so all
// defers (SQLite WAL close, headless Chrome cleanup) complete before os.Exit.
func runHost(cmd string, cfg config, webFS fs.FS, hostName, data string, tree *cgroup.Tree, rn *kept) int {
	h := openHost(cfg, data, rn.threads())
	defer h.st.Close()
	switch cmd {
	case "serve":
		return h.serve(cfg, webFS, hostName, data, tree, rn)
	default:
		log.Fatalf("unknown command %q", cmd)
		return 1
	}
}

// rootRelayCmd is the subcommand that runs roothelper.Relay.
const rootRelayCmd = "root-relay"

// serve runs the host until a signal: its agents, effects and pollers, the
// host protocol, and in role both the front on the same port. It
// returns the process exit code so deferred cleanups run before os.Exit.
//
// It is fyrd's composition root: each wire* step takes what it needs as
// arguments and returns what it makes, so the order below is the start order
// and a step cannot use a part before it is made.
func (h *host) serve(cfg config, webFS fs.FS, hostName, data string, tree *cgroup.Tree, rn *kept) int {
	eng := h.eng
	ln := listenLoopback(cfg.Listen)
	att := &attach.Store{Dir: filepath.Join(data, "attachments")}
	eng.Attach = att
	// screenshots for the show tool, with one Chrome started on demand.
	if bin := preview.FindChrome(); bin != "" {
		shooter := &preview.Chrome{Bin: bin, Dir: filepath.Join(data, "chrome")}
		eng.Shooter = shooter
		defer shooter.Close()
	} else {
		log.Printf("show: no Chrome on PATH; screenshots are off")
	}
	b := hostBase{cfg: cfg, h: h, eng: eng, reg: h.reg, webFS: webFS, hostName: hostName, data: data, tree: tree, rn: rn, ln: ln, att: att}
	quotas, quotaList := wireQuota(b)
	accountOf := accountsOf(h, quotaList)
	meter := wireUsage(b, quotas, accountOf)
	mgr, mcpSrv := wireAgents(b, quotas, meter, accountOf)
	wireProjects(b, mgr)
	hp := wireHeavy(b, mgr)
	wireGuard(b, mgr, hp)
	eng.ResumeFreezeAll() // a freeze the owner left holds across the restart
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go cfg.watch.run(ctx, cfg.configEvery()) // say when the config changed under fyrd
	// SIGHUP stops with exit 75: the launcher switches to a next build that
	// scripts/update.sh linked (with its probation and rollback), or restarts
	// the current one.
	var hup atomic.Bool
	hupc := make(chan os.Signal, 1)
	signal.Notify(hupc, syscall.SIGHUP)
	defer signal.Stop(hupc)
	go func() {
		select {
		case <-hupc:
			hup.Store(true)
			stop()
		case <-ctx.Done():
		}
	}()
	// The setup checker reads the peer environment, which wireListeners makes.
	var peerEnv atomic.Pointer[peer.Env]
	wireSleep(ctx, b, hp) // V0.sleep-hold
	dep, gh, setupChecker := wireDeploy(ctx, stop, b, hp.pool, peerEnv.Load)
	wireBackground(ctx, b, mgr, hp.sampler, dep, gh)
	key := installKey(data)
	srv := hostServer(b, key.ID(), hostAPI{mgr: mgr, mcpSrv: mcpSrv, quotas: quotas, meter: meter, accountOf: accountOf,
		sampler: hp.sampler, dep: dep, gh: gh, setup: setupChecker})
	fe, srvs := wireListeners(ctx, b, key, srv, dep, hostBusy(mgr, hp.jobs, dep), &peerEnv)

	<-ctx.Done()
	log.Printf("shutting down")
	hardStop(time.After(shutdownLimit), func() int { return exitCode(&hup, dep) }, os.Exit)
	mgr.Closing()              // before the servers drain: an agent that dies now died with the host
	hp.stops.ResumeStopped()   // non-cgroup hosts: resume guard-stopped processes
	hp.groups.ThawAtShutdown() // cgroup hosts: thaw guard-frozen leaves (owner FreezeAll stays frozen across restarts)
	mcpSrv.Close()             // each CLI connects again to the next fyrd
	sctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
	defer cancel()
	srvs.shutdown(sctx)
	if fe != nil {
		<-fe.done // the front's cache is written
	}
	mgr.StopAll()
	eng.Close()
	return exitCode(&hup, dep)
}

// exitCode tells the launcher what to do next: a reload or a deploy starts
// fyrd again.
func exitCode(hup *atomic.Bool, dep *deploy.Deployer) int {
	if hup.Load() {
		return deploy.ExitDeploy
	}
	return dep.ExitCode()
}

// hardStop ends the process when limit fires, whatever its shutdown still
// waits for (V0.update-waits-for-work): the servers are closed by then, so
// each second more is one the owner is without Fyr.
func hardStop(limit <-chan time.Time, code func() int, exit func(int)) {
	go func() {
		<-limit
		log.Printf("shutdown: not done in time; Fyr stops now")
		exit(code())
	}()
}

// serveFront runs fyrd as a front only: the client and the browser
// API, from the configured hosts; no threads, no store.
func serveFront(cfg config, webFS fs.FS, name, data string) {
	// a front keeps device data only (push keys and subscriptions).
	st, err := store.Open(filepath.Join(data, "fyr.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	ln := listenLoopback(cfg.Listen)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go cfg.watch.run(ctx, cfg.configEvery()) // say when the config changed under fyrd
	key := installKey(data)
	primary := &servers{}
	extra := &servers{onErr: func(error) {}} // a side socket that stops does not end a front
	defer extra.close()
	fe := runFront(ctx, frontRun{
		parts: frontParts{cfg: cfg, webFS: webFS, name: name, data: data, key: key, st: st, auth: openAuth(st, cfg.stepUp())},
		side:  peerwire.NewSide(peerConfig(cfg), data, name, key),
		ln:    ln, health: []deploy.Check{storeHealthy(st), webHealthy(webFS), cfg.watch.health},
		main: primary, sockets: extra})
	log.Printf("build %s (front) listening on http://%s; it follows the hosts it is paired with", BuildID(), ln.Addr())
	deploy.MarkReady(ln.Addr().String())
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
	defer cancel()
	primary.shutdown(sctx)
	<-fe.done // the cache is written
}

// kept is the launcher's runner and the processes it held at the start.
type kept struct {
	rc    *runner.Client
	procs []runner.Proc
}

// keptProcs asks the runner at sock for its processes. Without a runner, or
// with one this build cannot speak to, it returns nil and the agents run as
// fyrd's children (a deploy then drains).
func keptProcs(sock string) *kept {
	if sock == "" {
		return nil
	}
	rc := &runner.Client{Path: sock}
	procs, err := rc.ListWait(runnerListWait) // never miss a kept process
	if err != nil {
		log.Printf("runner: %v; agents run as fyrd's children", err)
		return nil
	}
	log.Printf("runner: %s holds %d agent processes", sock, len(procs))
	return &kept{rc: rc, procs: procs}
}

func (k *kept) threads() map[string]bool {
	if k == nil {
		return nil
	}
	return agent.Kept(k.procs)
}

func (k *kept) client() *runner.Client {
	if k == nil {
		return nil
	}
	return k.rc
}

// checkModels asks each provider that can run for its models once a day: a minute after the start, then every hour for the ones due.
func checkModels(ctx context.Context, reg *provider.Registry) {
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		reg.CheckDaily(time.Now())
		t.Reset(time.Hour)
	}
}

// releaseKey is the key releases verify with, for Settings → Updates: its fingerprint, whether it is built in, and why
// it is not a key.
func releaseKey(r *deploy.Releases) server.ReleaseKey {
	fp, builtIn, err := r.KeyInfo()
	k := server.ReleaseKey{Fingerprint: fp, BuiltIn: builtIn}
	if err != nil {
		k.Error = "updateKey is not an ed25519 public key"
	}
	return k
}
