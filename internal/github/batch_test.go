package github

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// counting answers every call with ok and counts what reached GitHub.
type counting struct {
	calls []string
	out   func(args []string) ([]byte, error)
}

func (c *counting) run(_ context.Context, args ...string) ([]byte, error) {
	c.calls = append(c.calls, strings.Join(args, " "))
	if c.out != nil {
		return c.out(args)
	}
	return []byte("[]"), nil
}

var at0 = time.Date(2026, 11, 17, 20, 0, 0, 0, time.UTC)

// V0.178: three PRs of one repo are one GraphQL call; a PR the batch did
// not return is read alone.
func TestPollerBatchesAReposPRs(t *testing.T) {
	batch := `{"data":{"repository":{
	  "p0":{"state":"OPEN","mergeable":"MERGEABLE","reviewDecision":null,"title":"one","headRefName":"a","headRefOid":"h1","baseRefName":"main","isDraft":false,"mergeStateStatus":"CLEAN","mergedAt":null,"mergeCommit":null,"autoMergeRequest":null,"labels":{"nodes":[{"name":"Sensitive"}]},
	    "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[{"__typename":"CheckRun","name":"go","status":"COMPLETED","conclusion":"SUCCESS"}]}}}}]}},
	  "p1":{"state":"MERGED","mergeable":"UNKNOWN","reviewDecision":"APPROVED","title":"two","headRefName":"b","headRefOid":"h2","baseRefName":"main","isDraft":false,"mergeStateStatus":"UNKNOWN","mergedAt":"2026-11-17T19:00:00Z","mergeCommit":{"oid":"m2"},"autoMergeRequest":null,
	    "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[{"__typename":"StatusContext","context":"ci","state":"PENDING"}]}}}}]}},
	  "p2":null}},"errors":[{"message":"Could not resolve to a PullRequest with the number of 3."}]}`
	c := &counting{out: func(args []string) ([]byte, error) {
		j := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(j, "api graphql") && strings.Contains(j, "p2: pullRequest(number: 3)"):
			return []byte(batch), errors.New("exit status 1")
		case strings.HasPrefix(j, "pr view"):
			return []byte("GraphQL: Could not resolve to a PullRequest with the number of 3."), errors.New("gh pr view: Could not resolve to a PullRequest")
		case strings.Contains(j, "repos/o/r") && strings.Contains(j, "default_branch"):
			return []byte("main\n"), nil
		}
		return nil, errors.New("unexpected " + j)
	}}
	src := &prSrc{ts: []PRThread{{ID: "t1", URL: "https://github.com/o/r/pull/1"}, {ID: "t2", URL: "https://github.com/o/r/pull/2"}, {ID: "t3", URL: "https://github.com/o/r/pull/3"}}}
	p := &Poller{C: clientOn(c.run, nil), Src: src}
	p.pollAll(context.Background())
	gql, views := 0, 0
	for _, x := range c.calls {
		if strings.HasPrefix(x, "api graphql") {
			gql++
		}
		if strings.HasPrefix(x, "pr view") {
			views++
		}
	}
	if gql != 1 || views != 1 {
		t.Fatalf("graphql %d, pr view %d: %v", gql, views, c.calls)
	}
	one, two := src.got["t1"], src.got["t2"]
	if one.Title != "one" || one.Checks != core.ChecksPass || one.Head != "h1" || one.State != "OPEN" || !one.Sensitive { // V0.sensitive-pr
		t.Fatalf("one %+v", one)
	}
	if two.Sensitive || two.State != "MERGED" || two.MergeSHA != "m2" || two.MergedAt == nil || two.Checks != core.ChecksPending || two.Review != "APPROVED" {
		t.Fatalf("two %+v", two)
	}
	if _, ok := src.got["t3"]; ok {
		t.Fatal("a missing PR is ended only on the second answer (V0.72)")
	}
}

type prSrc struct {
	ts  []PRThread
	got map[string]core.PR
}

func (s *prSrc) Snapshot() []PRThread { return s.ts }
func (s *prSrc) Observe(id string, pr core.PR) {
	if s.got == nil {
		s.got = map[string]core.PR{}
	}
	s.got[id] = pr
}

