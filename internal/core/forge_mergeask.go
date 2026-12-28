package core

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// A merge ask waits for green CI: Fyr asks the owner to merge only
// when the merge can run now. An agent's merge ask on a head whose checks
// are pending is held (Thread.HeldAsks): no card, no Needs you, no push;
// the change shows "Waiting for CI". When the poller reads the head green,
// the ask opens as a Decision (and auto-merges where the repo's setting is
// on). When CI fails, the PR conflicts, a review is required, or
// the head moves, the ask closes and the agent hears why. The gate reads
// only the PR snapshot the poller keeps; it adds no GitHub reads.

// The gate's answers.
type askGate int

const (
	gateOpen askGate = iota
	gateWait
	gateClose
)

// CauseWaiting is a change whose merge ask waits for CI: shown
// muted on its card, never in Needs you.
const CauseWaiting = "waiting"

// mergeGateNoticePrefix begins every merge-gate close notice.
const mergeGateNoticePrefix = "Fyr did not ask the owner to merge "

// MissingChecksGrace is how long a merge ask blocked only by required checks
// that have not reported yet waits before closing.
// A fast status check can pass before slower required workflows queue; the
// grace is measured by the PR read's CheckedAt from the ask's CreatedAt so a
// stale snapshot from within the grace window never closes the ask prematurely.
const MissingChecksGrace = 3 * time.Minute

// isMergeAsk reports whether d is an agent's merge ask.
func isMergeAsk(d Decision) bool {
	return d.Kind == DecisionEffect && d.Effect != nil && d.Effect.Action == FyrMerge
}

// mergeGate is what the merge ask d may do now, why, and the agent's
// next step for a close: open when the merge can run (checks pass, or the
// repo has no CI, and GitHub can merge); wait while CI has not passed on
// the asked head, GitHub has not computed the merge state, or required
// checks have not reported yet within MissingChecksGrace; close when CI failed, the head moved, its base
// is another open PR's head, or GitHub will not
// merge it (a conflict, a review, the branch rules). A merge state Fyr
// never read ("") does not hold the ask unless MissingChecks is non-empty:
// the runner reads GitHub again before it merges.
func mergeGate(t *Thread, d Decision) (askGate, string, string) {
	req := d.Effect
	url, _ := req.Args["pr"].(string)
	head, _ := req.Args["head"].(string)
	c := changeByPR(t, url)
	if c == nil || c.PR == nil || c.PR.Head == "" {
		return gateWait, "Fyr has not read the PR yet", ""
	}
	p := c.PR
	base := baseName(p)
	switch {
	case !p.Open():
		return gateClose, "the PR is not open", "nothing; it is not open any more"
	case head != "" && !SameHead(p.Head, head):
		if c.UpdatingBranch(head) {
			return gateWait, "Updating branch with " + base, ""
		}
		return gateClose, fmt.Sprintf("the head moved to %s", shortSHA(p.Head)), "ask again for the new head; Fyr shows it when CI is green on it"
	}
	if k := condition(c, CondAfter); k != nil && k.Status == CondFail {
		why := k.Reason
		if why == "" {
			why = "Upstream dependency did not land"
		}
		return gateClose, why, "upstream did not land; update or remove the dependency"
	}
	switch {
	case p.BaseOpen > 0:
		// merged now, it would land in its parent's
		// branch, not the default one; auto-merge never approves it.
		return gateClose, fmt.Sprintf("its base %s is still open as #%d", base, p.BaseOpen),
			fmt.Sprintf("ask to merge #%d first; when it lands, GitHub retargets this PR to the default branch (or gh pr edit --base <default branch>)", p.BaseOpen)
	case p.Draft || p.MergeState == "DRAFT":
		return gateClose, "the PR is a draft", "mark it ready with gh pr ready"
	case p.Conflict || p.MergeState == "DIRTY":
		return gateClose, "it conflicts with " + base, "rebase on " + base + ", resolve the conflicts and push"
	case p.Review == "CHANGES_REQUESTED":
		return gateClose, "a review asks for changes", "address the review comments and push"
	case p.Checks == ChecksFail:
		return gateClose, fmt.Sprintf("CI failed on %s: %s", shortSHA(p.Head), failedNames(p.FailedChecks)), "fix the failing checks and push"
	case p.Checks == ChecksPending:
		return gateWait, waitingText(p), ""
	}
	switch p.MergeState {
	case "UNKNOWN":
		return gateWait, "Waiting for GitHub to read whether it can merge", ""
	case "BEHIND":
		return gateClose, "it is behind " + base + " and the branch rules require it to be up to date", "rebase on " + base + " and push"
	case "BLOCKED":
		if missingChecksWaiting(p, d.CreatedAt) {
			return gateWait, "Waiting for CI: required checks have not reported yet", ""
		}
		why, next := blockedWhy(p)
		return gateClose, why, next
	}
	if len(p.MissingChecks) > 0 {
		// never open while MissingChecks is non-empty.
		if missingChecksWaiting(p, d.CreatedAt) {
			return gateWait, "Waiting for CI: required checks have not reported yet", ""
		}
		why, next := blockedWhy(p)
		return gateClose, why, next
	}
	if k := condition(c, CondAfter); k != nil && k.Status == CondPending {
		why := k.Reason
		if why == "" {
			why = "Waiting for upstream dependency"
		}
		return gateWait, why, ""
	}
	return gateOpen, "", ""
}

