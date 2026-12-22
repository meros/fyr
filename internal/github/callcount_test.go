package github

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// The GitHub calls one poll costs, for a fixed fixture that reaches every
// read the poller makes: the batched PR read of two repos, a repo without
// CI, a failing PR's annotations, a blocked green PR's branch rules, a
// stacked merge's default branch and compare, the login's scopes and a PR's
// files, a deploy watch with a final status and the linked issues. The
// account's limit is shared by every agent and host, so the counts are a
// contract: a change that moves one says so here.
var pollCallsWant = [][]string{
	{ // the first poll reads everything once
		"graphql:ci acme/lib 1",
		"graphql:issues acme/app 1",
		"graphql:prs acme/app 1",
		"graphql:prs acme/lib 1",
		"rest branches/main acme/app 1",
		"rest check-runs/:id/annotations acme/app 1",
		"rest commits/h1/check-runs acme/app 1",
		"rest compare/:id acme/app 1",
		"rest deployments acme/app 1",
		"rest deployments/:id/statuses acme/app 1",
		"rest pulls/:id/files acme/app 3",
		"rest pulls/:id/files acme/lib 1",
		"rest repo acme/app 1",
		"rest rules/branches/main acme/app 1",
		"rest user  1",
	},
	{ // two minutes later: the cached facts are not read again
		"graphql:prs acme/app 1",
		"graphql:prs acme/lib 1",
		"rest compare/:id acme/app 1",
		"rest deployments acme/app 1",
	},
	{ // and the deploy watch's read is answered 304, free
		"graphql:prs acme/app 1",
		"graphql:prs acme/lib 1",
		"rest compare/:id acme/app 1",
		"rest deployments acme/app 1 (1 free)",
	},
}

