package github

// Which commits are the head of a merged PR (V0.settled-open-changes): a
// squash merge leaves a branch whose commits are not on main, and only the
// PR says that its work landed.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/meros/fyr/internal/core"
)

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// MergedHeads are those of cs that are the head of a merged PR of their
// repo, for any number of repos in one query. It is a background read: it
// gives way to the budget. A name that is no repo or no full commit id is
// left out.
func (c *Client) MergedHeads(ctx context.Context, cs []core.RepoCommit) (map[core.RepoCommit]bool, error) {
	var repos []string
	byRepo := map[string][]string{}
	for i, x := range cs {
		if core.RepoKey(x.Repo) == "" || !fullSHA.MatchString(x.SHA) {
			continue
		}
		if !slices.Contains(repos, x.Repo) {
			repos = append(repos, x.Repo)
		}
		byRepo[x.Repo] = append(byRepo[x.Repo], fmt.Sprintf(` c%d: object(oid: "%s") { ... on Commit { associatedPullRequests(first: 10) { nodes { state headRefOid } } } }`, i, x.SHA))
	}
	if len(repos) == 0 {
		return nil, nil
	}
	var q strings.Builder
	q.WriteString("query {")
	for i, r := range repos {
		owner, name, _ := strings.Cut(r, "/")
		fmt.Fprintf(&q, ` r%d: repository(owner: "%s", name: "%s") {%s }`, i, owner, name, strings.Join(byRepo[r], ""))
	}
	q.WriteString(" }")
	out, err := c.poll(ctx, "api", "graphql", "-f", "query="+q.String())
	if err != nil && len(out) == 0 {
		return nil, err
	}
	// A repo or a commit GitHub does not know is null with an error; the
	// others still come.
	var v struct {
		Data map[string]map[string]*struct {
			PRs struct {
				Nodes []struct {
					State string `json:"state"`
					Head  string `json:"headRefOid"`
				} `json:"nodes"`
			} `json:"associatedPullRequests"`
		} `json:"data"`
	}
	if jerr := json.Unmarshal(out, &v); jerr != nil || v.Data == nil {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("merged heads read: no answer (%v)", jerr)
	}
	got := map[core.RepoCommit]bool{}
	for i, x := range cs {
		o := v.Data[fmt.Sprintf("r%d", slices.Index(repos, x.Repo))][fmt.Sprintf("c%d", i)]
		if o == nil {
			continue
		}
		for _, p := range o.PRs.Nodes {
			if p.State == "MERGED" && p.Head == x.SHA {
				got[x] = true
			}
		}
	}
	return got, nil
}
