package github

import (
	"context"
	"sync"
	"time"

	"github.com/meros/fyr/internal/ghclient"
	"github.com/meros/fyr/internal/kvstore"
)

// Client is fyrd's one way to GitHub. It owns the gh runners (act and poll,
// both counted by one meter and paced by one budget), the
// conditional reads by ETag, the facts kept of repos, branches, deployments
// and the login's scopes (cache.go, scopes.go), and the PR tab's details.
// fyrd makes one at start; a test makes its own.
type Client struct {
	// act runs the updater's, the merge's, the re-run's and the PR tab's
	// calls; poll runs the poller's, which give way to the budget.
	act, poll ghclient.Runner
	// in runs gh in a checkout (gh pr create reads its remotes), as an act.
	in     func(dir string) ghclient.Runner
	raw    ghclient.Runner // gh uncounted: rate_limit is free
	meter  *ghclient.Meter
	budget *ghclient.Budget
	etags  ghclient.ETags
	kv     kvstore.Table
	clock  func() time.Time

	// The facts of repos and deployments (cache.go), each by its key.
	ciRepos         sync.Map // RepoKey → ciFact
	baseRules       sync.Map // repo@base → ruleSet
	defaultBranches sync.Map // repo → defaultBranchFact
	repoDeploys     sync.Map // RepoKey → deploysFact
	finalStatus     sync.Map // repo#id → statusRead
	contains        sync.Map // repo@sha...deployed → bool
	saveMu          sync.Mutex

	// The runs a passed merge train stands in for (runs.go), by runKey.
	coveredMu sync.Mutex
	covered   map[string]time.Time

	// The login's scopes and which PR heads edit workflows (scopes.go).
	scopeMu     sync.Mutex
	scope       scopeState
	prWorkflows map[string]bool

	details *Details
}

// Options are what New needs; every field is optional.
type Options struct {
	// Gh runs the gh CLI; nil is ghclient.Gh.
	Gh ghclient.Runner
	// GhIn runs gh in a checkout; nil is ghclient.GhIn.
	GhIn func(dir string) ghclient.Runner
	// KV keeps the facts, the budget's waits and the poller's state across
	// restarts; nil keeps them in memory.
	KV kvstore.Table
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// New makes the client and loads the facts KV kept that have not expired.
func New(o Options) *Client {
	if o.Gh == nil {
		o.Gh = ghclient.Gh
	}
	if o.GhIn == nil {
		o.GhIn = ghclient.GhIn
	}
	budget := &ghclient.Budget{KV: o.KV, Now: o.Now}
	meter := &ghclient.Meter{Now: o.Now, OnRate: budget.SetRate}
	metered := meter.Wrap(o.Gh)
	c := newClient(budget.Runner(metered, ghclient.Act), budget.Runner(metered, ghclient.Poll), o.KV, o.Now)
	c.raw, c.meter, c.budget = o.Gh, meter, budget
	c.in = func(dir string) ghclient.Runner { return budget.Runner(meter.Wrap(o.GhIn(dir)), ghclient.Act) }
	return c
}

// newClient is a client on the two runners, with no meter or budget of its
// own (New adds them; a test leaves them out).
func newClient(act, poll ghclient.Runner, kv kvstore.Table, now func() time.Time) *Client {
	c := &Client{act: act, poll: poll, kv: kv, clock: now}
	c.in = func(string) ghclient.Runner { return act }
	c.details = &Details{c: c}
	c.load()
	return c
}

func (c *Client) now() time.Time {
	if c.clock != nil {
		return c.clock()
	}
	return time.Now()
}

// Run reads the account's limits every ghclient.RateEvery and logs the
// hourly summary of the calls, until ctx ends.
func (c *Client) Run(ctx context.Context) {
	if c.meter != nil {
		c.meter.Run(ctx, c.raw)
	}
}

// View is the meter's counts and the budget's pause, as Settings shows them.
func (c *Client) View() ghclient.MeterView {
	if c.meter == nil {
		return ghclient.MeterView{}
	}
	v := c.meter.View()
	v.Paused = c.budget.Paused()
	return v
}

// PRDetails is the PR tab's cache of PR details; a merge or a
// re-run through the client forgets the PR there.
func (c *Client) PRDetails() *Details { return c.details }
