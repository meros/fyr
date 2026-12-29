package github

// Merging a PR: the host's last look before it merges (MergeBlock), the
// merge itself, and its retries while GitHub is in trouble.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// merge merges a PR with gh (the pr.merge effect), only while its head is
// head: GitHub refuses the merge when the head moved.
func merge(ctx context.Context, gh ghclient.Runner, url, method, head string) (string, error) {
	canon, ok := core.CanonicalPR(url)
	if !ok {
		return "", fmt.Errorf("not a PR URL: %s", url)
	}
	if head == "" || strings.HasPrefix(head, "-") {
		return "", errors.New("a merge needs the head commit")
	}
	if method == "" {
		method = "squash"
	}
	out, err := gh(ctx, "pr", "merge", "--"+method, "--match-head-commit", head, "--", canon)
	return strings.TrimSpace(string(out)), err
}

// MergeBlock is why the host refuses to merge, or "".
func MergeBlock(d Detail) string {
	base := d.Base
	if base == "" {
		base = "the base branch"
	}
	switch {
	case d.State == core.PRMerged:
		return "The PR is already merged"
	case d.State != core.PROpen:
		return "The PR is closed"
	case d.Draft || d.MergeState == "DRAFT":
		return "The PR is a draft"
	case d.Mergeable == "CONFLICTING" || d.MergeState == "DIRTY":
		return "Conflicts with " + base
	case d.MergeState == "BEHIND":
		return "Behind " + base + ": update the branch first"
	}
	gating := d.gating()
	fails := 0
	for _, c := range gating {
		if c.State == checkFail {
			fails++
		}
	}
	switch {
	case d.MergeState == "BLOCKED" && fails == 1:
		return "Blocked: 1 failing check"
	case d.MergeState == "BLOCKED" && fails > 1:
		return fmt.Sprintf("Blocked: %d failing checks", fails)
	case d.Checked == core.ChecksPending || (d.Checked == "" && len(gating) == 0):
		// a merge waits for CI; no check reported is not green
		// (a detail that was not summed up, with no checks, neither).
		return waitCI(d)
	}
	for _, c := range gating { // a detail that was not summed up
		if c.State == checkRunning {
			return waitCI(d)
		}
	}
	if d.MergeState == "BLOCKED" {
		switch {
		case d.ReviewDecision == "REVIEW_REQUIRED":
			return "Review required"
		case d.ReviewDecision == "CHANGES_REQUESTED":
			return "Changes requested"
		}
		return "Blocked by branch rules"
	}
	return ""
}

// waitCI is MergeBlock's refusal while CI has not passed.
func waitCI(d Detail) string {
	on := "the head"
	if len(d.HeadSha) >= 7 {
		on = d.HeadSha[:7]
	}
	if len(d.gating()) == 0 {
		return "No check has reported on " + on + " yet: " + core.WaitsForCI
	}
	return "CI has not passed on " + on + " yet: " + core.WaitsForCI
}

var methods = map[string]bool{"squash": true, "merge": true, "rebase": true}

// MergeChecked reads the PR again and merges it unless MergeBlock refuses
// or its head is not head, the commit the owner saw. The PR tab's
// detail of the PR is forgotten after.
func (c *Client) MergeChecked(ctx context.Context, url, method, head string) (string, error) {
	defer c.details.Forget(url)
	return c.mergeChecked(ctx, c.act, url, method, head)
}