func TestPollCallCount(t *testing.T) {
	now := at0
	api := &fixtureAPI{}
	p := newCountPoller(t, api.run, &callSrc{}, func() time.Time { return now })
	for i, want := range pollCallsWant {
		api.reset()
		p.pollAll(context.Background())
		if got := api.counts(); !slices.Equal(got, want) {
			t.Errorf("poll %d: calls\n  %s\nwant\n  %s", i+1, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		now = now.Add(2 * time.Minute)
	}
}

// newCountPoller is a poller with fresh caches on gh at clock now.
func newCountPoller(t *testing.T, gh ghclient.Runner, src Source, now func() time.Time) *Poller {
	t.Helper()
	setCacheNow(now)
	UseCache(nil)
	resetScopes()
	ghclient.ResetETags()
	t.Cleanup(func() { setCacheNow(nil); UseCache(nil); resetScopes(); ghclient.ResetETags() })
	return &Poller{Gh: gh, Src: src, Now: now}
}

// callSrc is the fixture's threads: four PRs of acme/app, one of acme/lib,
// a watched merge commit and a linked issue.
type callSrc struct{}

func (callSrc) Snapshot() []PRThread {
	return []PRThread{
		{ID: "t1", URL: "https://github.com/acme/app/pull/1"},
		{ID: "t2", URL: "https://github.com/acme/app/pull/2"},
		{ID: "t3", URL: "https://github.com/acme/app/pull/3"},
		{ID: "t4", URL: "https://github.com/acme/app/pull/4"},
		{ID: "t5", URL: "https://github.com/acme/lib/pull/1"},
	}
}
func (callSrc) Observe(string, core.PR) {}
func (callSrc) Deploys() []DeployThread {
	return []DeployThread{{ID: "t3", Change: "c3", Repo: "acme/app", SHA: "m3", First: true}}
}
func (callSrc) ObserveDeploy(string, string, core.DeployObs) {}
func (callSrc) Issues() []IssueThread {
	return []IssueThread{{ID: "t1", URL: "https://github.com/acme/app/issues/9", Title: "Old", State: "OPEN"}}
}
func (callSrc) ObserveIssue(string, core.Issue) {}

// fixtureAPI answers the fixture's calls like GitHub, with ETags on gh api
// -i reads, and counts them by kind.
type fixtureAPI struct {
	mu    sync.Mutex
	calls map[string]int
	free  map[string]int
}

func (f *fixtureAPI) reset() {
	f.mu.Lock()
	f.calls, f.free = map[string]int{}, map[string]int{}
	f.mu.Unlock()
}

func (f *fixtureAPI) counts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for k, n := range f.calls {
		s := fmt.Sprintf("%s %d", k, n)
		if f.free[k] > 0 {
			s += fmt.Sprintf(" (%d free)", f.free[k])
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func (f *fixtureAPI) count(args []string, free bool) {
	kind, repo := ghclient.Kind(args)
	j := strings.Join(args, " ")
	if kind == "graphql" {
		switch {
		case strings.Contains(j, "pullRequests(last: 20)"):
			kind = "graphql:ci"
		case strings.Contains(j, "issue(number:"):
			kind = "graphql:issues"
		default:
			kind = "graphql:prs"
		}
	}
	k := kind + " " + repo
	f.mu.Lock()
	f.calls[k]++
	if free {
		f.free[k]++
	}
	f.mu.Unlock()
}

const (
	okHead  = "HTTP/2.0 200 OK\r\nEtag: \"e1\"\r\nX-OAuth-Scopes: repo, read:org\r\n\r\n"
	notMod  = "HTTP/2.0 304 Not Modified\r\n\r\n"
	rollOK  = `"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS"}]}}}}]}`
	rollBad = `"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"FAILURE"}]}}}}]}`
)

func (f *fixtureAPI) run(_ context.Context, args ...string) ([]byte, error) {
	j := strings.Join(args, " ")
	conditional := strings.Contains(j, "If-None-Match")
	f.count(args, conditional)
	if conditional {
		return []byte(notMod), nil
	}
	body := func(s string) ([]byte, error) {
		if slices.Contains(args, "-i") {
			return []byte(okHead + s), nil
		}
		return []byte(s), nil
	}
	switch {
	case strings.Contains(j, "pullRequests(last: 20)"):
		return body("0")
	case strings.Contains(j, "issue(number:"):
		return body(`{"data":{"repository":{"i0":{"url":"https://github.com/acme/app/issues/9","number":9,"title":"Old","state":"OPEN"}}}}`)
	case strings.HasPrefix(j, "api graphql") && strings.Contains(j, "name=lib"):
		return body(`{"data":{"repository":{"main":{"name":"main","target":{"oid":"c0"}},
		  "p0":{"state":"OPEN","mergeable":"MERGEABLE","headRefOid":"l1","baseRefName":"main","mergeStateStatus":"CLEAN","commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]}}}}}`)
	case strings.HasPrefix(j, "api graphql"):
		return body(`{"data":{"repository":{"main":{"name":"main","target":{"oid":"c0"}},
		  "p0":{"state":"OPEN","mergeable":"MERGEABLE","headRefOid":"h1","baseRefName":"main","mergeStateStatus":"BLOCKED",` + rollBad + `},
		  "p1":{"state":"OPEN","mergeable":"MERGEABLE","headRefOid":"h2","baseRefName":"main","mergeStateStatus":"BLOCKED",` + rollOK + `},
		  "p2":{"state":"MERGED","mergeable":"UNKNOWN","headRefOid":"h3","baseRefName":"feature","mergeStateStatus":"UNKNOWN","mergedAt":"2026-11-17T19:00:00Z","mergeCommit":{"oid":"m3"},` + rollOK + `},
		  "p3":{"state":"OPEN","mergeable":"MERGEABLE","headRefOid":"h4","baseRefName":"main","mergeStateStatus":"CLEAN",` + rollOK + `}}}}`)
	case j == "api -i user":
		return body("{}")
	case strings.Contains(j, "/pulls/4/files"):
		return body(".github/workflows/ci.yml\n")
	case strings.Contains(j, "/files"):
		return body("main.go\n")
	case strings.Contains(j, "commits/h1/check-runs"):
		return body(`{"check_runs":[{"id":11,"name":"test","conclusion":"failure","output":{"annotations_count":1}}]}`)
	case strings.Contains(j, "check-runs/11/annotations"):
		return body(`[{"path":"a.go","start_line":3,"end_line":3,"annotation_level":"failure","message":"boom"}]`)
	case strings.Contains(j, "rules/branches/main"):
		return body(`[]`)
	case strings.Contains(j, "repos/acme/app/branches/main"):
		return body(`{"protected":true,"protection":{"required_status_checks":{"contexts":["test"]}}}`)
	case strings.Contains(j, "compare/main...m3"):
		return body("behind\n")
	case strings.Contains(j, "default_branch"):
		return body("main\n")
	case strings.Contains(j, "deployments/5/statuses"):
		return body(`[{"state":"success","environment_url":"https://example.com"}]`)
	case strings.Contains(j, "deployments?"):
		return body(`[{"id":5,"sha":"m3","environment":"production"}]`)
	}
	return nil, fmt.Errorf("unexpected gh %s", j)
}