// missingChecksOnly reports whether a PR is blocked only by required checks
// that have not reported yet (no missing review/approval and no required
// unresolved review threads).
func missingChecksOnly(p *PR) bool {
	if len(p.MissingChecks) == 0 {
		return false
	}
	if p.Review == "REVIEW_REQUIRED" || (p.Approvals > 0 && p.Review != "APPROVED") {
		return false
	}
	if p.ThreadResolution && p.UnresolvedThreads > 0 {
		return false
	}
	return true
}

// missingChecksWaiting reports whether p is within MissingChecksGrace of
// heldAt, measured by the PR read's CheckedAt.
func missingChecksWaiting(p *PR, heldAt time.Time) bool {
	if !missingChecksOnly(p) || heldAt.IsZero() || p.CheckedAt == nil {
		return false
	}
	return p.CheckedAt.Before(heldAt.Add(MissingChecksGrace))
}

func baseName(p *PR) string {
	if p.Base == "" {
		return "the base branch"
	}
	return p.Base
}

// approveNext is the agent's next step when an approval is missing. GitHub
// does not let a PR's author approve their own PR, so when the owner opened
// it, someone else must.
const approveNext = "request a review from someone who can approve (gh pr edit --add-reviewer <login>); the PR's author cannot approve their own PR, so if the owner opened it, someone else must approve it, or the owner merges it on GitHub with admin rights"

// threads is "1 review thread is" or "n review threads are".
func threads(n int) string {
	if n == 1 {
		return "1 review thread is"
	}
	return fmt.Sprintf("%d review threads are", n)
}

// blockedWhy names what blocks a PR GitHub reads as BLOCKED while its
// checks are green, from the review decision and the base's rules the
// poller read, with the agent's next step. The first rule that applies
// wins; Merge as admin is the owner's, on GitHub. A pull_request rule asks
// for a review only when it requires approvals: GitHub's
// empty review decision means none is required, and the block is then
// often an unresolved review thread.
func blockedWhy(p *PR) (string, string) {
	base := baseName(p)
	has := func(r string) bool { return slices.Contains(p.Rules, r) }
	switch {
	case p.Review == "REVIEW_REQUIRED" || (p.Approvals > 0 && p.Review != "APPROVED"):
		return "a review is required by the rules of " + base, approveNext
	case p.ThreadResolution && p.UnresolvedThreads > 0:
		return fmt.Sprintf("%s unresolved and the rules of %s require every review thread resolved", threads(p.UnresolvedThreads), base),
			"answer each unresolved review thread (fix the code or reply) and resolve it (gh pr view --web, or the resolveReviewThread mutation)"
	case len(p.MissingChecks) > 0:
		return "a required check has not reported on " + shortSHA(p.Head) + ": " + failedNames(p.MissingChecks), "make the required checks run on this head (push again, or check that the workflow runs for this branch)"
	case has("required_signatures"):
		return "the rules of " + base + " require signed commits", "sign the commits (git rebase --exec 'git commit --amend --no-edit -S' " + base + ") and push"
	case has("required_linear_history"):
		return "the rules of " + base + " require a linear history", "rebase on " + base + " instead of merging it in, and push"
	case has("required_deployments"):
		return "the rules of " + base + " require a successful deployment first", "deploy to the required environment, or ask the owner"
	case has("merge_queue"):
		return base + " merges through a merge queue", "ask the owner to add the PR to the merge queue on GitHub"
	case p.ThreadResolution && p.UnresolvedThreads < 0:
		return "the rules of " + base + " block it; they require every review thread resolved", "resolve any unresolved review threads; if none are left, ask the owner to check the rules"
	case len(p.Rules) > 0:
		return "the rules of " + base + " block it (" + strings.Join(p.Rules, ", ") + ")", "ask the owner to check the rules, or to merge it on GitHub with admin rights"
	case p.Protected:
		return "the branch protection of " + base + " blocks it", "ask the owner to check the branch protection, or to merge it on GitHub with admin rights"
	}
	return "GitHub's branch rules block it", "ask the owner to check the branch rules, or to merge it on GitHub with admin rights"
}

