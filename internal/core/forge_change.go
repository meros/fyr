package core

// The forge's part of a change (decision 0053): how a pull request GitHub
// reports becomes a change's phase and conditions, how a change is found
// by its PR, and what Fyr tells the agent it reads from GitHub.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// changeByPRRef is the change whose PR a reference names: a PR
// URL, owner/repo#N, or #N when one change of the thread has PR number N.
func changeByPRRef(t *Thread, ref string) *Change {
	ref = strings.TrimSpace(ref)
	repo, n := parsePRURL(ref)
	if m := repoNumRe.FindStringSubmatch(ref); m != nil {
		repo, n = m[1], atoi(m[2])
	}
	if repo != "" && n > 0 {
		for i := range t.Changes {
			if p := t.Changes[i].PR; p != nil && p.Number == n && strings.EqualFold(p.Repo, repo) {
				return &t.Changes[i]
			}
		}
		return nil
	}
	m := numRe.FindStringSubmatch(ref)
	if m == nil {
		return nil
	}
	n = atoi(m[1])
	var found *Change
	for i := range t.Changes {
		if p := t.Changes[i].PR; p != nil && p.Number == n {
			if found != nil {
				return nil // not unique in the thread
			}
			found = &t.Changes[i]
		}
	}
	return found
}

// StillOpenText is the reply to the agent's abandoned on a PR GitHub shows
// open: the card leaves, the PR stays.
const StillOpenText = "Still open on GitHub. Close it with gh pr close if it is dead."

// observedNote is what Fyr reads of a change's phase, for an agent that
// sent another one: "Fyr reads #13219 from GitHub: merged 10:42."
func observedNote(c *Change) string {
	if p := c.PR; p != nil {
		state := strings.ToLower(string(p.State))
		if p.Merged() && p.MergedAt != nil {
			state += " " + p.MergedAt.Local().Format("15:04")
		}
		if state == "" {
			state = string(c.Phase)
		}
		return fmt.Sprintf("Fyr reads #%d from GitHub: %s.", p.Number, state)
	}
	return fmt.Sprintf("Fyr reads %q from git: %s.", c.Title, c.Phase)
}

// observedCondNote is what Fyr reads of an observed condition.
func observedCondNote(c *Change, k *Condition) string {
	what := string(k.Status)
	if k.Reason != "" {
		what += " (" + k.Reason + ")"
	}
	if p := c.PR; p != nil {
		return fmt.Sprintf("Fyr reads %s of #%d from GitHub: %s.", k.Type, p.Number, what)
	}
	return fmt.Sprintf("Fyr reads %s of %q from git: %s.", k.Type, c.Title, what)
}

