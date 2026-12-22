package github

// The CI runs and statuses of a head, for the merge train (V0.merge-train):
// a head's commit status by name, its pull_request runs still going, and
// the cancel of one run.

import (
	"context"
	"fmt"
	"strings"
)

// CommitStatus is the state of the newest commit status name on sha in repo
// ("success", "failure", ...), or "" when there is none.
func (c *Client) CommitStatus(ctx context.Context, repo, sha, name string) (string, error) {
	out, err := c.act(ctx, "api", fmt.Sprintf("repos/%s/commits/%s/status", repo, sha),
		"--jq", fmt.Sprintf(`.statuses[] | select(.context==%q) | .state`, name))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]), nil
}

// ActiveRuns are the ids of the pull_request workflow runs of sha in repo
// that are queued, waiting or in progress (the first 20 runs).
func (c *Client) ActiveRuns(ctx context.Context, repo, sha string) ([]string, error) {
	out, err := c.act(ctx, "api", fmt.Sprintf("repos/%s/actions/runs?head_sha=%s&event=pull_request&per_page=20", repo, sha),
		"--jq", `.workflow_runs[] | select(.status=="queued" or .status=="in_progress" or .status=="waiting" or .status=="pending" or .status=="requested") | .id`)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// CancelRun cancels the workflow run id of repo.
func (c *Client) CancelRun(ctx context.Context, repo, id string) error {
	_, err := c.act(ctx, "api", "-X", "POST", fmt.Sprintf("repos/%s/actions/runs/%s/cancel", repo, id))
	return err
}
