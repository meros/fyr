package core

// The forge's record (decision 0053): a pull request as GitHub reported it,
// its states and checks, and how a thread finds the change that holds it.
// A change carries it as data (Change.PR); only the forge files read it.

import (
	"slices"
	"strings"
	"time"
)

// PR is a pull request snapshot as GitHub reported it. It lives on its code
// change (Change.PR, #32).
type PR struct {
	URL      string  `json:"url"`
	Repo     string  `json:"repo"`
	Number   int     `json:"number"`
	Title    string  `json:"title,omitempty"`
	State    PRState `json:"state"`
	Checks   Checks  `json:"checks"`
	Review   string  `json:"review,omitempty"`
	Conflict bool    `json:"conflict,omitempty"`
	// V0.mergeable-unknown: GitHub had not computed mergeable yet (UNKNOWN,
	// while it recomputes after a push to the head or the base); Conflict
	// then says nothing, and the change keeps what the last known read said.
	MergeUnknown bool       `json:"mergeUnknown,omitempty"`
	Branch       string     `json:"branch,omitempty"` // the head branch (V0.59)
	CheckedAt    *time.Time `json:"checkedAt,omitempty"`
	// V0.66: the head and merge commits, and the failed checks' annotations
	// (carried to the change, not stored on the PR).
	Head        string       `json:"head,omitempty"`
	MergeSHA    string       `json:"mergeSha,omitempty"`
	MergedAt    *time.Time   `json:"mergedAt,omitempty"`
	Annotations []Annotation `json:"-"`
	// V0.97: what the Ready rule reads. MergeState is GitHub's
	// mergeStateStatus (CLEAN, HAS_HOOKS, BLOCKED, BEHIND, ...).
	Draft      bool   `json:"draft,omitempty"`
	MergeState string `json:"mergeState,omitempty"`
	AutoMerge  bool   `json:"autoMerge,omitempty"`
	// V0.98 (1): the base branch; Stacked when it is not the repo's
	// default branch, and InDefault, read after the merge, whether the
	// merge commit is in the default branch (nil: not known).
	Base      string `json:"base,omitempty"`
	Stacked   bool   `json:"stacked,omitempty"`
	InDefault *bool  `json:"inDefault,omitempty"`
	// V0.stacked-merge-ask: the number of another open PR Fyr tracks in the
	// same repo whose head branch is this PR's base (0: none). The host sets
	// it from its threads when the poller reports the PR.
	BaseOpen int `json:"baseOpen,omitempty"`
	// V0.136: how many of the head's checks finished, of how many GitHub
	// lists, and the names of the failed ones (the poller's read).
	ChecksDone   int      `json:"checksDone,omitempty"`
	ChecksTotal  int      `json:"checksTotal,omitempty"`
	FailedChecks []string `json:"failedChecks,omitempty"`
	// V0.136: when GitHub reads the PR as BLOCKED with its checks green,
	// the rule types active on its base (GitHub's rules API: pull_request,
	// required_signatures, ...), the required checks that did not report on
	// the head, and whether the base has classic branch protection.
	Rules         []string `json:"rules,omitempty"`
	MissingChecks []string `json:"missingChecks,omitempty"`
	Protected     bool     `json:"protected,omitempty"`
	// V0.review-threads: what the base's pull_request rules ask of the PR
	// (the most approvals any of them requires, and whether one requires
	// its review threads resolved), and how many of its review threads are
	// unresolved (read in the poll's batched query; -1: not read).
	Approvals         int  `json:"approvals,omitempty"`
	ThreadResolution  bool `json:"threadResolution,omitempty"`
	UnresolvedThreads int  `json:"unresolvedThreads,omitempty"`
	// V0.sensitive-pr: the PR has the GitHub label "sensitive".
	Sensitive bool `json:"sensitive,omitempty"`
	// V0.workflow-scope: the OAuth scope GitHub needs to merge this PR that
	// Fyr's gh login lacks ("workflow": the PR edits .github/workflows/),
	// or "". The poller reads the login's scopes once and the PR's files
	// only when a scope is missing.
	MissingScope string `json:"missingScope,omitempty"`
	// Closes are the issues GitHub says the PR closes, as the poll's
	// batched read saw them (V0.thread-issues). They move to the thread's
	// Issues and are not stored on the PR.
	Closes []Issue `json:"-"`
	// V0.fresh-ci: the default branch's tip and its commit time, as the
	// poll's batched read saw them (only on a PR whose base is that
	// branch); MainUnread when the read could not see main (gh pr view).
	// CIBase is the main a merge train's green local/test names, CIAt when
	// the oldest green pull_request run on the head was created (its merge
	// ref is main at that moment), and MergeParent the merge commit's first
	// parent: main just before this PR landed.
	Main        string     `json:"main,omitempty"`
	MainAt      *time.Time `json:"mainAt,omitempty"`
	MainUnread  bool       `json:"mainUnread,omitempty"`
	CIBase      string     `json:"ciBase,omitempty"`
	CIAt        *time.Time `json:"ciAt,omitempty"`
	MergeParent string     `json:"mergeParent,omitempty"`
}

