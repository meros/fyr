package gitwt

// V0.worktree-slow-hook: `git worktree add` runs the repo's post-checkout hook
// before it returns. A hook that fills node_modules took 38 s on a loaded
// host, the tool call gave up, git was killed with the hook half done, and the
// worktree was left with no change. Here git runs on by itself, and the call
// ends when the checkout is there.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
)

// addMax bounds git worktree add with its hook.
const addMax = 15 * time.Minute

// hookGrace is how long a call waits for the hook once the checkout is there:
// most hooks end within it, and the answer then needs no word about them.
var hookGrace = 3 * time.Second

// add is one `git worktree add`, from its start until git ended and a call
// got its worktree.
type add struct {
	ws      core.Workspace
	done    chan struct{}
	err     error // git's, once done is closed
	claimed bool  // a call returned ws (under addsMu)
}

var (
	addsMu sync.Mutex
	adds   = map[string]*add{} // by worktree path
)

// startAdd runs git worktree add in main with args for ws, beyond ctx.
func startAdd(ctx context.Context, main string, ws core.Workspace, args ...string) *add {
	addsMu.Lock()
	defer addsMu.Unlock()
	if a := adds[ws.Path]; a != nil { // another call for the branch was first
		return a
	}
	a := &add{ws: ws, done: make(chan struct{})}
	adds[ws.Path] = a
	go func() {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), addMax)
		defer cancel()
		_, err := runGit(c, main, append([]string{"worktree", "add"}, args...)...)
		if err != nil && checkoutDone(ws.Path) {
			err = nil // the hook failed or ran past addMax; the worktree is there
		}
		addsMu.Lock()
		defer addsMu.Unlock()
		a.err = err
		if err != nil || a.claimed {
			delete(adds, ws.Path)
		}
		close(a.done)
	}()
	return a
}

// unclaimed is the worktree at path that was made, or is being made, for a
// call that gave up; nil without one, or when it has gone since.
func unclaimed(path, branch string) *add {
	addsMu.Lock()
	defer addsMu.Unlock()
	a := adds[path]
	if a == nil || a.claimed || a.ws.Branch != branch {
		return nil
	}
	select {
	case <-a.done:
		if !checkoutDone(path) {
			delete(adds, path)
			return nil
		}
	default:
	}
	return a
}

// wait returns the worktree once git ended, or hookGrace after the checkout is
// done. When ctx ends first, git goes on and the next call finds the worktree.
func (a *add) wait(ctx context.Context) (core.Workspace, error) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	var ready time.Time
	for {
		select {
		case <-a.done:
			if a.err != nil {
				return core.Workspace{}, fmt.Errorf("git worktree add: %v", a.err)
			}
			return a.claim(), nil
		case <-ctx.Done():
			return core.Workspace{}, fmt.Errorf("git is still making the worktree at %s; make the same call again to get it", a.ws.Path)
		case <-tick.C:
			if ready.IsZero() && checkoutDone(a.ws.Path) {
				ready = time.Now()
			}
			if !ready.IsZero() && time.Since(ready) >= hookGrace {
				return a.claim(), nil
			}
		}
	}
}

func (a *add) claim() core.Workspace {
	addsMu.Lock()
	defer addsMu.Unlock()
	a.claimed = true
	select {
	case <-a.done:
		delete(adds, a.ws.Path)
	default:
	}
	return a.ws
}

// HookRunning says git worktree add still runs for the worktree at path: its
// files are there, and the repo's post-checkout hook has not ended.
func HookRunning(path string) bool {
	addsMu.Lock()
	defer addsMu.Unlock()
	a := adds[path]
	if a == nil {
		return false
	}
	select {
	case <-a.done:
		return false
	default:
		return true
	}
}

// checkoutDone says git has written the worktree at path: git keeps the file
// `locked` in the worktree's git folder until the files are checked out, and
// takes it away before it runs the hook.
func checkoutDone(path string) bool {
	b, err := os.ReadFile(filepath.Join(path, ".git"))
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if err != nil || !ok {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "index")); err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, "locked"))
	return os.IsNotExist(err)
}
