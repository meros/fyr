package rootrun

// a root press reaches the owner's polkit agent when
// fyrd runs as a system service.
//
// pkexec's polkit subject is its parent process. polkitd maps the subject to
// a login session (sd_pid_get_session), else to the display session of the
// subject's owner uid (sd_pid_get_owner_uid), and asks the agent registered
// for that session. The owner uid comes from the cgroup: the slice must be
// user-UID.slice. fyrd in system.slice/fyr.service or fyr.slice has neither,
// so pkexec finds no agent, falls back to its text agent, finds no tty and
// exits 127. Started inside a scope of the owner's user manager
// (systemd-run --user --scope), under user-UID.slice, the subject has an
// owner and polkit asks the graphical session's agent. The `sh -c '"$@";
// exit $?'` keeps a shell between: it does not exec pkexec, so pkexec's
// parent is that shell in the user scope, not fyrd.
//
// Stop is as before: the scope runs in the press's process group (systemd-run
// --scope execs in place), so the cancel kills the shell and pkexec while it
// is still the owner's; once pkexec runs the script as root the owner could
// not kill it before either. An empty scope goes away by itself.

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Scope is how this host starts pkexec so polkit finds the owner's session.
type Scope struct {
	// Wrap is what env runs before pkexec to start it in a scope of the
	// owner's user manager; nil when pkexec runs directly.
	Wrap []string
	// Session is false when fyrd is outside the owner's sessions and no
	// wrap is possible: polkit then has no agent to ask.
	Session bool
}

// ReadScope reads fyrd's cgroup, systemd-run and the user manager's bus.
func ReadScope() Scope {
	cg, _ := os.ReadFile("/proc/self/cgroup")
	uid := os.Getuid()
	runtime := "/run/user/" + strconv.Itoa(uid)
	run, err := exec.LookPath("systemd-run")
	if err != nil {
		run = ""
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		sh = "/bin/sh"
	}
	_, busErr := os.Stat(runtime + "/bus")
	return scopeFrom(string(cg), uid, runtime, busErr == nil, run, sh)
}

// scopeFrom decides from /proc/self/cgroup's text, this uid, the user's
// runtime folder, whether its user bus exists and systemd-run's path ("" when
// it is not installed). A host without cgroup v2 (not Linux) runs pkexec
// directly, as before.
func scopeFrom(cgroup string, uid int, runtime string, bus bool, systemdRun, sh string) Scope {
	path, ok := "", false
	for _, line := range strings.Split(cgroup, "\n") {
		if p, found := strings.CutPrefix(line, "0::"); found {
			path, ok = p, true
		}
	}
	if !ok || cgroupOwner(path) == uid {
		return Scope{Session: true}
	}
	if systemdRun == "" || !bus {
		return Scope{}
	}
	return Scope{Session: true, Wrap: []string{
		"XDG_RUNTIME_DIR=" + runtime, "DBUS_SESSION_BUS_ADDRESS=unix:path=" + runtime + "/bus",
		systemdRun, "--user", "--scope", "--quiet", "--collect", "--",
		sh, "-c", `"$@"; exit $?`, "sh",
	}}
}

// cgroupOwner is the uid systemd reads from a cgroup path
// (cg_path_get_owner_uid): the right-most slice of the leading run of
// slices, when it is user-UID.slice; -1 otherwise.
func cgroupOwner(path string) int {
	slice := ""
	for _, c := range strings.Split(strings.Trim(path, "/"), "/") {
		if !strings.HasSuffix(c, ".slice") {
			break
		}
		slice = c
	}
	n, ok := strings.CutPrefix(strings.TrimSuffix(slice, ".slice"), "user-")
	if !ok {
		return -1
	}
	uid, err := strconv.Atoi(n)
	if err != nil || fmt.Sprint(uid) != n {
		return -1
	}
	return uid
}

// Argv builds the command line that runs argv as root through pkexec, in dir,
// with this host's PATH (pkexec starts from a minimal environment and its own
// folder). A wrap (Scope.Wrap) starts pkexec in the owner's user scope first;
// keeper, when given, is the command that runs pkexec there and outlives fyrd.
func Argv(dir string, argv []string, env, path string, wrap, keeper []string) []string {
	var out []string
	if len(wrap) > 0 {
		out = append([]string{env}, wrap...)
	}
	out = append(out, keeper...)
	out = append(out, "pkexec", env, "--chdir="+dir, "PATH="+path)
	return append(out, argv...)
}

// wrapNow is the env command and what starts a command in the owner's user
// scope now (RootWrap when set).
func (r *Root) wrapNow() (env string, wrap []string) {
	env, err := exec.LookPath("env")
	if err != nil {
		env = "/usr/bin/env"
	}
	if r.RootWrap != nil {
		return env, r.RootWrap()
	}
	return env, ReadScope().Wrap
}

// RootArgv wraps argv to run as root through pkexec in dir using this host's
// env, PATH, and user scope wrap (or RootWrap when set); keeper as in Argv.
func (r *Root) RootArgv(dir string, argv, keeper []string) []string {
	env, wrap := r.wrapNow()
	return Argv(dir, argv, env, os.Getenv("PATH"), wrap, keeper)
}