// refusedNext is the agent's next step after GitHub refused a merge Fyr
// ran, from GitHub's words and the PR Fyr read last (nil: not tracked).
func refusedNext(p *PR, text string) string {
	l := strings.ToLower(text)
	switch {
	case strings.Contains(l, strings.ToLower(GitHubFailed)):
		return "nothing in the PR to fix: check GitHub's status, wait a few minutes, and ask again"
	case strings.Contains(l, "without `workflow` scope") || strings.Contains(l, "lacks the workflow scope"):
		return "nothing in the PR to fix and nothing to ask again: Fyr's gh login lacks the workflow scope, which GitHub needs to merge a PR that edits .github/workflows/; the owner merges it on GitHub"
	case strings.Contains(l, strings.ToLower(HeadMoved)) || strings.Contains(l, "head branch was modified"):
		return "ask again for the new head; Fyr shows it when CI is green on it"
	case strings.Contains(l, "conversation") || strings.Contains(l, "review thread"):
		return "answer each unresolved review thread (fix the code or reply), resolve it, and ask again"
	case strings.Contains(l, "approv") || strings.Contains(l, "review is required") || strings.Contains(l, "review required"):
		return approveNext
	case strings.Contains(l, "sign"):
		return "sign the commits and push"
	case strings.Contains(l, "status check") || strings.Contains(l, "ci has not passed") || strings.Contains(l, "no check has reported"):
		return "wait for the required checks to pass on this head, then ask again"
	case strings.Contains(l, "merge queue"):
		return "ask the owner to add the PR to the merge queue on GitHub"
	case strings.Contains(l, "merge conflict") || strings.Contains(l, "conflicts") || strings.Contains(l, "not mergeable"):
		return "rebase on " + baseName(p) + ", resolve the conflicts and push"
	case strings.Contains(l, "policy") || strings.Contains(l, "protect") || strings.Contains(l, "rule"):
		if p != nil && (len(p.Rules) > 0 || p.Protected || p.Review != "") {
			_, next := blockedWhy(p)
			return next
		}
		return "ask the owner to check the branch rules, or to merge it on GitHub with admin rights"
	}
	return "read GitHub's error, fix the cause, and ask again"
}

// mergeRefused records a merge Fyr ran that failed, refused by
// GitHub or by Fyr's last read: a mergeable condition on the PR's change
// with those words, so the card shows it
// and Stopped on a failure applies, and one message to the agent with the
// next step. A push or the merge clears the condition.
func mergeRefused(t *Thread, url, text string, now time.Time) []Event {
	c := changeByPR(t, url)
	first := strings.TrimSpace(text)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = strings.TrimSpace(first[:i])
	}
	first = strings.TrimPrefix(first, "not merged: ")
	if first == "" {
		first = "the merge failed"
	}
	var p *PR
	id := ""
	if c != nil {
		p, id = c.PR, c.ID
		// A PR already observed merged or closed holds no PR conditions
		// (decision 0018); the result arrived after the observation.
		if p == nil || p.Open() {
			setCondition(c, CondMerge, CondFail, "Merge refused: "+first, ByObserved, now)
			c.UpdatedAt = now
		}
	}
	return []Event{{"merge.refused", map[string]any{"pr": url, "change": id, "reason": first, "next": refusedNext(p, text)}}}
}