// V0.review-threads: a repo's one PR is read in the batched query too, and
// that query counts its unresolved review threads; a BLOCKED green PR gets
// the pull_request rule's parameters with the rules it already read. The
// shape of #1008 on 20 Nov: 0 approvals, threads must be resolved, one
// bot thread open. No call is added: one GraphQL read and one rules read.
func TestPollerReadsReviewThreadsAndRuleParameters(t *testing.T) {
	batch := `{"data":{"repository":{
	  "p0":{"state":"OPEN","mergeable":"MERGEABLE","reviewDecision":null,"title":"one","headRefName":"a","headRefOid":"h1","baseRefName":"main","isDraft":false,"mergeStateStatus":"BLOCKED","mergedAt":null,"mergeCommit":null,"autoMergeRequest":null,
	    "reviewThreads":{"totalCount":3,"nodes":[{"isResolved":true},{"isResolved":false},{"isResolved":true}]},
	    "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[{"__typename":"CheckRun","name":"go","status":"COMPLETED","conclusion":"SUCCESS"}]}}}}]}}}}}`
	rules := `[{"type":"pull_request","parameters":{"required_approving_review_count":0,"required_review_thread_resolution":true}},
	  {"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"go"}]}}]`
	c := &counting{out: func(args []string) ([]byte, error) {
		j := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(j, "api graphql") && strings.Contains(j, "p0: pullRequest(number: 1008)") && strings.Contains(j, "reviewThreads(first: 100) { totalCount nodes { isResolved } }"):
			return []byte(batch), nil
		case j == "api repos/o/r/rules/branches/main":
			return []byte(rules), nil
		}
		return nil, errors.New("unexpected " + j)
	}}
	src := &prSrc{ts: []PRThread{{ID: "t1", URL: "https://github.com/o/r/pull/1008"}}}
	(&Poller{C: clientOn(c.run, nil), Src: src}).pollAll(context.Background())
	// the login's scopes are read once an hour whatever the PRs (scopes.go)
	c.calls = slices.DeleteFunc(c.calls, func(x string) bool { return x == "api -i user" })
	if len(c.calls) != 2 {
		t.Fatalf("calls: %v", c.calls)
	}
	p := src.got["t1"]
	if p.Review != "" || p.Approvals != 0 || !p.ThreadResolution || p.UnresolvedThreads != 1 || len(p.MissingChecks) != 0 {
		t.Fatalf("read %+v", p)
	}
}

// V0.merge-pending-held: the batched read sees the first 100 checks of a
// head. A head with more (re-runs pile up) may hide a pending one past
// them, so the poll read the PR green while the runner's gh pr view, which
// reads every page, found it pending. Such a PR is read alone.
func TestPollerReadsAPRWithMoreChecksAlone(t *testing.T) {
	batch := `{"data":{"repository":{
	  "p0":{"state":"OPEN","mergeable":"MERGEABLE","reviewDecision":null,"title":"one","headRefName":"a","headRefOid":"h1","baseRefName":"main","isDraft":false,"mergeStateStatus":"CLEAN","mergedAt":null,"mergeCommit":null,"autoMergeRequest":null,
	    "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":true},"nodes":[{"__typename":"CheckRun","name":"go","status":"COMPLETED","conclusion":"SUCCESS"}]}}}}]}}}}}`
	view := `{"state":"OPEN","mergeable":"MERGEABLE","reviewDecision":"","title":"one","headRefName":"a","headRefOid":"h1","baseRefName":"main","isDraft":false,"mergeStateStatus":"CLEAN","labels":[],
	  "statusCheckRollup":[{"__typename":"CheckRun","name":"go","status":"COMPLETED","conclusion":"SUCCESS"},{"__typename":"StatusContext","context":"review","state":"PENDING"}]}`
	c := &counting{out: func(args []string) ([]byte, error) {
		j := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(j, "api graphql"):
			return []byte(batch), nil
		case strings.HasPrefix(j, "pr view"):
			return []byte(view), nil
		}
		return []byte("[]"), nil
	}}
	src := &prSrc{ts: []PRThread{{ID: "t1", URL: "https://github.com/o/r/pull/1"}, {ID: "t2", URL: "https://github.com/o/r/pull/2"}}}
	p := &Poller{C: clientOn(c.run, nil), Src: src}
	p.pollAll(context.Background())
	if got := src.got["t1"]; got.Checks != core.ChecksPending {
		t.Fatalf("a check past the first page was not read: %+v (calls %v)", got, c.calls)
	}
}
