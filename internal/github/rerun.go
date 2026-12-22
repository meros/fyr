package github

// Re-running a PR's failed workflow runs.

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// Run is a workflow run from gh run list.
type Run struct {
	ID         int64  `json:"databaseId"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HeadSha    string `json:"headSha"`
}

// FailedRuns keeps the completed runs of sha that failed, were cancelled or timed out.
func FailedRuns(runs []Run, sha string) []Run {
	var out []Run
	for _, r := range runs {
		if r.HeadSha != sha || !strings.EqualFold(r.Status, "completed") {
			continue
		}
		switch strings.ToLower(r.Conclusion) {
		case "failure", "cancelled", "timed_out", "startup_failure":
			out = append(out, r)
		}
	}
	return out
}

// RerunFailed reruns the failed jobs of each failed workflow run of the PR's
// head commit. The PR tab's detail of the PR is forgotten after.
func (c *Client) RerunFailed(ctx context.Context, url string) (string, error) {
	defer c.details.Forget(url)
	return rerunFailed(ctx, c.act, url)
}

func rerunFailed(ctx context.Context, gh ghclient.Runner, url string) (string, error) {
	repo, _, ok := core.ParsePR(url)
	canon, _ := core.CanonicalPR(url)
	if !ok {
		return "", fmt.Errorf("not a PR URL: %s", url)
	}
	out, err := gh(ctx, "pr", "view", "--json", "headRefOid", "--", canon)
	if err != nil {
		return "", Friendly(err)
	}
	var v struct {
		Sha string `json:"headRefOid"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.Sha == "" {
		return "", fmt.Errorf("gh pr view: no head commit")
	}
	out, err = gh(ctx, "run", "list", "--repo", repo, "--commit", v.Sha, "--json", "databaseId,name,status,conclusion,headSha", "--limit", "100")
	if err != nil {
		return "", Friendly(err)
	}
	var runs []Run
	if err := json.Unmarshal(out, &runs); err != nil {
		return "", fmt.Errorf("gh run list: %w", err)
	}
	failed := FailedRuns(runs, v.Sha)
	if len(failed) == 0 {
		return "", fmt.Errorf("no failed workflow runs on the head commit %s", short(v.Sha))
	}
	var names, errs []string
	for _, r := range failed {
		if _, err := gh(ctx, "run", "rerun", strconv.FormatInt(r.ID, 10), "--failed", "--repo", repo); err != nil {
			errs = append(errs, r.Name+": "+Friendly(err).Error())
			continue
		}
		names = append(names, r.Name)
	}
	if len(names) == 0 {
		return "", fmt.Errorf("re-run failed: %s", strings.Join(errs, "; "))
	}
	msg := fmt.Sprintf("Re-ran %d failed workflow run%s of %s: %s.", len(names), plural(len(names)), short(v.Sha), strings.Join(names, ", "))
	if len(errs) > 0 {
		msg += " Not re-run: " + strings.Join(errs, "; ")
	}
	return msg, nil
}

func short(sha string) string { return sha[:min(7, len(sha))] }

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