// mergeHeldAgain puts a merge ask back to held when the runner refused its
// merge only because CI has not passed on the asked head yet: the poller read the head green and opened the ask,
// and the runner's own read, newer, found a check pending. The change takes
// that read (its checks pending until the poller reads them again), so the
// card waits for CI as for any held ask and opens again on
// green; no Merge refused, no word to the agent. Any other refusal, a merge
// with no ask (the PR tab's Merge), or a head that moved: nil.
func mergeHeldAgain(t *Thread, ef Effect, x EffectResult, now time.Time) []Event {
	req := ef.AsRun().Request
	if x.OK || req == nil || req.Action != FyrMerge || req.Ask == "" || !ef.Allow || ef.Press != nil ||
		!strings.Contains(x.Text, WaitsForCI) {
		return nil
	}
	url, _ := req.Args["pr"].(string)
	head, _ := req.Args["head"].(string)
	c := changeByPR(t, url)
	if c == nil || c.PR == nil || !c.PR.Open() || head == "" || !SameHead(c.PR.Head, head) {
		return nil
	}
	if c.PR.Checks != ChecksFail {
		p := *c.PR
		p.Checks = ChecksPending
		if p.ChecksTotal > 0 && p.ChecksDone >= p.ChecksTotal {
			p.ChecksDone = p.ChecksTotal - 1 // one is pending, though the poll did not see it
		}
		c.PR = &p
	}
	r := *req
	r.Args = maps.Clone(req.Args)
	delete(r.Args, "auto")
	r.Ask = ""
	d := Decision{ID: req.Ask, Kind: DecisionEffect, Assignee: "owner", Effect: &r, CreatedAt: now}
	t.HeldAsks = append(t.HeldAsks, d)
	c.UpdatedAt = now
	return []Event{{"decision.held", map[string]any{"decision": d, "why": waitingText(c.PR), "refused": strings.TrimPrefix(strings.TrimSpace(x.Text), "not merged: ")}}}
}

// waitingText is the card's line while CI runs.
func waitingText(p *PR) string {
	if p.ChecksTotal == 0 {
		return "Waiting for CI: no check has reported yet"
	}
	return fmt.Sprintf("Waiting for CI: %d of %d checks done", p.ChecksDone, p.ChecksTotal)
}

// failedNames names at most 5 failed checks.
func failedNames(names []string) string {
	switch {
	case len(names) == 0:
		return "a check failed"
	case len(names) > 5:
		return strings.Join(names[:5], ", ") + fmt.Sprintf(" and %d more", len(names)-5)
	}
	return strings.Join(names, ", ")
}

// mergeGateNext formats a merge-gate close's next step without repeating
// "ask again" or telling the agent to ask again when nothing can be done.
func mergeGateNext(next string, show bool) string {
	low := strings.ToLower(next)
	if strings.Contains(low, "ask again") || strings.HasPrefix(low, "nothing") {
		return next
	}
	if show {
		return next + "; then ask again, and Fyr shows the ask when the PR can merge"
	}
	return next + "; then ask again"
}

// dropMergeGateNotices removes any queued merge-gate close notice for d's
// change or PR from t.Feed.Queue: once the agent has
// submitted a new merge ask, an older gate-close notice (such as "the head
// moved") is stale and must not wake the agent when its turn ends.
func dropMergeGateNotices(t *Thread, d Decision) {
	if d.Effect == nil || len(t.Feed.Queue) == 0 {
		return
	}
	args := d.Effect.Args
	changeID := str(args["change"])
	prURL := str(args["pr"])
	exactKey := "result:" + FyrMerge + ":" + target(args)
	prKey := ""
	if prURL != "" {
		prKey = "result:" + FyrMerge + ":" + target(map[string]any{"pr": prURL})
	}
	t.Feed.take(func(n Notice) bool {
		if !strings.HasPrefix(n.Key, "result:"+FyrMerge+":") || !strings.HasPrefix(n.What, mergeGateNoticePrefix) {
			return false
		}
		if cID, ok := strings.CutPrefix(n.About, "change:"); ok {
			if changeID != "" && cID == changeID {
				return true
			}
			if prURL != "" {
				if c := FindChange(t, cID); c != nil && samePR(c.PRURL(), prURL) {
					return true
				}
			}
			return false
		}
		return n.Key == exactKey || (prKey != "" && n.Key == prKey)
	})
}

