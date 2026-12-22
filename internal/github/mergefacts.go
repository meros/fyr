package github

// V0.merge-brief: what Fyr reads of a PR when an agent asks to merge it: its
// files (kinds and sensitive paths for the card) and, when the agent named
// places to look at, its diff to cut those hunks from. Two gh calls at most,
// once per merge ask.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// maxDiffBytes bounds the diff Fyr keeps in memory to cut hunks from.
const maxDiffBytes = 4 << 20

// MergeFacts reads the PR's files and sums them up; with diff, it also
// returns the PR's unified diff ("" when it is too large).
func (c *Client) MergeFacts(ctx context.Context, url string, diff bool) (core.MergeFacts, string, error) {
	return fetchMergeFacts(ctx, c.act, url, diff)
}

func fetchMergeFacts(ctx context.Context, gh ghclient.Runner, url string, diff bool) (core.MergeFacts, string, error) {
	canon, ok := core.CanonicalPR(url)
	if !ok {
		return core.MergeFacts{}, "", fmt.Errorf("not a PR URL: %s", url)
	}
	out, err := gh(ctx, "pr", "view", "--json", "headRefOid,additions,deletions,changedFiles,files", "--", canon)
	if err != nil {
		return core.MergeFacts{}, "", Friendly(err)
	}
	var v struct {
		Head         string          `json:"headRefOid"`
		Additions    int             `json:"additions"`
		Deletions    int             `json:"deletions"`
		ChangedFiles int             `json:"changedFiles"`
		Files        []core.DiffFile `json:"files"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return core.MergeFacts{}, "", fmt.Errorf("gh pr view: %w", err)
	}
	f := core.ReadFacts(v.Head, v.Files, v.ChangedFiles, v.Additions, v.Deletions)
	if !diff {
		return f, "", nil
	}
	d, err := gh(ctx, "pr", "diff", "--", canon)
	if err != nil || len(d) > maxDiffBytes {
		return f, "", nil // the facts stand without the hunks
	}
	return f, string(d), nil
}
