package engine

// Run requests: run_request, the live runner that streams a
// script's output into its run, Stop, and root through pkexec.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/proc"
)

// LiveScriptRunner runs a script and calls out with its output so far as
// it grows; tests replace it.
type LiveScriptRunner func(ctx context.Context, dir string, argv []string, out func(string)) (string, int, error)

// runScriptLive runs argv in dir and calls out with the whole output so
// far, at most once a second and once at the end.
func runScriptLive(ctx context.Context, dir string, argv []string, out func(string)) (string, int, error) {
	cmd := proc.Command(ctx, argv[0], argv[1:]...) // #39: the limit stops what the script started too
	cmd.Dir = dir
	var mu sync.Mutex
	var b bytes.Buffer
	w := lockedWriter{mu: &mu, b: &b}
	cmd.Stdout, cmd.Stderr = w, w
	snapshot := func() string { mu.Lock(); defer mu.Unlock(); return b.String() }
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		last := ""
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if s := snapshot(); s != last && out != nil {
					last = s
					out(s)
				}
			}
		}
	}()
	err := cmd.Run()
	close(done)
	exit := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		exit = ee.ExitCode()
	} else if err != nil {
		exit = -1
		fmt.Fprintf(w, "\n%v", err)
	}
	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(w, "\nstopped after the time limit")
	}
	s := snapshot()
	if out != nil {
		out(s)
	}
	return s, exit, err
}

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

// defaultPressLimit is a press's time limit when its action names none.
const defaultPressLimit = 10 * time.Minute

// pressKey names one running press.
func pressKey(thread, on, action string) string { return thread + "\x00" + on + "\x00" + action }

type pressRun struct {
	cancel  context.CancelFunc
	stopped bool
}

// runPress runs a script press: root through pkexec, its output streamed
// into the run, stoppable by action.stop.
func (e *Engine) runPress(threadID string, ef core.Effect) (string, int, error) {
	sc := ef.AsScript().Script
	limit := time.Duration(sc.TimeoutSec) * time.Second
	if limit == 0 {
		limit = defaultPressLimit
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	argv := sc.Argv
	if !sc.Root && e.FolderEnv != nil {
		argv = e.FolderEnv(sc.Dir, argv)
	}
	if sc.Root && sc.Approval == nil {
		argv = e.RootArgv(sc.Dir, argv)
	}
	var r *pressRun
	if ef.Press != nil {
		r = &pressRun{cancel: cancel}
		k := pressKey(threadID, ef.Press.On, ef.Press.Action.ID)
		e.pressMu.Lock()
		if e.presses == nil {
			e.presses = map[string]*pressRun{}
		}
		e.presses[k] = r
		e.pressMu.Unlock()
		defer func() {
			e.pressMu.Lock()
			if e.presses[k] == r {
				delete(e.presses, k)
			}
			e.pressMu.Unlock()
		}()
	}
	if ef.Press != nil && ef.Press.Action.Request {
		after := e.LongRunAfter
		if after == 0 {
			after = core.LongRunAfter
		}
		t := time.AfterFunc(after, func() {
			e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindActionLong, Thread: threadID,
				Args: core.ActionLongArgs{On: ef.Press.On, Action: ef.Press.Action.ID}})
		})
		defer t.Stop()
	}
	var out string
	var exit int
	var err error
	switch {
	case sc.Approval != nil:
		// approved with a passkey, through the root helper only.
		var feed func(string)
		if ef.Press != nil {
			feed = func(s string) {
				e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindActionOutput, Thread: threadID,
					Args: core.ActionOutputArgs{On: ef.Press.On, Action: ef.Press.Action.ID, Output: s}})
			}
		}
		if !sc.Root {
			out, exit, err = "", -1, errors.New("a root approval on a script that is not root")
			break
		}
		out, exit, err = e.RunRootApproved(ctx.Done(), threadID, ef, feed)
		if ctx.Err() == context.DeadlineExceeded {
			out += "\nstopped after the time limit"
		}
	case e.Scripts != nil:
		out, exit, err = e.Scripts(ctx, sc.Dir, argv)
	default:
		var feed func(string)
		if ef.Press != nil {
			feed = func(s string) {
				e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindActionOutput, Thread: threadID,
					Args: core.ActionOutputArgs{On: ef.Press.On, Action: ef.Press.Action.ID, Output: s}})
			}
		}
		run := ctx
		if !sc.Root { // a root run's pkexec is placed by RootArgv, where polkit finds the owner's session
			run = e.Place.In(ctx)
		}
		if len(sc.Env) > 0 && e.LiveScripts == nil {
			out, exit, err = runScriptLiveEnv(run, sc.Dir, argv, sc.Env, feed)
		} else {
			live := e.LiveScripts
			if live == nil {
				live = runScriptLive
			}
			out, exit, err = live(run, sc.Dir, argv, feed)
		}
	}
	if r != nil {
		e.pressMu.Lock()
		stopped := r.stopped
		e.pressMu.Unlock()
		if stopped {
			out = strings.TrimRight(out, "\n") + "\n" + core.StoppedText
			if err == nil {
				err = errors.New(core.StoppedText)
			}
		}
	}
	return out, exit, err
}

// stopPress stops a running press (action.stop).
func (e *Engine) stopPress(threadID string, p *core.Press) {
	e.pressMu.Lock()
	defer e.pressMu.Unlock()
	if r := e.presses[pressKey(threadID, p.On, p.Action.ID)]; r != nil {
		r.stopped = true
		r.cancel()
	}
}