// PRState is a pull request's state as GitHub names it (OPEN, MERGED,
// CLOSED), or PRMissing, which only Fyr sets (V0.pr-state-type).
type PRState string

// The states a PR can have. PRMissing is the state Fyr observes when GitHub
// answers that the PR or its repository does not exist (V0.72): the change
// ends as abandoned with MissingPRLabel, and nothing polls the URL again.
const (
	PROpen    PRState = "OPEN"
	PRMerged  PRState = "MERGED"
	PRClosed  PRState = "CLOSED"
	PRMissing PRState = "MISSING"
)

// MissingPRLabel is the label of a change whose PR is PRMissing.
const MissingPRLabel = "the PR does not exist on GitHub"

// Open reports whether the PR is open; false for a nil PR.
func (p *PR) Open() bool { return p != nil && p.State == PROpen }

// Merged reports whether the PR is merged; false for a nil PR.
func (p *PR) Merged() bool { return p != nil && p.State == PRMerged }

// Closed reports whether the PR was closed without a merge; false for a nil PR.
func (p *PR) Closed() bool { return p != nil && p.State == PRClosed }

// Main is the thread's main code change, the one with the PR the PR tab
// shows (#32), or nil.
func (t *Thread) Main() *Change {
	c := FindChange(t, t.MainChange)
	if c == nil || c.PR == nil || c.Dismissed {
		return nil
	}
	return c
}

// MainPR is the main change's PR snapshot, or nil.
func (t *Thread) MainPR() *PR {
	if c := t.Main(); c != nil {
		return c.PR
	}
	return nil
}

// PRChange resolves ref (a PR URL, owner/repo#N, #N, or change id/key) to a
// change of t that holds a PR. When ref is empty, it returns the main change
// or, if none is set, the newest non-dismissed PR change (open ones first).
func (t *Thread) PRChange(ref string) *Change {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		if c := t.Main(); c != nil {
			return c
		}
		return t.nextPRChange("")
	}
	if u, ok := CanonicalPR(ref); ok {
		ref = u
	}
	if c := FindChange(t, ref); c != nil && c.PR != nil {
		return c
	}
	return nil
}

// nextPRChange is the newest non-dismissed PR change on t other than skipID,
// preferring an open, in-flight PR over a merged or closed one.
func (t *Thread) nextPRChange(skipID string) *Change {
	var fallback *Change
	for i := len(t.Changes) - 1; i >= 0; i-- {
		c := &t.Changes[i]
		if c.ID == skipID || c.PR == nil || c.Dismissed {
			continue
		}
		if c.OpenPR() {
			return c
		}
		if fallback == nil {
			fallback = c
		}
	}
	return fallback
}

// Checks is the rollup of a PR's checks.
type Checks string

const (
	ChecksPass    Checks = "pass"
	ChecksFail    Checks = "fail"
	ChecksPending Checks = "pending"
	ChecksNone    Checks = "none"
)

func clonePR(p *PR) *PR {
	if p == nil {
		return nil
	}
	c := *p
	c.CheckedAt = cloneTimePtr(p.CheckedAt)
	c.MergedAt = cloneTimePtr(p.MergedAt)
	c.Annotations = nil // json:"-", not stored on PR
	c.InDefault = clonePtr(p.InDefault)
	c.FailedChecks = slices.Clone(p.FailedChecks)
	c.Rules = slices.Clone(p.Rules)
	c.MissingChecks = slices.Clone(p.MissingChecks)
	c.Closes = nil // json:"-", not stored on PR
	c.MainAt = cloneTimePtr(p.MainAt)
	c.CIAt = cloneTimePtr(p.CIAt)
	return &c
}

// cloneForge deep-copies the change's PR (Clone).
func cloneForge(ch *Change) { ch.PR = clonePR(ch.PR) }