// ChangePRObserved writes a PR snapshot into the thread's code change for
// that PR (#32): found by the PR URL, else by its head branch, else
// made. Open is review, merged landed, closed abandoned, and missing
// abandoned with MissingPRLabel. A change the owner ended stays. It moves ActivityAt
// when the PR starts to block, merges or closes, so polling alone never marks
// a thread done.
func ChangePRObserved(t *Thread, p PR, now time.Time) *Change {
	if p.URL == "" {
		return nil
	}
	if p.Repo == "" || p.Number == 0 {
		p.Repo, p.Number = parsePRURL(p.URL)
	}
	c := onePRChange(t, p.URL, now) // two changes that hold the PR fold into one
	if p.State == PRMissing && c == nil {
		return nil // no change is made for a PR that does not exist
	}
	if c != nil && madeForPR(c) && p.Branch != "" {
		// the PR of gh pr create came without a branch; now that
		// its head is read, it joins the open change on that branch.
		if x := changeOnPRBranch(t, p.Branch, p.Repo, c.ID); x != nil {
			c = joinInto(t, x.ID, c.ID, now)
		}
	}
	if c != nil && CanWrite(FieldChangePhase, ByObserved, c.PhaseBy, "") != nil {
		return c // the owner ended it; a fact does not move it again
	}
	if c != nil && c.Phase == PhaseAbandoned && c.PhaseBy == ByAgent && p.Open() {
		return c // the agent abandoned it; the PR still open does not bring it back
	}
	if c == nil && p.Branch != "" {
		c = changeOnPRBranch(t, p.Branch, p.Repo, "")
	}
	if c == nil {
		title := p.Title
		if title == "" {
			title = fmt.Sprintf("%s#%d", p.Repo, p.Number)
		}
		c, _, _ = OpenChange(t, ChangeOpen{Key: PRKey(p.Repo, p.Number), Kind: KindCode, Title: title, Branch: p.Branch}, ByObserved, now)
		if c == nil {
			return nil
		}
	}
	oldState, oldBlocking := PRState(""), c.Blocking()
	if c.PR != nil {
		oldState = c.PR.State
	}
	defer func() {
		if b := c.Blocking(); (oldState != p.State || oldBlocking != b) && (b != "" || !p.Open()) {
			t.ActivityAt = now
		}
	}()
	headChanged := c.PR != nil && c.PR.Head != "" && p.Head != "" && !samePRHead(c.PR.Head, p.Head)
	if headChanged {
		// a refused merge was about the old head; so were its checks and its review, read again below.
		dropConditions(c, CondMerge, CondTrain) // a push leaves the train
		dropObserved(c, CondChecks, CondReview)
		if c.BranchUpdate != nil && c.BranchUpdate.From == "" {
			if c.BranchUpdate.Head == "" || !samePRHead(p.Head, c.BranchUpdate.Head) {
				c.BranchUpdate = nil // an outside push resets the branch-update counter
			} else {
				c.BranchUpdate.After = 0
			}
		}
	}
	snap := p
	snap.Annotations = nil
	snap.Closes = nil // they live on the thread
	if snap.UnresolvedThreads < 0 && c.PR != nil {
		// a read that could not see the threads
		// (gh pr view) keeps the count the last read saw; threads outlive a push.
		snap.UnresolvedThreads = c.PR.UnresolvedThreads
	}
	if snap.MergeUnknown && c.PR != nil && !headChanged {
		// GitHub is recomputing mergeable on the same head;
		// the last known answer stays, so UNKNOWN between two CONFLICTING reads
		// is no "resolved" and no "resolved → conflicting". a new head does not inherit the old head's conflict while UNKNOWN.
		snap.Conflict = c.PR.Conflict
	}
	if p.State == PRMissing && c.PR != nil {
		// GitHub said nothing about it; what it said before stays.
		snap.Title, snap.Branch, snap.Head = c.PR.Title, c.PR.Branch, c.PR.Head
	}
	c.PR = &snap
	if p.Title != "" && (c.Title == "" || c.Title == c.Key || c.Title == c.Branch) {
		c.Title = p.Title
	}
	if c.Branch == "" {
		c.Branch = p.Branch
	}
	addEvidence(c, Evidence{Kind: "pr", URL: p.URL, Title: fmt.Sprintf("#%d", p.Number)})
	if p.Repo != "" {
		c.Targets = union(c.Targets, []string{"repo:" + prTargetRepo(p.Repo)})
	}
	linkRef(t, c)
	phase := PhaseReview
	switch p.State {
	case PRMerged:
		phase = PhaseLanded
	case PRClosed:
		phase = PhaseAbandoned
	case PRMissing:
		phase = PhaseAbandoned
		c.Label = MissingPRLabel
	}
	// A merged change that something reported live stays live.
	if !(phase == PhaseLanded && c.Phase == PhaseLive) {
		setPhase(t, c, phase, ByObserved, now)
	}
	if !p.Open() {
		// A train's word is about an open PR's place in it:
		// a merged, closed or missing PR no longer shows "train failed".
		dropObserved(c, CondTrain)
		c.BranchUpdate = nil
	}
	armBuiltins(t, c, now)
	if oldState != PRMerged {
		// a merged PR is read again while its checks settle; a
		// watch a repo without deployments ended is not armed again.
		watchMerge(t, c, p, now)
	}
	if p.Open() && p.Checks == ChecksFail {
		c.Annotations = p.Annotations
	} else {
		c.Annotations = nil
	}
	if !p.Open() {
		// Checks, review and conflict describe the PR before it merged or
		// closed; they no longer need anyone (decision 0018).
		dropConditions(c, CondChecks, CondReview, CondConflict, CondMerge)
		c.UpdatedAt = now
		return c
	}
	switch p.Checks {
	case ChecksPass:
		setCondition(c, CondChecks, CondOK, "", ByObserved, now)
	case ChecksFail:
		setCondition(c, CondChecks, CondFail, "CI failed", ByObserved, now)
	case ChecksPending:
		setCondition(c, CondChecks, CondPending, "", ByObserved, now)
	default:
		// no checks on this head (none yet, or a repo
		// without CI); what the last head's checks said no longer holds.
		dropObserved(c, CondChecks)
	}
	// unresolved review threads fail the review
	// too, whoever left them and whatever the review decision (a bot's
	// COMMENTED review leaves it empty); a requested change names itself first.
	switch {
	case p.Review == "CHANGES_REQUESTED":
		setCondition(c, CondReview, CondFail, "Changes requested", ByObserved, now)
	case snap.UnresolvedThreads > 0:
		setCondition(c, CondReview, CondFail, ThreadsReason(snap.UnresolvedThreads), ByObserved, now)
	case p.Review == "APPROVED":
		setCondition(c, CondReview, CondOK, "", ByObserved, now)
	case p.Review == "REVIEW_REQUIRED":
		setCondition(c, CondReview, CondPending, "", ByObserved, now)
	default:
		// no decision (dismissed, or none required).
		dropObserved(c, CondReview)
	}
	switch {
	case p.MergeUnknown:
		// not known; on the same head the condition stays
		// as it was. on a new head, a prior observed
		// conflict is pending until GitHub answers, so Blocking clears without
		// a premature notice and a later MERGEABLE/CONFLICTING transitions cleanly.
		if headChanged {
			if k := condition(c, CondConflict); k != nil && k.Source == ByObserved && k.Status == CondFail {
				setCondition(c, CondConflict, CondPending, "", ByObserved, now)
			}
		}
	case p.Conflict:
		setCondition(c, CondConflict, CondFail, "Merge conflict", ByObserved, now)
	case condition(c, CondConflict) != nil:
		setCondition(c, CondConflict, CondOK, "", ByObserved, now)
	}
	c.UpdatedAt = now
	return c
}

