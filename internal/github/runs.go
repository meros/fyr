package github

// The CI runs and statuses of a head, for the merge train:
// a head's commit status by name, its pull_request runs still going, the
// cancel of one run, and which runs a passed train stands in for.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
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

// ActiveRuns are the ids of the pull_request runs of sha in repo that are
// queued, waiting or in progress (of the first 20 runs) and whose workflow
// is one of workflows, by its file's name ("pr.yml").
func (c *Client) ActiveRuns(ctx context.Context, repo, sha string, workflows []string) ([]string, error) {
	out, err := c.act(ctx, "api", fmt.Sprintf("repos/%s/actions/runs?head_sha=%s&event=pull_request&per_page=20", repo, sha),
		"--jq", `.workflow_runs[] | select(.status=="queued" or .status=="in_progress" or .status=="waiting" or .status=="pending" or .status=="requested") | "\(.id) \(.path)"`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for l := range strings.Lines(string(out)) {
		id, file, _ := strings.Cut(strings.TrimSpace(l), " ")
		file, _, _ = strings.Cut(file, "@") // GitHub may add the ref
		if id != "" && slices.Contains(workflows, path.Base(file)) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// CancelRun cancels the workflow run id of repo.
func (c *Client) CancelRun(ctx context.Context, repo, id string) error {
	_, err := c.act(ctx, "api", "-X", "POST", fmt.Sprintf("repos/%s/actions/runs/%s/cancel", repo, id))
	return err
}

// CoveredKeep is how long Fyr remembers that a passed train stands in for a
// run; a PR open longer on the same head asks for its checks again.
const CoveredKeep = 30 * 24 * time.Hour

const (
	coveredRunsKey = "github.coveredRuns"
	coveredRunsMax = 1000
)

// CoverRuns records that a passed merge train stands in for the runs ids of
// repo (V0.train-covered-runs): their checks that are cancelled or still
// going no longer count (coveredByTrain). The train calls it before it
// cancels a run, so no read of the checks sees the cancel without the record,
// also after a restart. On an error nothing is recorded, and nothing may be
// cancelled. A run belongs to one head, so a push takes no credit from it.
func (c *Client) CoverRuns(repo string, ids []string) error {
	c.coveredMu.Lock()
	defer c.coveredMu.Unlock()
	now := c.now()
	m := map[string]time.Time{}
	for k, at := range c.covered {
		if now.Sub(at) < CoveredKeep {
			m[k] = at
		}
	}
	for _, id := range ids {
		m[runKey(repo, id)] = now
	}
	if len(m) > coveredRunsMax {
		ks := slices.SortedFunc(maps.Keys(m), func(a, b string) int { return cmp.Or(m[b].Compare(m[a]), cmp.Compare(a, b)) })
		for _, k := range ks[coveredRunsMax:] {
			delete(m, k)
		}
	}
	if c.kv != nil {
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if err := c.kv.SetKV(coveredRunsKey, string(b)); err != nil {
			return err
		}
	}
	c.covered = m
	return nil
}

func (c *Client) loadCoveredRuns(now time.Time) {
	raw, err := c.kv.GetKV(coveredRunsKey)
	if err != nil {
		log.Printf("github: read the runs merge trains stand in for: %v", err)
		return
	}
	if raw == "" {
		return
	}
	var m map[string]time.Time
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	maps.DeleteFunc(m, func(_ string, at time.Time) bool { return now.Sub(at) >= CoveredKeep })
	c.coveredMu.Lock()
	c.covered = m
	c.coveredMu.Unlock()
}

// runCovered reports whether the check at url (its details link) is a job of
// a run of repo that CoverRuns recorded.
func (c *Client) runCovered(repo, url string) bool {
	m := runURL.FindStringSubmatch(url)
	if m == nil {
		return false
	}
	c.coveredMu.Lock()
	defer c.coveredMu.Unlock()
	at, ok := c.covered[runKey(repo, m[1])]
	return ok && c.now().Sub(at) < CoveredKeep
}

func runKey(repo, id string) string { return strings.ToLower(repo) + "#" + id }
