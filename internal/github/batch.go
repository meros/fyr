package github

// V0.178: the poller reads the PRs of one repo in one GraphQL query, up to
// BatchMax at a time, instead of one gh pr view per PR.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// BatchMax is the most PRs one query reads.
const BatchMax = 20

// prFields are gh pr view's fields of the poll, in GraphQL.
const prFields = `state mergeable reviewDecision title headRefName headRefOid baseRefName isDraft mergeStateStatus mergedAt
  mergeCommit { oid parents(first: 1) { nodes { oid } } } autoMergeRequest { enabledAt } labels(first: 20) { nodes { name } } reviewThreads(first: 100) { totalCount nodes { isResolved } }
  closingIssuesReferences(first: 10) { nodes { url number title state } }
  commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 100) { pageInfo { hasNextPage } nodes {
    __typename ... on CheckRun { name status conclusion startedAt checkSuite { workflowRun { event createdAt workflow { name } } } }
    ... on StatusContext { context state description } } } } } } }`

// mainFields read the default branch's tip once per query (V0.fresh-ci).
const mainFields = `main: defaultBranchRef { name target { oid ... on Commit { committedDate } } }`

// FetchViews reads the PRs (URLs of one repo) in one query and returns, by
// URL, each one's JSON in gh pr view's shape. A PR GitHub did not return
// is absent, and so is one whose head has more checks than one page holds.
func FetchViews(ctx context.Context, gh ghclient.Runner, repo string, urls []string) (map[string][]byte, error) {
	owner, name, ok := strings.Cut(core.RepoKey(repo), "/")
	if !ok {
		return nil, fmt.Errorf("not a repo: %s", repo)
	}
	var q strings.Builder
	q.WriteString("query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) { " + mainFields)
	for i, u := range urls {
		_, n, ok := core.ParsePR(u)
		if !ok {
			return nil, fmt.Errorf("not a PR URL: %s", u)
		}
		fmt.Fprintf(&q, " p%d: pullRequest(number: %d) { %s }", i, n, prFields)
	}
	q.WriteString(" } }")
	out, err := gh(ctx, "api", "graphql", "-f", "query="+q.String(), "-F", "owner="+owner, "-F", "name="+name)
	if err != nil && len(out) == 0 {
		return nil, err
	}
	// A PR that does not exist is null with an error; the others still come.
	var v struct {
		Data struct {
			Repository map[string]json.RawMessage `json:"repository"`
		} `json:"data"`
	}
	if jerr := json.Unmarshal(out, &v); jerr != nil {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("batched PR read: %w", jerr)
	}
	var main batchMain
	if raw := v.Data.Repository["main"]; len(raw) > 0 {
		_ = json.Unmarshal(raw, &main)
	}
	views := map[string][]byte{}
	for i, u := range urls {
		var p *batchPR
		if raw := v.Data.Repository[fmt.Sprintf("p%d", i)]; len(raw) > 0 {
			_ = json.Unmarshal(raw, &p)
		}
		if p == nil || p.moreChecks() {
			continue
		}
		pv := p.view()
		// V0.fresh-ci: main as this read saw it, on a PR that lands on it.
		if main.Name != "" && main.Target.Oid != "" && p.BaseRefName == main.Name {
			pv["main"] = main.Target.Oid
			if main.Target.CommittedDate != nil {
				pv["mainAt"] = *main.Target.CommittedDate
			}
		}
		b, _ := json.Marshal(pv)
		views[u] = b
	}
	return views, nil
}

// batchMain is the repo's default branch and its tip.
type batchMain struct {
	Name   string `json:"name"`
	Target struct {
		Oid           string  `json:"oid"`
		CommittedDate *string `json:"committedDate"`
	} `json:"target"`
}

