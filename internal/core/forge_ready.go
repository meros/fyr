package core

import (
	"fmt"
	"strings"
)

// The values of Ready (decision 0024 section 5).
const (
	ReadyMerge  = "Merge"
	ReadyReview = "Review and merge"
)

// HeadMoved is the refusal of a merge whose head is not the PR's head any
// more: nothing was merged.
const HeadMoved = "The head moved. Look again."

// AlreadyMerged is the good result of a merge whose PR somebody merged on
// GitHub before Fyr could (V0.merged-card-goes); AlreadyMergedPR is why a
// press on it is refused once Fyr has read that.
const (
	AlreadyMerged   = "The PR was already merged on GitHub."
	AlreadyMergedPR = "The PR is already merged"
)

// GitHubFailed opens the refusal of a merge that GitHub's own trouble (a
// 5xx, a lost connection) stopped on every try:
// the PR was not merged, and nothing in it is the cause.
const GitHubFailed = "GitHub failed, not the PR"

// WaitsForCI ends the refusal of a merge whose checks have not passed on
// the asked head yet. A merge the runner refuses only for that is
// not a failed merge: its ask goes back to held.
const WaitsForCI = "Merge waits for CI"

// Ready is what a PR waits for from the owner: "Merge" when it is
// open, not a draft, its checks pass (none is not pass), it has no conflict,
// GitHub's merge state is CLEAN or HAS_HOOKS, no auto-merge is set and the
// thread has no run or task running; "Review and merge" when the same holds
// except that only a required review blocks it; "" otherwise.
func Ready(pr *PR, threadRunning bool) string {
	if !pr.Open() || pr.Draft || pr.Checks != ChecksPass || pr.Conflict || pr.AutoMerge || threadRunning {
		return ""
	}
	switch pr.MergeState {
	case "CLEAN", "HAS_HOOKS":
		return ReadyMerge
	case "BLOCKED":
		if pr.Review == "REVIEW_REQUIRED" {
			return ReadyReview
		}
	}
	return ""
}

// afterBlock returns why host-projected CondAfter blocks a merge of c, or "".
func afterBlock(c *Change) string {
	if c == nil {
		return ""
	}
	if k := condition(c, CondAfter); k != nil && (k.Status == CondPending || k.Status == CondFail) {
		if k.Reason != "" {
			return k.Reason
		}
		if k.Status == CondFail {
			return "Upstream dependency did not land"
		}
		return "Waiting for upstream dependency"
	}
	return ""
}

// ChangeReady is Ready for a Change, also gating on host-projected CondAfter:
// returns "" whenever CondAfter is pending or failed (decision 0054).
func ChangeReady(c *Change, threadRunning bool) string {
	if c == nil || afterBlock(c) != "" {
		return ""
	}
	return Ready(c.PR, threadRunning)
}

// changeAutoMergeReady reports whether c is ready for Fyr's auto-merge in an
// opted-in repo: not blocked by an upstream CondAfter dependency, and its PR
// is open, not a draft, has passed checks or is confirmed no-CI (ChecksNone,
// never ChecksPending), has no conflict, merge state CLEAN or HAS_HOOKS, and
// no GitHub auto-merge set.
func changeAutoMergeReady(c *Change) bool {
	if c == nil || afterBlock(c) != "" {
		return false
	}
	pr := c.PR
	if !pr.Open() || pr.Draft || (pr.Checks != ChecksPass && pr.Checks != ChecksNone) || pr.Conflict || pr.AutoMerge {
		return false
	}
	return pr.MergeState == "CLEAN" || pr.MergeState == "HAS_HOOKS"
}

// checksWait is why a merge of args.pr waits for CI, or "": Fyr
// reads its checks as pending, which is also an empty check list on a repo
// with CI (the poller decides that). A repo with no CI reads none and does
// not wait; failed checks block merge, and GitHub refuses a merge its
// branch rules block. The runner reads GitHub again before it merges.
func checksWait(t *Thread, args map[string]any) string {
	url, _ := args["pr"].(string)
	c := changeByPR(t, url)
	if why := afterBlock(c); why != "" {
		return why
	}
	if c != nil && c.PR != nil && c.PR.Open() {
		if why := ScopeBlock(c.PR); why != "" {
			return why // GitHub would refuse it
		}
	}
	if c == nil || !c.PR.Open() || c.PR.Checks != ChecksPending {
		return ""
	}
	on := "this PR"
	if c.PR.Head != "" {
		on = shortSHA(c.PR.Head)
	}
	return "CI has not passed on " + on + " yet: " + WaitsForCI
}

// SameHead reports whether head, the full SHA or a prefix of at least 7
// characters that the owner saw, names the commit sha.
func SameHead(sha, head string) bool {
	sha, head = strings.ToLower(strings.TrimSpace(sha)), strings.ToLower(strings.TrimSpace(head))
	return sha != "" && len(head) >= 7 && strings.HasPrefix(sha, head)
}

// headMoved is why a merge bound to args.head cannot run, from what Fyr last
// read of args.pr: HeadMoved when Fyr reads another head, or "".
// GitHub has the last word; the runner reads the head again.
func headMoved(t *Thread, args map[string]any) string {
	url, _ := args["pr"].(string)
	head, _ := args["head"].(string)
	if c := changeByPR(t, url); c != nil && c.PR != nil && c.PR.Head != "" && head != "" && !SameHead(c.PR.Head, head) {
		return HeadMoved
	}
	return ""
}

// fixHead sets args.head of an agent's merge request to the head Fyr reads
// now, when the agent gave none: the owner approves that commit.
func fixHead(t *Thread, args map[string]any) {
	if h, _ := args["head"].(string); h != "" {
		return
	}
	url, _ := args["pr"].(string)
	if c := changeByPR(t, url); c != nil && c.PR != nil && c.PR.Head != "" {
		args["head"] = c.PR.Head
	}
}

// needHead is the head check of a merge's args.
func needHead(a map[string]any) error {
	h, _ := a["head"].(string)
	if len(strings.TrimSpace(h)) < 7 {
		return fmt.Errorf("args.head must be the PR's head commit the owner saw (Fyr has not read it yet: try again after the next poll)")
	}
	return nil
}

// ScopeBlock is why Fyr's own merge of p cannot work, or "": GitHub
// refuses a merge of a PR that edits.github/workflows/ by a login without
// the workflow scope. The merge ask still reaches the
// owner, whose decision it is; the card links the PR on GitHub instead of
// a Merge button, and every way to Fyr's merge (the press, the yes,
// auto-merge) is refused with this reason. Fyr never widens its token.
func ScopeBlock(p *PR) string {
	if p == nil || p.MissingScope == "" {
		return ""
	}
	return fmt.Sprintf("Fyr's gh login lacks the %s scope, which GitHub needs to merge a PR that edits .github/workflows/: merge it on GitHub", p.MissingScope)
}
