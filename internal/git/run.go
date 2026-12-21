package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/meros/fyr/internal/proc"
)

// Opts are the few ways Fyr's git calls differ in their environment.
type Opts struct {
	// NoOptionalLocks: a look at a repository never rewrites its index
	// (GIT_OPTIONAL_LOCKS=0), so it never contends with an agent's own git
	// commands and never counts as work in the worktree.
	NoOptionalLocks bool
	// SSHBatch: ssh never asks for a password or a host-key answer
	// (BatchMode=yes), for a call that reaches a remote over ssh.
	SSHBatch bool
}

// Argv is the command line of git in dir with args: git -C dir args...
// For a runner that takes a command line. An empty dir leaves -C out.
func Argv(dir string, args ...string) []string {
	argv := []string{"git"}
	if dir != "" {
		argv = append(argv, "-C", dir)
	}
	return append(argv, args...)
}

// Env is the environment of a git child: the process environment plus the
// settings every Fyr git call shares, no terminal prompt
// (GIT_TERMINAL_PROMPT=0) and git's messages in C locale (LC_ALL=C) so a
// caller can read them, and the options o asks for. A runner that takes a
// command line sets it on a command whose args[0] is git.
func Env(o Opts) []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	if o.NoOptionalLocks {
		env = append(env, "GIT_OPTIONAL_LOCKS=0")
	}
	if o.SSHBatch {
		env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	return env
}

// Cmd is proc.Command running git in dir (git -C dir; no -C when dir is
// empty) with the environment Env(o). A setting not in Opts is set by the
// caller on the returned command's Env.
func Cmd(ctx context.Context, dir string, o Opts, args ...string) *exec.Cmd {
	argv := Argv(dir, args...)
	cmd := proc.Command(ctx, argv[0], argv[1:]...)
	cmd.Env = Env(o)
	return cmd
}

// Run runs git in dir and returns its trimmed stdout; an error carries git's
// own message (its stderr) when it wrote one.
func Run(ctx context.Context, dir string, o Opts, args ...string) (string, error) {
	cmd := Cmd(ctx, dir, o, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}