// openMergeAsk records the agent's merge ask: open when the merge can run
// now, held while CI runs, and refused with the reason when it cannot
// merge at all.
func openMergeAsk(t *Thread, d Decision) (Result, error) {
	switch g, why, next := mergeGate(t, d); g {
	case gateClose:
		return Result{}, fmt.Errorf("Fyr does not ask the owner to merge: %s. Next: %s", why, mergeGateNext(next, false))
	case gateWait:
		dropMergeGateNotices(t, d)
		t.HeldAsks = append(t.HeldAsks, d)
		return Result{Events: []Event{{"decision.held", map[string]any{"decision": d, "why": why}}}}, nil
	}
	dropMergeGateNotices(t, d)
	DecisionOpened(t, d)
	return Result{Events: []Event{{"decision.opened", map[string]any{"decision": d}}}}, nil
}

// gateMergeAsks moves the thread's merge asks by the PR Fyr read last,
// after each reduce: a held ask opens on green and closes on red; an open
// ask closes on red and goes back to held when CI runs again on its head.
// An ask that is void (0024 §5) closes as void.
func gateMergeAsks(t *Thread, now time.Time) []Event {
	var evs []Event
	closed := func(d Decision, why, next string) {
		evs = append(evs, Event{"decision.closed", map[string]any{
			"id": d.ID, "answer": "Not asked: " + why, "gate": true, "reason": why, "next": next,
			"action": d.Effect.Action, "args": d.Effect.Args,
		}})
	}
	var held []Decision
	for _, d := range t.HeldAsks {
		if r := askVoidInfo(t, d); r.why != "" {
			// Decision 0024 §5, a void held ask
			// closes as void (not as a retryable gate close).
			evs = append(evs, voidClosed(d, r))
			continue
		}
		switch g, why, next := mergeGate(t, d); g {
		case gateWait:
			held = append(held, d)
		case gateClose:
			closed(d, why, next)
		default:
			d.CreatedAt = now // asked now: the owner sees it now
			DecisionOpened(t, d)
			evs = append(evs, Event{"decision.opened", map[string]any{"decision": d, "held": true}})
		}
	}
	keep := t.Decisions[:0:0]
	for _, d := range t.Decisions {
		if !isMergeAsk(d) {
			keep = append(keep, d)
			continue
		}
		switch g, why, next := mergeGate(t, d); g {
		case gateWait:
			held = append(held, d)
			evs = append(evs, Event{"decision.held", map[string]any{"decision": d, "why": why}})
		case gateClose:
			closed(d, why, next)
		default:
			keep = append(keep, d)
		}
	}
	if len(keep) != len(t.Decisions) {
		t.Decisions = keep
		if len(t.Decisions) == 0 {
			t.Decisions = nil
		}
	}
	t.HeldAsks = held
	return evs
}

// heldNeed is the waiting line of a change with a held merge ask, or nil.
func heldNeed(t *Thread, c *Change) *Need {
	for _, d := range t.HeldAsks {
		if askFor(t, d) != c.ID {
			continue
		}
		head, _ := d.Effect.Args["head"].(string)
		_, why, _ := mergeGate(t, d)
		if why == "" {
			why = "Waiting for CI"
		}
		return &Need{Cause: CauseWaiting, Ask: d.ID, Action: d.Effect.Action, Head: head, Text: why, Muted: true}
	}
	return nil
}

// heldText is what a change's held merge ask waits for, or "" with none: the
// agent reads it where it reads the change (V0.state-held-ask).
func heldText(t *Thread, c *Change) string {
	if n := heldNeed(t, c); n != nil {
		return n.Text
	}
	return ""
}

// askElsewhere is the other thread's merge ask on the same PR and head as
// req, or nil.
func askElsewhere(others []OtherAsk, req EffectReq) *OtherAsk {
	if req.Action != FyrMerge {
		return nil
	}
	for i := range others {
		o := others[i]
		if samePR(o.PR, req.Args["pr"]) && sameHead(o.Head, req.Args["head"]) {
			return &o
		}
	}
	return nil
}
