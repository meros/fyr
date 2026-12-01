package github

// The poller: it reads the PRs of threads, batched per repo, and tells the
// engine what changed (V0.8, V0.178).

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
	"github.com/meros/fyr/internal/kvstore"
)

// Source is what the poller needs from the engine.
type Source interface {
	Snapshot() []PRThread
	Observe(threadID string, pr core.PR)
}

// PRThread is a thread with an open PR.
type PRThread struct{ ID, URL string }

// Poller refreshes open PRs every Interval, and one thread at once on Kick.
type Poller struct {
	Gh       ghclient.Runner
	Src      Source
	Interval time.Duration
	// KV keeps deployAt and failing-check annotations across restarts
	// (V0.persist-runtime-state); nil keeps them in memory only.
	KV     kvstore.Table
	loaded bool
	notes  map[string]noteCache // V0.66 (7): by PR URL
	// Now is the clock (tests); nil is time.Now.
	Now func() time.Time
	// missing is when GitHub first said a PR does not exist (V0.72), by URL.
	missing map[string]time.Time
	// deployAt is when each deploy watch was last read (V0.173), by
	// repo@sha.
	deployAt map[string]time.Time
	// issueAt is when each linked issue was last read (V0.thread-issues),
	// by URL.
	issueAt map[string]time.Time

	// kick is made once, by whichever of Kick and Run comes first, so a
	// kick before Run waits for it and no goroutine writes the field
	// while another reads it (review 2026-11-15).
	kickOnce sync.Once
	kick     chan kickReq
}

// kickReq is one thread to read now; done, when set, closes after the read.
type kickReq struct {
	id   string
	done chan struct{}
}

func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Poller) kicks() chan kickReq {
	p.kickOnce.Do(func() { p.kick = make(chan kickReq, 16) })
	return p.kick
}

func (p *Poller) Kick(threadID string) {
	select {
	case p.kicks() <- kickReq{id: threadID}:
	default:
	}
}

// Refresh reads the thread's PRs now and returns once they are observed, or
// when ctx ends first (V0.199). The read runs in Run, which owns the poller's
// maps.
func (p *Poller) Refresh(ctx context.Context, threadID string) {
	done := make(chan struct{})
	select {
	case p.kicks() <- kickReq{id: threadID, done: done}:
	case <-ctx.Done():
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (p *Poller) Run(ctx context.Context) {
	kick := p.kicks()
	if p.Interval == 0 {
		p.Interval = 2 * time.Minute
	}
	tick := time.NewTicker(p.Interval)
	defer tick.Stop()
	p.pollAll(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			p.pollAll(ctx)
		case k := <-kick:
			for _, t := range p.Src.Snapshot() {
				if t.ID == k.id {
					p.poll(ctx, t)
				}
			}
			if k.done != nil {
				close(k.done)
			}
		}
	}
}

func (p *Poller) pollAll(ctx context.Context) {
	p.loadState()
	// V0.178: the PRs of one repo are read in one GraphQL query (up to
	// BatchMax each); a PR the batch did not answer is read alone. A repo
	// with one PR is read the same way (V0.review-threads): one query
	// either way, and only that query reads the review threads.
	byRepo := map[string][]PRThread{}
	var order []string
	for _, t := range p.Src.Snapshot() {
		repo, _, ok := core.ParsePR(t.URL)
		k := core.RepoKey(repo)
		if !ok || k == "" {
			p.poll(ctx, t)
			continue
		}
		if _, seen := byRepo[k]; !seen {
			order = append(order, k)
		}
		byRepo[k] = append(byRepo[k], t)
	}
	for _, k := range order {
		ts := byRepo[k]
		for len(ts) > 0 {
			chunk := ts[:min(BatchMax, len(ts))]
			ts = ts[len(chunk):]
			p.pollBatch(ctx, k, chunk)
		}
	}
	if is, ok := p.Src.(IssueSource); ok { // V0.thread-issues
		p.pollIssues(ctx, is)
	}
	if ds, ok := p.Src.(DeploySource); ok {
		watched := map[string]bool{}
		for _, d := range ds.Deploys() {
			watched[d.Repo+"@"+d.SHA] = true
			p.pollDeploy(ctx, ds, d)
		}
		pruned := false
		for k := range p.deployAt {
			if !watched[k] {
				delete(p.deployAt, k)
				pruned = true
			}
		}
		if pruned {
			p.saveDeployAt()
		}
	}
}

func (p *Poller) poll(ctx context.Context, t PRThread) {
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pr, failed, err := fetch(c, p.Gh, t.URL)
	if Missing(err) {
		now := time.Now()
		if p.Now != nil {
			now = p.Now()
		}
		first, seen := p.missing[t.URL]
		if !seen {
			if p.missing == nil {
				p.missing = map[string]time.Time{}
			}
			p.missing[t.URL] = now
		}
		if !seen || now.Sub(first) < MissingAfter {
			log.Printf("pr %s: %v", t.URL, err)
			return
		}
		delete(p.missing, t.URL)
		repo, n, _ := core.ParsePR(t.URL)
		p.Src.Observe(t.ID, core.PR{URL: t.URL, Repo: repo, Number: n, State: core.PRMissing, Checks: core.ChecksNone, CheckedAt: &now})
		return
	}
	if err != nil {
		if !errors.Is(err, ghclient.ErrBudget) {
			log.Printf("pr %s: %v", t.URL, err) // transient: nothing changes
		}
		return
	}
	p.observe(c, t, pr, failed)
}

// pollBatch reads the PRs of one repo in one query (V0.178).
func (p *Poller) pollBatch(ctx context.Context, repo string, ts []PRThread) {
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	urls := make([]string, len(ts))
	for i, t := range ts {
		urls[i] = t.URL
	}
	asked := time.Now()
	views, err := FetchViews(c, p.Gh, repo, urls)
	if errors.Is(err, ghclient.ErrBudget) {
		return
	}
	for _, t := range ts {
		out, ok := views[t.URL]
		if err != nil || !ok {
			p.poll(ctx, t) // read alone: a missing PR is told apart there
			continue
		}
		r, n, _ := core.ParsePR(t.URL)
		pr, failed, ferr := fromView(c, p.Gh, t.URL, r, n, out, asked)
		if ferr != nil {
			if !errors.Is(ferr, ghclient.ErrBudget) {
				log.Printf("pr %s: %v", t.URL, ferr)
			}
			continue
		}
		p.observe(c, t, pr, failed)
	}
}

func (p *Poller) observe(c context.Context, t PRThread, pr core.PR, failed int) {
	p.loadState()
	delete(p.missing, t.URL)
	if pr.Open() && pr.Checks == core.ChecksFail && pr.Head != "" {
		pr.Annotations = p.annotations(c, t.URL, pr, failed)
	} else if _, had := p.notes[t.URL]; had {
		delete(p.notes, t.URL)
		p.saveNotes()
	}
	p.Src.Observe(t.ID, pr)
}
