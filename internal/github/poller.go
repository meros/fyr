package github

// The poller: it reads the PRs of threads, batched per repo, and tells the
// engine what changed.

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// Source is what the poller needs from the engine.
type Source interface {
	Snapshot() []PRThread
	Observe(threadID string, pr core.PR)
}

// PRThread is a thread with an open PR.
type PRThread struct{ ID, URL string }

// Poller refreshes open PRs every Interval, and one thread at once on Kick.
// Its reads go through C's poll runner, which gives way to the budget; its
// deploy-watch times and failing-check annotations outlive a restart in C's
// KV.
type Poller struct {
	C        *Client
	Src      Source
	Interval time.Duration
	loaded   bool
	notes    map[string]noteCache // by PR URL
	// missing is when GitHub first said a PR does not exist, by URL.
	missing map[string]time.Time
	// deployAt is when each deploy watch was last read, by
	// repo@sha.
	deployAt map[string]time.Time
	// issueAt is when each linked issue was last read,
	// by URL.
	issueAt map[string]time.Time

	// The threads to read now, in the order asked (V0.merged-card-goes): a
	// list and not a channel of 16, so none is dropped. wake is made once,
	// by whichever of Kick and Run comes first, so a kick before Run waits.
	kickMu   sync.Mutex
	kicked   []kickReq
	wakeOnce sync.Once
	wakeCh   chan struct{}
}

// kickReq is one thread to read now. owner: the owner looks at it, so the
// read is an act and runs while the budget holds the polls back. done, when
// set, closes after the read.
type kickReq struct {
	id    string
	owner bool
	done  chan struct{}
}

func (p *Poller) now() time.Time { return p.C.now() }

func (p *Poller) wake() chan struct{} {
	p.wakeOnce.Do(func() { p.wakeCh = make(chan struct{}, 1) })
	return p.wakeCh
}

func (p *Poller) queue(k kickReq) {
	p.kickMu.Lock()
	i := slices.IndexFunc(p.kicked, func(x kickReq) bool { return x.id == k.id && x.done == nil })
	if i >= 0 && k.done == nil {
		p.kicked[i].owner = p.kicked[i].owner || k.owner
	} else {
		p.kicked = append(p.kicked, k)
	}
	p.kickMu.Unlock()
	select {
	case p.wake() <- struct{}{}:
	default:
	}
}

// Kick reads the thread's PRs soon, as a poll: it gives way to the budget.
func (p *Poller) Kick(threadID string) { p.queue(kickReq{id: threadID}) }

// KickOwner is Kick for a thread the owner looks at: the read runs also
// while the budget holds the polls back (V0.merged-card-goes).
func (p *Poller) KickOwner(threadID string) { p.queue(kickReq{id: threadID, owner: true}) }

// Refresh reads the thread's PRs now and returns once they are observed, or
// when ctx ends first. The read runs in Run, which owns the poller's
// maps.
func (p *Poller) Refresh(ctx context.Context, threadID string) {
	done := make(chan struct{})
	p.queue(kickReq{id: threadID, done: done})
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (p *Poller) Run(ctx context.Context) {
	wake := p.wake()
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
		case <-wake:
			p.serveKicks(ctx)
		}
	}
}

// serveKicks reads the PRs of every thread asked for since the last time,
// batched per repo as pollAll does, and with them the same PRs on other
// threads: one merge closes its card everywhere. pollAll calls it between
// its reads, so a kick does not wait for a long poll.
func (p *Poller) serveKicks(ctx context.Context) {
	p.kickMu.Lock()
	ks := p.kicked
	p.kicked = nil
	p.kickMu.Unlock()
	if len(ks) == 0 {
		return
	}
	defer func() {
		for _, k := range ks {
			if k.done != nil {
				close(k.done)
			}
		}
	}()
	p.loadState()
	asked := map[string]bool{} // by thread: true when the owner looks at it
	for _, k := range ks {
		asked[k.id] = asked[k.id] || k.owner
	}
	all := p.Src.Snapshot()
	prs := map[string]bool{}
	for _, t := range all {
		if owner, ok := asked[t.ID]; ok {
			prs[prKey(t.URL)] = prs[prKey(t.URL)] || owner
		}
	}
	var acts, polls []PRThread
	for _, t := range all {
		if owner, ok := prs[prKey(t.URL)]; ok && owner {
			acts = append(acts, t)
		} else if ok {
			polls = append(polls, t)
		}
	}
	p.read(ctx, p.C.act, acts, nil)
	p.read(ctx, p.C.poll, polls, nil)
}

// prKey is one PR whatever the case or the tail of its URL.
func prKey(url string) string {
	if c, ok := core.CanonicalPR(url); ok {
		return strings.ToLower(c)
	}
	return url
}

// read reads the PRs of ts with gh, those of one repo in one GraphQL query
// (up to BatchMax each); a PR the batch did not answer is read alone. A repo
// with one PR is read the same way: one query either way, and only that query
// reads the review threads. between runs after each query.
func (p *Poller) read(ctx context.Context, gh ghclient.Runner, ts []PRThread, between func()) {
	byRepo := map[string][]PRThread{}
	var order []string
	for _, t := range ts {
		repo, _, ok := core.ParsePR(t.URL)
		k := core.RepoKey(repo)
		if !ok || k == "" {
			p.poll(ctx, gh, t)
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
			p.pollBatch(ctx, gh, k, chunk)
			if between != nil {
				between()
			}
		}
	}
}

func (p *Poller) pollAll(ctx context.Context) {
	p.loadState()
	kicks := func() { p.serveKicks(ctx) }
	p.read(ctx, p.C.poll, p.Src.Snapshot(), kicks)
	if is, ok := p.Src.(IssueSource); ok {
		p.pollIssues(ctx, is)
		kicks()
	}
	if ds, ok := p.Src.(DeploySource); ok {
		watched := map[string]bool{}
		for _, d := range ds.Deploys() {
			watched[d.Repo+"@"+d.SHA] = true
			p.pollDeploy(ctx, ds, d)
			kicks()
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

func (p *Poller) poll(ctx context.Context, gh ghclient.Runner, t PRThread) {
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pr, failed, err := p.C.fetch(c, gh, t.URL)
	if Missing(err) {
		now := p.now()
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

// pollBatch reads the PRs of one repo in one query.
func (p *Poller) pollBatch(ctx context.Context, gh ghclient.Runner, repo string, ts []PRThread) {
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	urls := make([]string, len(ts))
	for i, t := range ts {
		urls[i] = t.URL
	}
	asked := time.Now()
	views, err := fetchViews(c, gh, repo, urls)
	if errors.Is(err, ghclient.ErrBudget) {
		return
	}
	for _, t := range ts {
		out, ok := views[t.URL]
		if err != nil || !ok {
			p.poll(ctx, gh, t) // read alone: a missing PR is told apart there
			continue
		}
		r, n, _ := core.ParsePR(t.URL)
		pr, failed, ferr := p.C.fromView(c, gh, t.URL, r, n, out, asked)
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
