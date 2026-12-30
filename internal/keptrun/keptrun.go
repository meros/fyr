// Package keptrun runs a command so that it outlives fyrd
// (V0.update-waits-for-work). The command writes to files and not to pipes of
// fyrd, under a small shell that writes its exit code when it ends. The
// folder <Dir>/<id> of one command holds
//
//	run.json  its process group and its time limit
//	out       what it printed
//	exit      its exit code and a newline, once it ended
//	lock      held by the shell for as long as it lives (flock)
//
// A fyrd that stops lets go of the command; the next one follows it to its
// end. The lock and not the pid says whether it lives, so a pid the system
// gave to another process is never taken for it.
package keptrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/meros/fyr/internal/fsutil"
	"github.com/meros/fyr/internal/proc"
)

// ErrDetached: this fyrd stops, and the command goes on for the next one.
var ErrDetached = errors.New("fyrd stops; the command goes on")

// ErrUnseen: the command was gone, with no exit code, when Fyr looked again.
var ErrUnseen = errors.New("the command stopped while Fyr did not run, and left no exit code")

const (
	poll      = time.Second // how often the output, and an adopted command's end, are read
	maxOutput = 1 << 20     // how much of the end of the output is read
)

// keeper runs its arguments after the folder and writes their exit code. The
// command does not get the lock (3): a daemon it leaves would hold it.
const keeper = `d=$1; shift; "$@" 3>&-; echo $? >"$d/exit"`

// Runs are the kept commands of one host.
type Runs struct {
	// Dir holds a folder for each command; "" keeps none.
	Dir string
	// Poll is how often a running command is looked at; 0 is a second.
	Poll time.Duration
}

// Cmd is how to start a command.
type Cmd struct {
	// Argv makes the command line from the keeper's, which goes right before
	// the command itself: a scope that must hold both goes before it.
	Argv  func(keeper []string) []string
	Dir   string
	Env   []string // added to fyrd's
	Stdin io.Reader
	Files []*os.File // the command's descriptors from 4 on; Start closes them
}

// Meta is what the next fyrd must know of a command.
type Meta struct {
	Pgid     int       `json:"pgid"`
	Started  time.Time `json:"started"`
	Deadline time.Time `json:"deadline"`
}

func (r Runs) path(id, name string) string { return filepath.Join(r.Dir, filepath.Base(id), name) }

// Start starts c as id and follows it to its end, to ctx's end, which kills
// it, or to stopping's, which leaves it running (ErrDetached). feed hears the
// output so far as it grows.
func (r Runs) Start(ctx context.Context, stopping <-chan struct{}, id string, c Cmd, feed func(string)) (string, int, error) {
	dir := r.path(id, "")
	closeFiles := func() {
		for _, f := range c.Files {
			f.Close()
		}
	}
	defer closeFiles()
	fail := func(err error) (string, int, error) {
		os.RemoveAll(dir)
		return err.Error(), -1, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	out, err := os.OpenFile(r.path(id, "out"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fail(err)
	}
	defer out.Close()
	lock, err := os.OpenFile(r.path(id, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fail(err)
	}
	defer lock.Close() // from here the shell's copy holds the lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fail(err)
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		sh = "/bin/sh"
	}
	argv := c.Argv([]string{sh, "-c", keeper, "fyr-run", dir})
	// Not ctx itself: its cancel after this call returns would kill the
	// command that a stopping fyrd leaves running.
	cmd := proc.Command(context.WithoutCancel(ctx), argv[0], argv[1:]...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Dir, c.Stdin, out, out
	cmd.ExtraFiles = append([]*os.File{lock}, c.Files...)
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	closeFiles() // only the command's copies count now: its end closes a relay's connection
	m := Meta{Pgid: cmd.Process.Pid, Started: time.Now()}
	m.Deadline, _ = ctx.Deadline()
	b, _ := json.Marshal(m)
	if err := fsutil.WriteAtomic(r.path(id, "run.json"), b, 0o600); err != nil {
		log.Printf("run %s: %v; Fyr will not find it after a restart", id, err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	return r.follow(ctx, stopping, id, m.Pgid, ended, feed)
}

// Left is the command id that an earlier fyrd started; false when there is
// none.
func (r Runs) Left(id string) (Meta, bool) {
	var m Meta
	if r.Dir == "" || id == "" {
		return m, false
	}
	b, err := os.ReadFile(r.path(id, "run.json"))
	return m, err == nil && json.Unmarshal(b, &m) == nil && m.Pgid > 1
}

// Follow is Start's second half for a command that Left found.
func (r Runs) Follow(ctx context.Context, stopping <-chan struct{}, id string, m Meta, feed func(string)) (string, int, error) {
	return r.follow(ctx, stopping, id, m.Pgid, nil, feed)
}

// follow: ended hears the end of a child of this fyrd; nil for one an earlier
// fyrd started, whose lock says it.
func (r Runs) follow(ctx context.Context, stopping <-chan struct{}, id string, pgid int, ended <-chan error, feed func(string)) (string, int, error) {
	every := r.Poll
	if every == 0 {
		every = poll
	}
	t := time.NewTicker(every)
	defer t.Stop()
	last := ""
	tell := func() string {
		s := tail(r.path(id, "out"), maxOutput)
		if s != last && feed != nil {
			feed(s)
		}
		last = s
		return s
	}
	kill := ctx.Done()
	var werr error
	for over := ended == nil && !r.lives(id); !over; {
		select {
		case <-stopping:
			return "", 0, ErrDetached
		case <-kill:
			kill = nil // once; its end comes by ended or the lock
			if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				log.Printf("run %s: stop: %v", id, err)
			}
		case werr = <-ended:
			over = true
		case <-t.C:
			tell()
			over = ended == nil && !r.lives(id)
		}
	}
	out := tell()
	exit, whole := r.exit(id)
	var ee *exec.ExitError
	switch {
	case whole && exit == 0:
		return out, 0, nil
	case ctx.Err() == context.DeadlineExceeded:
		return out + "\nstopped after the time limit", -1, ctx.Err()
	case ctx.Err() != nil:
		return out, -1, ctx.Err()
	case whole:
		return out, exit, fmt.Errorf("exit status %d", exit)
	case errors.As(werr, &ee):
		return out, ee.ExitCode(), werr
	case werr != nil:
		return out + "\n" + werr.Error(), -1, werr
	}
	return out, -1, ErrUnseen
}

// lives: the shell that keeps the command still holds its lock.
func (r Runs) lives(id string) bool {
	f, err := os.Open(r.path(id, "lock"))
	if err != nil {
		return false
	}
	defer f.Close()
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

// exit is the exit code the shell wrote; false until its line is whole.
func (r Runs) exit(id string) (int, bool) {
	b, _ := os.ReadFile(r.path(id, "exit"))
	line, whole := bytes.CutSuffix(b, []byte("\n"))
	n, err := strconv.Atoi(string(line))
	return n, whole && err == nil
}

// tail is the last n bytes of the file at p.
func tail(p string, n int64) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > n {
		f.Seek(-n, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, n))
	return strings.ToValidUTF8(string(b), "")
}

// Forget removes id's folder, once its result is stored.
func (r Runs) Forget(id string) {
	if r.Dir != "" && id != "" {
		os.RemoveAll(r.path(id, ""))
	}
}

// Sweep removes the folders of ended commands that keep does not name.
func (r Runs) Sweep(keep map[string]bool) {
	if r.Dir == "" {
		return
	}
	ds, _ := os.ReadDir(r.Dir)
	for _, d := range ds {
		if !keep[d.Name()] && !r.lives(d.Name()) {
			r.Forget(d.Name())
		}
	}
}