// samePRHead reports whether two PR head SHAs name the same commit: equal
// (including short test SHAs) or one a prefix of at least 7 characters of the other.
func samePRHead(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) || SameHead(a, b) || SameHead(b, a)
}

// changeOnPRBranch is the change a PR found by its head branch attaches to: a change of any kind on that branch in the PR's
// repo that is open and has no PR, other than skip, the one that
// follows a host record first.
func changeOnPRBranch(t *Thread, branch, repo, skip string) *Change {
	var first *Change
	for i := range t.Changes {
		x := &t.Changes[i]
		if x.ID == skip || x.Branch != branch || x.Phase.Ended() || x.IsDone() || x.PRURL() != "" || !sameRepo(x.Targets, repoTargets(prTargetRepo(repo))) {
			continue
		}
		if x.Observed != "" {
			return x
		}
		if first == nil {
			first = x
		}
	}
	return first
}

// changeByPR is the change whose PR has this URL, or nil.
func changeByPR(t *Thread, url string) *Change {
	if url == "" {
		return nil
	}
	for i := range t.Changes {
		if OnPR(&t.Changes[i], url) {
			return &t.Changes[i]
		}
	}
	return nil
}

// OnPR reports that c's PR is the one url names, in any case and with any
// tail (/files, #x): an agent may name it either way (V0.merged-card-goes).
func OnPR(c *Change, url string) bool {
	u := c.PRURL()
	return u != "" && (u == url || samePR(u, url))
}