// mergeChecked is MergeChecked on gh.
//
// when GitHub's own trouble (a 5xx, a lost
// connection) answers the merge or the read, the merge may still have
// happened. MergeChecked waits, reads the PR again, and takes a merged PR as
// the merge's success; an open one is merged again. Only when GitHub fails
// every try does it fail, with GitHubFailed. Each try is one read and at most
// one merge, after a wait of seconds: no tight loop on GitHub's API.
func (c *Client) mergeChecked(ctx context.Context, gh ghclient.Runner, url, method, head string) (string, error) {
	if method == "" {
		method = "squash"
	}
	if !methods[method] {
		return "", fmt.Errorf("unknown merge method %q", method)
	}
	if head == "" {
		return "", errors.New("not merged: no head commit was given")
	}
	var trouble error // GitHub's last passing failure, nil when none
	moved, failed := 0, 0
	wait := func(d time.Duration) bool {
		select {
		case <-time.After(d):
			return true
		case <-ctx.Done():
			return false
		}
	}
	for {
		d, err := c.fetchDetail(ctx, gh, url)
		if err != nil {
			if !GitHubTrouble(err) {
				return "", err
			}
			trouble = err
			if failed >= len(troubleBackoff) || !wait(troubleBackoff[failed]) {
				return "", githubFailed(trouble, failed+1)
			}
			failed++
			continue
		}
		if trouble != nil && d.State == core.PRMerged {
			// The merge GitHub answered with an error went through.
			return "Merged (GitHub answered with an error, but the PR is merged)", nil
		}
		if d.State == core.PRMerged {
			// Merged on GitHub before the press: what the owner asked for is
			// done, whatever head it merged with (V0.merged-card-goes).
			return core.AlreadyMerged, nil
		}
		if !core.SameHead(d.HeadSha, head) {
			return "", errors.New(core.HeadMoved)
		}
		if why := MergeBlock(d); why != "" {
			return "", fmt.Errorf("not merged: %s", why)
		}
		if sc := c.missingScope(ctx, gh, url, d.HeadSha); sc != "" {
			return "", fmt.Errorf("not merged: %s", core.ScopeBlock(&core.PR{MissingScope: sc}))
		}
		out, err := merge(ctx, gh, url, method, d.HeadSha)
		c.noteScopeRefusal(err)
		switch {
		case err == nil:
			return out, nil
		case GitHubTrouble(err):
			trouble = err
			if failed >= len(troubleBackoff) || !wait(troubleBackoff[failed]) {
				return out, githubFailed(trouble, failed+1)
			}
			failed++
		case strings.Contains(err.Error(), baseModified) && moved < len(mergeBackoff):
			// another merge landed first; the same head may still merge
			if !wait(mergeBackoff[moved]) {
				return out, Friendly(err)
			}
			moved++
		default:
			return out, Friendly(err)
		}
	}
}

// githubFailed is the refusal of a merge GitHub's trouble stopped tries
// times, with the first line of its last answer.
func githubFailed(err error, tries int) error {
	line := strings.TrimSpace(err.Error())
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	if len(line) > 200 {
		line = line[:200] + "…"
	}
	return fmt.Errorf("not merged: %s: GitHub answered with its own error on %d tries, and the PR is still open (%s)", core.GitHubFailed, tries, line)
}

// GitHubTrouble reports an error that is GitHub's own passing trouble: a 5xx, GraphQL's "Something went wrong", or a
// connection that failed or timed out. A refusal (a conflict, a rule, a 4xx),
// a rate limit or a failed login is not: trying again does not help those.
func GitHubTrouble(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	if troubleStatus.MatchString(s) {
		return true
	}
	for _, w := range troubleWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// troubleStatus is a 5xx as gh writes it: "HTTP 502", "status code: 502".
var troubleStatus = regexp.MustCompile(`(?:http|status code:?)\s+5\d\d\b`)

// troubleWords name GitHub's passing trouble when no status is given.
var troubleWords = []string{
	"something went wrong while executing your query",
	"bad gateway", "service unavailable", "gateway timeout", "internal server error",
	"connection reset", "connection refused", "i/o timeout", "tls handshake timeout",
	"unexpected eof", "server closed", ": eof",
}

// troubleBackoff is the wait before each further read after GitHub's
// trouble: 4 tries over about 50 s, so a short
// outage passes and a long one fails within a minute.
var troubleBackoff = []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second}

// baseModified is GitHub's refusal when the base moved during a merge.
const baseModified = "Base branch was modified"

// mergeBackoff is the wait before each further try of such a merge:
// 3 tries in all.
var mergeBackoff = []time.Duration{2 * time.Second, 5 * time.Second}
