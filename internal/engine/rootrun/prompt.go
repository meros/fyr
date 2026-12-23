package rootrun

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/meros/fyr/internal/proc"
	"github.com/meros/fyr/internal/procfs"
)

// prompt is why a root request cannot ask for the owner's password on this
// host, or "" when it can (V0.149 (4)). Read at most every 30 s. It reads
// /proc and calls the RootPrompt hook, so it is never called under Engine.mu
// (V0.root-prompt-off-lock); it keeps what it read for the DTOs.
func (r *Root) prompt() string {
	why := r.readPrompt()
	r.shown.Store(&why)
	return why
}

func (r *Root) readPrompt() string {
	if r.RootPrompt != nil {
		return r.RootPrompt()
	}
	r.promptMu.Lock()
	defer r.promptMu.Unlock()
	if time.Since(r.promptAt) < 30*time.Second && !r.promptAt.IsZero() {
		return r.promptWhy
	}
	r.promptWhy, r.promptAt = promptFrom(myProcessNames(), proc.PkexecInstalled(), ReadScope().Session), time.Now()
	return r.promptWhy
}

// RootPromptShown returns the last cached prompt reason without taking any
// lock (V0.root-prompt-off-lock), safe to call under Engine.mu while building
// thread DTOs.
func (r *Root) RootPromptShown() string {
	if p := r.shown.Load(); p != nil {
		return *p
	}
	return ""
}

// RefreshRootPrompt re-reads the root prompt outside Engine.mu and reports
// whether it changed from the last value shown on DTOs (V0.root-prompt-off-lock).
func (r *Root) RefreshRootPrompt() bool {
	old := r.shown.Load()
	return old == nil || *old != r.prompt()
}

// RootPromptWhy is why nothing can run as root here, for tools.Host: no
// password prompt on this host AND no passkey in its helper (V0.root-any-host).
func (r *Root) RootPromptWhy() string {
	why := r.prompt()
	if why != "" && len(r.RootInfo().Keys) > 0 {
		return ""
	}
	return why
}

// promptFrom decides from the command lines of the owner's processes
// (the program's base name, then its arguments) and whether pkexec is
// installed. An agent is a process whose command line names polkit and an
// agent ("polkit-gnome-authentication-agent-1", "swaypplet polkit-agent"),
// or lxpolkit; polkitd and the helper that runs during a prompt are not.
// session is false when pkexec could not reach any login session from fyrd
// (Scope), so an agent that runs is never asked (V0.root-user-scope).
func promptFrom(cmdlines []string, pkexec, session bool) string {
	if !pkexec {
		return "pkexec is not installed"
	}
	if !session {
		return "Fyr runs outside your login session and cannot start pkexec in your user manager (systemd-run --user), so polkit has no agent to ask"
	}
	for _, c := range cmdlines {
		c = strings.ToLower(c)
		prog, _, _ := strings.Cut(c, " ")
		if strings.HasPrefix(prog, "polkit-agent-helper") || prog == "polkitd" {
			continue
		}
		if (strings.Contains(c, "polkit") && (strings.Contains(c, "agent") || strings.Contains(c, "auth"))) || prog == "lxpolkit" {
			return ""
		}
	}
	return "no polkit authentication agent runs in your session"
}

// myProcessNames are the command lines of this user's processes, from
// /proc (Linux), the program as its base name; none elsewhere.
func myProcessNames() []string { return processNames(procfs.Default, os.Getuid()) }

// processNames are the command lines of uid's processes under the proc root,
// the program as its base name. A zombie runs nothing and is left out.
func processNames(root string, uid int) []string {
	var out []string
	procfs.EachPID(root, func(pid int) {
		st, err := os.Stat(procfs.Path(root, pid, ""))
		if err != nil || !ownedBy(st, uid) {
			return
		}
		args := procfs.Argv(root, pid)
		if len(args) == 0 {
			return
		}
		args[0] = filepath.Base(args[0])
		out = append(out, strings.Join(args, " "))
	})
	return out
}