// PRURL is the URL of the change's PR, or "".
func (c *Change) PRURL() string {
	if c.PR == nil {
		return ""
	}
	return c.PR.URL
}

var prURLRe = regexp.MustCompile(`github\.com/([^/\s]+/[^/\s]+)/pull/(\d+)`)

// parsePRURL reads owner/repo and the number from a GitHub PR URL.
func parsePRURL(url string) (string, int) {
	m := prURLRe.FindStringSubmatch(url)
	if m == nil {
		return "", 0
	}
	n, _ := strconv.Atoi(m[2])
	return m[1], n
}

// settleAfterMerge is how long after the merge a PR whose snapshot is not
// final is still read.
const settleAfterMerge = 24 * time.Hour

// PRURLs are the PR URLs to poll: the thread's changes in flight that are
// not done, a landed or live change whose PR snapshot is not final,
// within settleAfterMerge of the merge, and a merged stacked PR
// until its merge commit is in the default branch.
func PRURLs(t *Thread, now time.Time) []string {
	var out []string
	for i := range t.Changes {
		c := &t.Changes[i]
		if u := c.PRURL(); u != "" && ((c.Phase.InFlight() && !c.IsDone()) || settling(c, now) || stackedOpen(c)) {
			out = append(out, u)
		}
	}
	return out
}

// settling reports a landed or live change whose PR GitHub has not yet
// shown merged or closed, or whose checks are pending or not read yet,
// within settleAfterMerge of the merge (mergedAt, else when it landed).
func settling(c *Change, now time.Time) bool {
	if c.PR == nil || !c.Phase.Reached(PhaseLanded) || c.Phase.Ended() {
		return false
	}
	at := c.PR.MergedAt
	if at == nil {
		at = c.LandedAt
	}
	if at == nil || now.Sub(*at) >= settleAfterMerge {
		return false
	}
	final := c.PR.Merged() || c.PR.Closed()
	return !final || c.PR.Checks == ChecksPending || c.PR.Checks == ChecksNone
}

// DropEndedTrain drops the train condition Fyr read from a change that is
// not in flight: a train's word is about an open PR's
// place in it. It is run by store migrations 3 and 4. It reports whether c changed.
func DropEndedTrain(c *Change) bool {
	if c.Phase.InFlight() {
		return false
	}
	n := len(c.Conditions)
	dropObserved(c, CondTrain)
	return len(c.Conditions) != n
}

// firstPRURL is the first canonical PR URL in evs, or "".
func firstPRURL(evs []Evidence) string {
	for _, ev := range evs {
		if ev.Kind == "pr" && ev.URL != "" {
			if u, ok := CanonicalPR(ev.URL); ok {
				return u
			}
			return ev.URL
		}
	}
	return ""
}

// forgeOpen reports a change whose PR GitHub shows open.
func (c *Change) forgeOpen() bool { return c.PR.Open() }

// forgeEvidence gives a change without a PR one from its first "pr"
// evidence, open until GitHub reports otherwise (#32).
func forgeEvidence(c *Change, ev Evidence) {
	if ev.Kind == "pr" && c.PR == nil && ev.URL != "" {
		repo, n := parsePRURL(ev.URL)
		c.PR = &PR{URL: ev.URL, Repo: repo, Number: n, State: PROpen, Checks: ChecksPending}
	}
}

// MergedPRCovers reports a merged PR that ends rec: the PR's head is rec's
// newest revision, or either is unknown.
func MergedPRCovers(p *PR, rec *Change) bool {
	if !p.Merged() {
		return false
	}
	head := RecordHead(rec)
	if p.Head == "" || head == "" {
		return true
	}
	return sameCommit(p.Head, head)
}
