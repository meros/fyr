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
	"github.com/meros/fyr/internal/keptrun"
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
	ctx     context.Context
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
	argv := sc.Argv
	if !sc.Root && e.FolderEnv != nil {
		argv = e.FolderEnv(sc.Dir, argv)
	}
	kept := keepsCommand(e, ef)
	if sc.Root && sc.Approval == nil && !kept {
		argv = e.RootArgv(sc.Dir, argv, nil)
	}
	return followPress(e, threadID, ef, e.openPress(threadID, ef, time.Now().Add(limit)), 0, func(ctx context.Context, feed func(string)) (string, int, error) {
		run := ctx
		if !sc.Root { // a root run's pkexec is placed by RootArgv, where polkit finds the owner's session
			run = e.Place.In(ctx)
		}
		switch {
		case sc.Approval != nil && !sc.Root:
			return "", -1, errors.New("a root approval on a script that is not root")
		case sc.Approval != nil && kept:
			// approved with a passkey, through the root helper only; the relay
			// holds its connection, so it goes on without this fyrd.
			rel, out, err := e.RootRelayed(threadID, ef, e.RootRelay)
			if err != nil {
				return out, -1, err
			}
			return e.Commands.Start(run, e.context().Done(), ef.ID, rel, feed)
		case sc.Approval != nil:
			out, exit, err := e.RunRootApproved(ctx.Done(), threadID, ef, feed)
			if ctx.Err() == context.DeadlineExceeded {
				out += "\nstopped after the time limit"
			}
			return out, exit, err
		case kept:
			line := func(keeper []string) []string {
				if sc.Root {
					return e.RootArgv(sc.Dir, argv, keeper)
				}
				return append(keeper, argv...)
			}
			return e.Commands.Start(run, e.context().Done(), ef.ID, keptrun.Cmd{Argv: line, Dir: sc.Dir, Env: sc.Env}, feed)
		case e.Scripts != nil:
			return e.Scripts(ctx, sc.Dir, argv)
		case len(sc.Env) > 0 && e.LiveScripts == nil:
			return runScriptLiveEnv(run, sc.Dir, argv, sc.Env, feed)
		case e.LiveScripts != nil:
			return e.LiveScripts(run, sc.Dir, argv, feed)
		}
		return runScriptLive(run, sc.Dir, argv, feed)
	})
}

// openPress makes the context of a press that ends at deadline, and lets
// action.stop reach it from here on. followPress closes it.
func (o *OwnWork) openPress(threadID string, ef core.Effect, deadline time.Time) *pressRun {
	r := &pressRun{}
	r.ctx, r.cancel = context.WithDeadline(context.Background(), deadline)
	if ef.Press != nil {
		o.pressMu.Lock()
		defer o.pressMu.Unlock()
		if o.presses == nil {
			o.presses = map[string]*pressRun{}
		}
		o.presses[pressKey(threadID, ef.Press.On, ef.Press.Action.ID)] = r
	}
	return r
}

func (o *OwnWork) closePress(threadID string, ef core.Effect, r *pressRun) {
	r.cancel()
	if ef.Press == nil {
		return
	}
	o.pressMu.Lock()
	defer o.pressMu.Unlock()
	if k := pressKey(threadID, ef.Press.On, ef.Press.Action.ID); o.presses[k] == r {
		delete(o.presses, k)
	}
}

// followPress runs the open press r with run: its output streams into the
// run, action.stop ends its ctx, and the agent hears when it runs long. ran is
// how long it ran already, under an earlier fyrd.
func followPress(e *Engine, threadID string, ef core.Effect, r *pressRun, ran time.Duration, run func(ctx context.Context, feed func(string)) (string, int, error)) (string, int, error) {
	defer e.closePress(threadID, ef, r)
	ctx := r.ctx
	if ef.Press == nil {
		return run(ctx, nil)
	}
	if ef.Press.Action.Request {
		after := e.LongRunAfter
		if after == 0 {
			after = core.LongRunAfter
		}
		if ran < after { // else the earlier fyrd told the agent
			t := time.AfterFunc(after-ran, func() {
				e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindActionLong, Thread: threadID,
					Args: core.ActionLongArgs{On: ef.Press.On, Action: ef.Press.Action.ID}})
			})
			defer t.Stop()
		}
	}
	out, exit, err := run(ctx, func(s string) {
		e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindActionOutput, Thread: threadID,
			Args: core.ActionOutputArgs{On: ef.Press.On, Action: ef.Press.Action.ID, Output: s}})
	})
	if errors.Is(err, keptrun.ErrUnseen) {
		out = strings.TrimLeft(strings.TrimRight(out, "\n")+"\n"+core.EndedUnseenText, "\n")
	}
	e.pressMu.Lock()
	stopped := r.stopped
	e.pressMu.Unlock()
	if stopped && !errors.Is(err, keptrun.ErrDetached) {
		out = strings.TrimRight(out, "\n") + "\n" + core.StoppedText
		if err == nil {
			err = errors.New(core.StoppedText)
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
