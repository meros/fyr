// Package github watches the PRs of threads with the gh CLI and runs the
// pr.merge effect (SPEC 0.5 V0.8, 12.5, 5.10). How it calls GitHub (the gh
// runner, the meter, the budget, conditional reads) is internal/ghclient
// (V0.github-split). Here: reading a PR and its repo's facts (this file),
// the batched read (batch.go), the detail (detail.go), which checks gate a
// merge (checks.go), the merge (merge.go), re-runs (rerun.go), the poller
// (poller.go), issues, deploy watches, and the facts kept across a restart
// (cache.go).
package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// Fetch reads one PR's state.
func Fetch(ctx context.Context, gh ghclient.Runner, url string) (core.PR, error) {
	p, _, err := fetch(ctx, gh, url)
	return p, err
}

// fetch also returns the number of failed checks.
func fetch(ctx context.Context, gh ghclient.Runner, url string) (core.PR, int, error) {
	repo, n, ok := core.ParsePR(url)
	canon, _ := core.CanonicalPR(url)
	if !ok {
		return core.PR{}, 0, fmt.Errorf("not a PR URL: %s", url)
	}
	asked := time.Now()
	out, err := gh(ctx, "pr", "view", "--json", "state,mergeable,reviewDecision,statusCheckRollup,title,headRefName,headRefOid,mergeCommit,mergedAt,isDraft,mergeStateStatus,autoMergeRequest,baseRefName,labels", "--", canon)
	if err != nil {
		return core.PR{}, 0, err
	}
	p, failed, err := fromView(ctx, gh, url, repo, n, out, asked)
	if p.Open() && p.Main == "" {
		// V0.fresh-ci: gh pr view cannot read main; on a PR that lands on
		// it (or one whose base Fyr cannot tell), its green is not judged
		// fresh until the batched read sees main.
		def := cachedDefault(p.Repo)
		p.MainUnread = def == "" || def == p.Base
	}
	return p, failed, err
}