type batchPR struct {
	State            string          `json:"state"`
	Mergeable        string          `json:"mergeable"`
	ReviewDecision   *string         `json:"reviewDecision"`
	Title            string          `json:"title"`
	HeadRefName      string          `json:"headRefName"`
	HeadRefOid       string          `json:"headRefOid"`
	BaseRefName      string          `json:"baseRefName"`
	IsDraft          bool            `json:"isDraft"`
	MergeStateStatus string          `json:"mergeStateStatus"`
	MergedAt         *string         `json:"mergedAt"`
	MergeCommit      json.RawMessage `json:"mergeCommit"`
	AutoMergeRequest json.RawMessage `json:"autoMergeRequest"`
	Labels           *struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"labels"`
	ReviewThreads *struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			IsResolved bool `json:"isResolved"`
		} `json:"nodes"`
	} `json:"reviewThreads"`
	// V0.thread-issues: the issues the PR closes.
	ClosingIssues *struct {
		Nodes []batchIssue `json:"nodes"`
	} `json:"closingIssuesReferences"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				Rollup *struct {
					Contexts struct {
						PageInfo struct {
							HasNextPage bool `json:"hasNextPage"`
						} `json:"pageInfo"`
						Nodes []map[string]any `json:"nodes"`
					} `json:"contexts"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

// moreChecks reports a head with more checks than the query read
// (V0.merge-pending-held): one past the first 100 may be pending or red, so
// the PR is left out and the poller reads it alone with gh pr view, which
// reads every page. Re-runs pile up on one head, so a busy PR gets there.
func (p *batchPR) moreChecks() bool {
	for _, c := range p.Commits.Nodes {
		if c.Commit.Rollup != nil && c.Commit.Rollup.Contexts.PageInfo.HasNextPage {
			return true
		}
	}
	return false
}

// view is the PR as gh pr view --json prints it.
func (p *batchPR) view() map[string]any {
	rollup := []map[string]any{}
	for _, c := range p.Commits.Nodes {
		if c.Commit.Rollup != nil {
			for _, n := range c.Commit.Rollup.Contexts.Nodes {
				rollup = append(rollup, flatCheck(n))
			}
		}
	}
	rd := ""
	if p.ReviewDecision != nil {
		rd = *p.ReviewDecision
	}
	v := map[string]any{"state": p.State, "mergeable": p.Mergeable, "reviewDecision": rd, "title": p.Title,
		"headRefName": p.HeadRefName, "headRefOid": p.HeadRefOid, "baseRefName": p.BaseRefName, "isDraft": p.IsDraft,
		"mergeStateStatus": p.MergeStateStatus, "mergeCommit": p.MergeCommit, "autoMergeRequest": p.AutoMergeRequest,
		"statusCheckRollup": rollup}
	// V0.sensitive-pr: the labels, as gh pr view prints them.
	labels := []map[string]any{}
	if p.Labels != nil {
		for _, l := range p.Labels.Nodes {
			labels = append(labels, map[string]any{"name": l.Name})
		}
	}
	v["labels"] = labels
	// V0.review-threads: the unresolved review threads, which gh pr view
	// cannot read. Threads past the first 100 count as unresolved.
	if t := p.ReviewThreads; t != nil {
		n := t.TotalCount - len(t.Nodes)
		for _, r := range t.Nodes {
			if !r.IsResolved {
				n++
			}
		}
		v["unresolvedThreads"] = n
	}
	if p.ClosingIssues != nil { // V0.thread-issues
		v["closingIssues"] = p.ClosingIssues.Nodes
	}
	if len(p.MergeCommit) == 0 {
		v["mergeCommit"] = nil
	}
	if len(p.AutoMergeRequest) == 0 {
		v["autoMergeRequest"] = nil
	}
	if p.MergedAt != nil {
		v["mergedAt"] = *p.MergedAt
	}
	return v
}

// flatCheck puts a CheckRun's workflow name where gh pr view prints it
// (workflowName), which V0.ci-superseded-checks reads to tell two runs of
// one check from two checks of the same name in different workflows.
func flatCheck(n map[string]any) map[string]any {
	cs, ok := n["checkSuite"].(map[string]any)
	if !ok {
		return n
	}
	out := make(map[string]any, len(n))
	for k, v := range n {
		if k != "checkSuite" {
			out[k] = v
		}
	}
	if wr, ok := cs["workflowRun"].(map[string]any); ok {
		// V0.fresh-ci: when the run was created, and by which event.
		if v, ok := wr["createdAt"].(string); ok {
			out["runCreatedAt"] = v
		}
		if v, ok := wr["event"].(string); ok {
			out["runEvent"] = v
		}
		if wf, ok := wr["workflow"].(map[string]any); ok {
			if name, ok := wf["name"].(string); ok {
				out["workflowName"] = name
			}
		}
	}
	return out
}
