package github

// Updating a stale-green PR's branch with its base branch on GitHub so CI
// runs again on current main (SPEC 8.4).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// ErrBranchConflict is returned by UpdateBranch when GitHub reports a merge
// conflict between the PR branch and its base branch.
var ErrBranchConflict = errors.New("merge conflict")

const prNodeQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) { id state headRefOid mergeable }
  }
}`

const updateBranchMutation = `mutation($id: ID!, $head: GitObjectID!) {
  updatePullRequestBranch(input: {pullRequestId: $id, expectedHeadOid: $head, updateMethod: MERGE}) {
    pullRequest { headRefOid }
  }
}`

// UpdateBranch merges the PR's base branch into its head branch on GitHub,
// bound to expectedHead, and returns the resulting head commit SHA. When the
// branch is already up to date with its base, it returns the current head SHA
// (equal to expectedHead). The PR tab's detail of the PR is forgotten after.
func (c *Client) UpdateBranch(ctx context.Context, url, expectedHead string) (string, error) {
	defer c.details.Forget(url)
	return c.updateBranch(ctx, c.act, url, expectedHead)
}

func (c *Client) updateBranch(ctx context.Context, gh ghclient.Runner, url, expectedHead string) (string, error) {
	repo, n, ok := core.ParsePR(url)
	if !ok {
		return "", fmt.Errorf("not a PR URL: %s", url)
	}
	if strings.TrimSpace(expectedHead) == "" {
		return "", errors.New("not updated: no head commit was given")
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return "", fmt.Errorf("not a repository: %s", repo)
	}
	if sc := c.missingScope(ctx, gh, url, expectedHead); sc != "" {
		return "", fmt.Errorf("not updated: %s", core.ScopeBlock(&core.PR{MissingScope: sc}))
	}

	out, err := gh(ctx, "api", "graphql", "-f", "query="+prNodeQuery,
		"-f", "owner="+owner, "-f", "name="+name, "-F", "number="+strconv.Itoa(n))
	if err != nil {
		return "", Friendly(err)
	}
	var node struct {
		Data struct {
			Repository struct {
				PullRequest *struct {
					ID         string `json:"id"`
					State      string `json:"state"`
					HeadRefOid string `json:"headRefOid"`
					Mergeable  string `json:"mergeable"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(out, &node); err != nil {
		return "", fmt.Errorf("update branch lookup: %w", err)
	}
	if len(node.Errors) > 0 {
		return "", Friendly(errors.New(node.Errors[0].Message))
	}
	pr := node.Data.Repository.PullRequest
	if pr == nil || pr.ID == "" {
		return "", errors.New("GitHub does not know this PR, or this host's gh cannot see it")
	}
	if pr.State != string(core.PROpen) {
		return "", fmt.Errorf("not updated: the PR is %s", strings.ToLower(pr.State))
	}
	if !core.SameHead(pr.HeadRefOid, expectedHead) {
		return "", errors.New(core.HeadMoved)
	}
	if pr.Mergeable == "CONFLICTING" {
		return "", fmt.Errorf("%w: conflicts with base branch", ErrBranchConflict)
	}

	out, err = gh(ctx, "api", "graphql", "-f", "query="+updateBranchMutation,
		"-f", "id="+pr.ID, "-f", "head="+pr.HeadRefOid)
	var mut struct {
		Data struct {
			UpdatePullRequestBranch *struct {
				PullRequest *struct {
					HeadRefOid string `json:"headRefOid"`
				} `json:"pullRequest"`
			} `json:"updatePullRequestBranch"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(out, &mut)
	msg := ""
	if len(mut.Errors) > 0 {
		msg = mut.Errors[0].Message
	}
	if err != nil || msg != "" {
		if msg == "" {
			msg = err.Error()
		}
		if err != nil {
			c.noteScopeRefusal(err)
		}
		c.noteScopeRefusal(errors.New(msg))
		switch {
		case isUpToDateText(msg):
			return pr.HeadRefOid, nil
		case isConflictText(msg):
			return "", fmt.Errorf("%w: %s", ErrBranchConflict, msg)
		case isHeadMovedText(msg):
			return "", errors.New(core.HeadMoved)
		case err != nil:
			return "", Friendly(err)
		default:
			return "", Friendly(errors.New(msg))
		}
	}
	if mut.Data.UpdatePullRequestBranch == nil || mut.Data.UpdatePullRequestBranch.PullRequest == nil || mut.Data.UpdatePullRequestBranch.PullRequest.HeadRefOid == "" {
		return "", errors.New("update branch: GitHub returned no head commit")
	}
	return mut.Data.UpdatePullRequestBranch.PullRequest.HeadRefOid, nil
}

// BranchConflict reports an UpdateBranch error caused by a merge conflict.
func BranchConflict(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, ErrBranchConflict) || isConflictText(err.Error())
}

// BranchHeadMoved reports an UpdateBranch error caused by the PR head moving
// before GitHub applied the update.
func BranchHeadMoved(err error) bool {
	if err == nil {
		return false
	}
	return isHeadMovedText(err.Error())
}

func isConflictText(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "merge conflict") || strings.Contains(l, "conflicts") || strings.Contains(l, "cannot be cleanly created")
}

func isHeadMovedText(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, strings.ToLower(core.HeadMoved)) ||
		strings.Contains(l, "expected branch to point to") ||
		strings.Contains(l, "expected head") ||
		strings.Contains(l, "head branch was modified")
}

func isUpToDateText(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "already up to date") || strings.Contains(l, "already up-to-date")
}