// fromView makes the PR of gh pr view's JSON, or of one PR of a batched
// read (V0.178), which has the same shape. asked is when GitHub was asked:
// the PR's CheckedAt, so a read that began before a watch was armed does
// not count as a read after it (V0.checks-follow-head).
func fromView(ctx context.Context, gh ghclient.Runner, url, repo string, n int, out []byte, asked time.Time) (core.PR, int, error) {
	var v struct {
		State          string `json:"state"`
		Mergeable      string `json:"mergeable"`
		ReviewDecision string `json:"reviewDecision"`
		Title          string `json:"title"`
		HeadRefName    string `json:"headRefName"`
		HeadRefOid     string `json:"headRefOid"`
		BaseRefName    string `json:"baseRefName"`
		MergeCommit    *struct {
			Oid     string `json:"oid"`
			Parents *struct {
				Nodes []struct {
					Oid string `json:"oid"`
				} `json:"nodes"`
			} `json:"parents"`
		} `json:"mergeCommit"`
		// V0.fresh-ci: only the batched read has them.
		Main       string          `json:"main"`
		MainAt     *time.Time      `json:"mainAt"`
		MergedAt   *time.Time      `json:"mergedAt"`
		IsDraft    bool            `json:"isDraft"`
		MergeState string          `json:"mergeStateStatus"`
		AutoMerge  json.RawMessage `json:"autoMergeRequest"`
		Labels     []struct {
			Name string `json:"name"`
		} `json:"labels"`
		// V0.review-threads: only the batched read has it; gh pr view
		// cannot read review threads, so its read leaves -1 (not read).
		UnresolvedThreads int `json:"unresolvedThreads"`
		// V0.thread-issues: only the batched read has them.
		ClosingIssues []batchIssue `json:"closingIssues"`
		Rollup        []struct {
			Typename   string    `json:"__typename"`
			Name       string    `json:"name"`
			Context    string    `json:"context"`
			Workflow   string    `json:"workflowName"`
			Status     string    `json:"status"`
			Conclusion string    `json:"conclusion"`
			State      string    `json:"state"`
			StartedAt  time.Time `json:"startedAt"`
			// V0.fresh-ci: the run's creation and event, and a
			// status's description (batched read only).
			RunCreatedAt *time.Time `json:"runCreatedAt"`
			RunEvent     string     `json:"runEvent"`
			Description  string     `json:"description"`
		} `json:"statusCheckRollup"`
	}
	v.UnresolvedThreads = -1
	if err := json.Unmarshal(out, &v); err != nil {
		return core.PR{}, 0, fmt.Errorf("gh pr view: %w", err)
	}
	all := make([]Check, 0, len(v.Rollup))
	for _, c := range v.Rollup {
		ck := Check{Name: c.Name + c.Context, Workflow: c.Workflow, Conclusion: c.Conclusion, StartedAt: ts(c.StartedAt),
			State: CheckState(c.Typename, c.Status, c.Conclusion, c.State), RunCreatedAt: c.RunCreatedAt, RunEvent: c.RunEvent,
			Description: c.Description}
		if c.Typename == "StatusContext" {
			ck.Conclusion = c.State
		}
		all = append(all, ck)
	}
	gating := Gating(all)
	states := make([]string, 0, len(gating))
	done, failedNames, passed := 0, []string(nil), map[string]bool{}
	for _, c := range gating {
		s := c.State
		states = append(states, s)
		if s != checkRunning && s != checkFail {
			passed[c.Name] = true
		}
		if s != checkRunning { // V0.136: "n of m checks done"
			done++
		}
		if s == checkFail {
			failedNames = append(failedNames, c.Name)
		}
	}
	checks, failed := core.ChecksNone, 0
	if v.State == string(core.PROpen) || len(states) > 0 {
		checks, failed = Summarize(ctx, gh, repo, states)
	}
	p := core.PR{URL: url, Repo: repo, Number: n, Title: v.Title, State: core.PRState(v.State), Checks: checks,
		Review: v.ReviewDecision, Conflict: v.Mergeable == "CONFLICTING",
		MergeUnknown: v.State == string(core.PROpen) && v.Mergeable != "CONFLICTING" && v.Mergeable != "MERGEABLE", Branch: v.HeadRefName, CheckedAt: &asked, Head: v.HeadRefOid,
		Draft: v.IsDraft, MergeState: v.MergeState, AutoMerge: len(v.AutoMerge) > 0 && string(v.AutoMerge) != "null",
		ChecksDone: done, ChecksTotal: len(states), FailedChecks: failedNames}
	for _, l := range v.Labels { // V0.sensitive-pr
		if core.HasSensitiveLabel([]string{l.Name}) {
			p.Sensitive = true
		}
	}
	for _, is := range v.ClosingIssues { // V0.thread-issues
		if x, ok := is.issue(asked); ok {
			p.Closes = append(p.Closes, x)
		}
	}
	if v.MergeCommit != nil {
		p.MergeSHA = v.MergeCommit.Oid
		if ps := v.MergeCommit.Parents; ps != nil && len(ps.Nodes) > 0 {
			p.MergeParent = ps.Nodes[0].Oid
		}
	}
	if v.Main != "" { // V0.fresh-ci
		p.Main, p.MainAt = v.Main, v.MainAt
		p.CIBase, p.CIAt = ciBase(all, gating)
	}
	if v.MergedAt != nil && !v.MergedAt.IsZero() {
		p.MergedAt = v.MergedAt
	}
	p.Base = v.BaseRefName
	// V0.review-thread-notice: every read keeps the count, which fills the
	// review condition (-1: this read could not see the threads).
	p.UnresolvedThreads = v.UnresolvedThreads
	if p.Open() && p.MergeState == "BLOCKED" && (checks == core.ChecksPass || checks == core.ChecksNone) {
		// V0.136: name what blocks it, once per repo and base (cached).
		rs := readRules(ctx, gh, repo, p.Base)
		p.Rules, p.Protected = rs.types, rs.protected
		p.Approvals, p.ThreadResolution = rs.approvals, rs.threads
		for _, ctxName := range rs.required {
			if !passed[ctxName] {
				p.MissingChecks = append(p.MissingChecks, ctxName)
			}
		}
	}
	if p.Open() {
		// V0.workflow-scope: a PR Fyr's login cannot merge (cached reads).
		p.MissingScope = missingScope(ctx, gh, url, p.Head)
	}
	if p.Merged() && p.Base != "" {
		readStacked(ctx, gh, &p)
	}
	return p, failed, nil
}

