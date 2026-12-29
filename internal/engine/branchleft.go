package engine

// How a change left in a settled thread ends while its branch is still there
// (V0.settled-open-changes). git.End proves a merge or a gone branch; two
// ends have neither: a branch nothing was ever committed on, and one squash
// merged under another change's PR. The git pass reads what is left of each
// and ends those two; the others say what they hold.

import (
	"cmp"
	"context"
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/core"
)

// branchEnds is the git pass's state: busy holds one pass at a time, asked is
// when each branch tip may be asked of GitHub again. Only the pass uses it.
type branchEnds struct {
	busy  atomic.Bool
	asked map[core.RepoCommit]time.Time
}

// openBranch is a branch the git observer found still there and not merged:
// that of a host record, or of a thread's own change. dir is the checkout it
// was read in, worktree the change's own folder.
type openBranch struct {
	thread, change              string
	record                      bool
	dir, worktree, branch, base string
	repo                        string
}

// A merged PR may come later, so a branch GitHub knew no merged PR for is
// asked again after forgeAskEvery, and after forgeAskRetry when the read
// failed. forgeAskMax is the most branches one read asks for; the rest wait
// for the next pass.
const (
	forgeAskEvery = 24 * time.Hour
	forgeAskRetry = time.Hour
	forgeAskMax   = 50
)

// endLeft ends the changes of settled threads whose branch holds nothing
// (abandoned) or whose tip is the head of a merged PR (landed), and notes on
// the others what they hold. The PRs Fyr knows answer first; GitHub is asked
// at most once, for all that are left. A branch with work in a worktree that
// is nowhere else ends neither way. Only the git pass calls it.
func (p *branchEnds) endLeft(e *Engine, open []openBranch) {
	type item struct {
		b    openBranch
		left core.BranchLeft
	}
	var held []item
	seen := map[string]bool{}
	for _, b := range open {
		key := b.change
		if !b.record { // a change's id is unique in its thread only
			key = b.thread + "/" + b.change
		}
		if seen[key] || !b.atRest(e) {
			continue
		}
		seen[key] = true
		l, known := e.git().Left(b.dir, b.worktree, b.branch, b.base)
		switch {
		case !known:
		case l.Empty():
			b.end(e, false)
		case l.Clean() && mergedHead(e, b.repo, l.Tip):
			b.end(e, true)
		default:
			held = append(held, item{b, l})
		}
	}
	var ask []core.RepoCommit
	now := e.Now()
	live := map[core.RepoCommit]bool{}
	for _, h := range held {
		c, ok := forgeCommit(h.b.repo, h.left.Tip)
		if !ok || !h.left.Clean() {
			continue
		}
		live[c] = true
		if e.Forge != nil && now.Compare(p.asked[c]) >= 0 && len(ask) < forgeAskMax && !slices.Contains(ask, c) {
			ask = append(ask, c)
		}
	}
	for c := range p.asked {
		if !live[c] {
			delete(p.asked, c)
		}
	}
	var merged map[core.RepoCommit]bool
	if len(ask) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var err error
		merged, err = e.Forge.MergedHeads(ctx, ask)
		cancel()
		again := forgeAskEvery
		if err != nil {
			log.Printf("merged PRs of %d branches: %v", len(ask), err)
			again = forgeAskRetry
		}
		if p.asked == nil {
			p.asked = map[core.RepoCommit]time.Time{}
		}
		for _, c := range ask {
			p.asked[c] = now.Add(again)
		}
	}
	for _, h := range held {
		if c, ok := forgeCommit(h.b.repo, h.left.Tip); ok && h.left.Clean() && merged[c] {
			h.b.end(e, true)
		} else if !h.b.record { // a record has its own pushed and clean
			applyGit(e, h.b.thread, core.KindChangeBranchHeld, core.BranchHeld{Change: h.b.change, Left: h.left})
		}
	}
}

// atRest reports that every thread that shows b's change is settled. A live
// thread's branch is never ended by what it holds: the thread may have made
// it a moment ago.
func (b openBranch) atRest(e *Engine) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	settled := func(id string) bool {
		if t := e.threads[id]; t != nil {
			return core.EndsGone(t)
		}
		r := e.cold[id]
		return r != nil && core.EndsGone(r.t)
	}
	if !settled(b.thread) {
		return false
	}
	return !b.record || !slices.ContainsFunc(e.referencing(b.change), func(id string) bool { return !settled(id) })
}

// endBranch ends b's change, unless its thread came back since it was read.
func (b openBranch) end(e *Engine, merged bool) {
	switch {
	case !b.atRest(e):
	case b.record:
		applyGit(e, b.thread, core.KindGitEnded, core.GitEnd{Change: b.change, Merged: merged})
	default:
		applyGit(e, b.thread, core.KindChangeBranchEnded, core.BranchEnd{Change: b.change, Merged: merged})
	}
}

func applyGit(e *Engine, thread, kind string, args any) {
	if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsGit), Kind: kind, Thread: thread, Args: args}); err != nil {
		log.Printf("thread %s: %s: %v", thread, kind, err)
	}
}

// forgeCommit names tip on GitHub, when repo is there.
func forgeCommit(repo, tip string) (core.RepoCommit, bool) {
	name, ok := strings.CutPrefix(repo, "github.com/")
	key := core.RepoKey(name)
	return core.RepoCommit{Repo: key, SHA: tip}, ok && key != "" && tip != ""
}

// mergedHead reports a merged PR of repo that a change of any thread has,
// whose head is tip.
func mergedHead(e *Engine, repo, tip string) bool {
	want, ok := forgeCommit(repo, tip)
	if !ok {
		return false
	}
	has := func(t *core.Thread) bool {
		return slices.ContainsFunc(t.Changes, func(c core.Change) bool {
			return c.PR.Merged() && c.PR.Head == tip && core.RepoKey(cmp.Or(c.PR.Repo, c.ForgeRepo())) == want.Repo
		})
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range e.threads {
		if has(t) {
			return true
		}
	}
	for _, r := range e.cold { // a row keeps its changes' PRs
		if has(r.t) {
			return true
		}
	}
	return false
}