// Summarize is the one place a PR's check list becomes its checks
// (V0.112): fail when a check failed, pending while one runs, pass when at
// least one check reported and none failed or runs. An empty list is
// pending on a repo with CI, because a run can be queued before GitHub
// lists it; it is none only on a repo with no CI (RepoHasCI). It also
// returns the number of failed checks.
func Summarize(ctx context.Context, gh ghclient.Runner, repo string, states []string) (core.Checks, int) {
	if len(states) == 0 {
		if RepoHasCI(ctx, gh, repo) {
			return core.ChecksPending, 0
		}
		return core.ChecksNone, 0
	}
	markCI(repo)
	checks, failed := core.ChecksPass, 0
	for _, s := range states {
		switch s {
		case checkFail:
			checks = core.ChecksFail
			failed++
		case checkRunning:
			if checks != core.ChecksFail {
				checks = core.ChecksPending
			}
		}
	}
	return checks, failed
}

// CIRecheck is how long Fyr trusts that a repo has no CI before it reads
// the repo again (V0.112). That a repo has CI is kept for the process.
const CIRecheck = 10 * time.Minute

// ciRepos is what Fyr knows of each repo's CI, by RepoKey.
var ciRepos sync.Map

type ciFact struct {
	has bool
	at  time.Time
}

func markCI(repo string) {
	if k := core.RepoKey(repo); k != "" {
		now := nowCache()
		if v, ok := ciRepos.Load(k); ok {
			if f := v.(ciFact); f.has && !f.at.IsZero() && now.Sub(f.at) < time.Hour {
				return
			}
		}
		ciRepos.Store(k, ciFact{has: true, at: now})
		saveCIRepos()
	}
}

// ciQuery reads the check rollup of the head commit of the repo's 20 newest
// PRs, open or not.
const ciQuery = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    pullRequests(last: 20) { nodes { commits(last: 1) { nodes { commit { statusCheckRollup { state } } } } } }
  }
}`

// RepoHasCI reports whether the repo has CI (V0.112): a check reported on
// the head of any of its 20 newest PRs, or on any PR Fyr read since it
// started. A read that fails counts as CI, so a merge waits rather than
// runs on a guess.
func RepoHasCI(ctx context.Context, gh ghclient.Runner, repo string) bool {
	k := core.RepoKey(repo)
	if k == "" {
		return true
	}
	now := nowCache()
	if v, ok := ciRepos.Load(k); ok {
		if f := v.(ciFact); f.valid(now) {
			return f.has
		}
	}
	owner, name, _ := strings.Cut(k, "/")
	out, err := gh(ctx, "api", "graphql", "-f", "query="+ciQuery, "-F", "owner="+owner, "-F", "name="+name,
		"--jq", "[.data.repository.pullRequests.nodes[].commits.nodes[].commit.statusCheckRollup | select(. != null)] | length")
	if err != nil {
		return true
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return true
	}
	ciRepos.Store(k, ciFact{has: n > 0, at: nowCache()})
	saveCIRepos()
	return n > 0
}

// RulesRecheck is how long Fyr keeps what it read of a base branch's rules
// (V0.136).
const RulesRecheck = 30 * time.Minute

// baseRules caches the rules of a repo's base branch, by "repo@base".
var baseRules sync.Map

type ruleSet struct {
	types     []string // the rule types active on the branch (rulesets)
	required  []string // the required status checks, of rulesets and classic protection
	protected bool     // classic branch protection
	approvals int      // the most approvals a pull_request rule requires
	threads   bool     // a pull_request rule requires review threads resolved
	at        time.Time
}

// readRules reads what GitHub enforces on base (V0.136): the active rules
// of its rulesets (GET repos/{repo}/rules/branches/{base}, readable with
// read access) and, when they set none, whether classic branch protection
// is on and which checks it requires (GET repos/{repo}/branches/{base}).
// The poller asks only for a PR GitHub reads as BLOCKED with green checks,
// and keeps the answer RulesRecheck per repo and base. A failed read is an
// empty set, not cached: the words fall back to "the branch rules".
func readRules(ctx context.Context, gh ghclient.Runner, repo, base string) ruleSet {
	k := core.RepoKey(repo)
	if k == "" || base == "" || strings.HasPrefix(base, "-") || strings.ContainsAny(base, " \n") {
		return ruleSet{}
	}
	key := k + "@" + base
	now := nowCache()
	if v, ok := baseRules.Load(key); ok && now.Sub(v.(ruleSet).at) < RulesRecheck {
		return v.(ruleSet)
	}
	out, err := gh(ctx, "api", "repos/"+k+"/rules/branches/"+url.PathEscape(base))
	if err != nil {
		return ruleSet{}
	}
	var rules []struct {
		Type       string `json:"type"`
		Parameters struct {
			Checks []struct {
				Context string `json:"context"`
			} `json:"required_status_checks"`
			Approvals int  `json:"required_approving_review_count"`
			Threads   bool `json:"required_review_thread_resolution"`
		} `json:"parameters"`
	}
	if json.Unmarshal(out, &rules) != nil {
		return ruleSet{}
	}
	rs := ruleSet{at: nowCache()}
	for _, r := range rules {
		if !slices.Contains(rs.types, r.Type) {
			rs.types = append(rs.types, r.Type)
		}
		for _, c := range r.Parameters.Checks {
			rs.required = append(rs.required, c.Context)
		}
		if r.Type == "pull_request" { // V0.review-threads
			rs.approvals = max(rs.approvals, r.Parameters.Approvals)
			rs.threads = rs.threads || r.Parameters.Threads
		}
	}
	if len(rs.types) == 0 {
		if out, err := gh(ctx, "api", "repos/"+k+"/branches/"+url.PathEscape(base)); err == nil {
			var b struct {
				Protected  bool `json:"protected"`
				Protection struct {
					Checks struct {
						Contexts []string `json:"contexts"`
					} `json:"required_status_checks"`
				} `json:"protection"`
			}
			if json.Unmarshal(out, &b) == nil {
				rs.protected, rs.required = b.Protected, b.Protection.Checks.Contexts
			}
		}
	}
	baseRules.Store(key, rs)
	saveBaseRules()
	return rs
}

// defaultBranches caches each repo's default branch (V0.98 (1)).
var defaultBranches sync.Map

// cachedDefault is the repo's default branch while the cache knows it, or "".
func cachedDefault(repo string) string {
	if v, ok := defaultBranches.Load(repo); ok {
		if f := v.(defaultBranchFact); f.valid(nowCache()) {
			return f.branch
		}
	}
	return ""
}

// readStacked tells a merged PR whose base is not the repo's default branch
// (stacked), and whether its merge commit is in the default branch yet
// (V0.98 (1)): GitHub's compare of the default branch with the merge
// commit is "behind" or "identical". A read that fails leaves it unknown.
func readStacked(ctx context.Context, gh ghclient.Runner, p *core.PR) {
	now := nowCache()
	var def string
	if v, ok := defaultBranches.Load(p.Repo); ok {
		if f := v.(defaultBranchFact); f.valid(now) {
			def = f.branch
		}
	}
	if def == "" {
		out, err := gh(ctx, "api", "repos/"+p.Repo, "--jq", ".default_branch")
		name := strings.TrimSpace(string(out))
		if err != nil || name == "" || strings.ContainsAny(name, " {\n") {
			return
		}
		defaultBranches.Store(p.Repo, defaultBranchFact{branch: name, at: nowCache()})
		saveDefaultBranches()
		def = name
	}
	if def == p.Base {
		return
	}
	p.Stacked = true
	if p.MergeSHA == "" {
		return
	}
	out, err := gh(ctx, "api", fmt.Sprintf("repos/%s/compare/%s...%s", p.Repo, def, p.MergeSHA), "--jq", ".status")
	if err != nil {
		return
	}
	in := false
	switch strings.TrimSpace(string(out)) {
	case "behind", "identical":
		in = true
	case "ahead", "diverged":
	default:
		return
	}
	p.InDefault = &in
}

// Missing reports an error by which GitHub answered that the PR or its
// repository does not exist (V0.72): GraphQL's "Could not resolve to a
// Repository" or "... to a PullRequest", or HTTP 404. A network error, a
// rate limit, a 5xx or a failed login is not.
func Missing(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "Could not resolve to a Repository") || strings.Contains(s, "Could not resolve to a PullRequest") || strings.Contains(s, "HTTP 404")
}

// MissingAfter is how long after GitHub first said a PR does not exist a
// second answer confirms it (V0.72): one poll later, so a PR GitHub has
// not finished making is not ended by a kick right after it opened.
const MissingAfter = time.Minute
