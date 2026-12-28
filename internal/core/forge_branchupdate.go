package core

import (
	"errors"
	"fmt"
	"maps"
	"time"
)

// SPEC 8.4: on an auto-merge repo without scripts/merge-queue.sh, Fyr
// refreshes a stale-green PR by merging main into its branch on GitHub
// (serialized, one PR at a time per repo, capped at MaxBranchUpdates) and
// re-binding the open merge ask to the merge commit Fyr itself created so
// CI runs on current main and auto-merge lands it once green.

const (
	// KindBranchUpdate tracks Fyr's automatic branch update of a stale-green PR.
	KindBranchUpdate = "branch.update"

	// MaxBranchUpdates is the most consecutive times Fyr updates a PR branch
	// without an outside push. Past it, Fyr stops and leaves the ask for the owner.
	MaxBranchUpdates = 3

	// BranchUpdateTimeout bounds how long an in-flight GitHub update-branch
	// call holds the merge ask against a concurrent head move (crash recovery).
	BranchUpdateTimeout = 2 * time.Minute

	// BranchUpdateAcceptedTimeout bounds how long an accepted GitHub
	// update-branch call whose response still returned the pre-update head
	// waits for the PR poller to observe the new merge commit before expiring.
	BranchUpdateAcceptedTimeout = 5 * time.Minute
)

// BranchUpdatePhase is the step of an automatic stale-branch update.
type BranchUpdatePhase string

const (
	BranchUpdateQueue    BranchUpdatePhase = "queue"
	BranchUpdateStart    BranchUpdatePhase = "start"
	BranchUpdateAccepted BranchUpdatePhase = "accepted"
	BranchUpdateDone     BranchUpdatePhase = "done"
	BranchUpdateConflict BranchUpdatePhase = "conflict"
	BranchUpdateAbort    BranchUpdatePhase = "abort"
)

// BranchUpdate is Fyr's automatic update of a stale-green PR's branch with
// its base branch on an auto-merge repo without a merge train.
type BranchUpdate struct {
	// From is the head SHA Fyr started updating from; non-empty only while
	// the GitHub update-branch call is in flight or awaiting the new head.
	From string `json:"from,omitempty"`
	// Accepted is true when GitHub accepted updatePullRequestBranch without
	// error yet returned the pre-update headRefOid, so the next observed head
	// on this PR completes the update and re-binds the merge ask.
	Accepted bool `json:"accepted,omitempty"`
	// Head is the merge commit SHA Fyr last created on the PR branch.
	Head string `json:"head,omitempty"`
	// Main is the base branch SHA when the update started, completed, or was queued.
	Main string `json:"main,omitempty"`
	// After is the PR number in the same repo this PR waits behind before
	// updating its branch.
	After int `json:"after,omitempty"`
	// Count is how many consecutive Fyr branch updates ran on this PR without
	// an outside push.
	Count int `json:"count,omitempty"`
	// At is when the current in-flight update started, completed, or was queued.
	At time.Time `json:"at"`
}

// BranchUpdateArgs is the payload of KindBranchUpdate.
type BranchUpdateArgs struct {
	PR      string            `json:"pr"`
	OldHead string            `json:"oldHead"`
	NewHead string            `json:"newHead,omitempty"`
	Main    string            `json:"main,omitempty"`
	After   int               `json:"after,omitempty"`
	Phase   BranchUpdatePhase `json:"phase"`
}

func init() {
	RegisterKind(&InputKind{Name: KindBranchUpdate, From: observed, Untouched: true, Reduce: reduceBranchUpdate})
}

// UpdatingBranch reports whether Fyr currently has an in-flight branch update
// on c's open PR from head (or from any head when head is "").
func (c *Change) UpdatingBranch(head string) bool {
	if c == nil || c.BranchUpdate == nil || c.BranchUpdate.From == "" || !c.OpenPR() {
		return false
	}
	return head == "" || SameHead(c.BranchUpdate.From, head)
}

// BranchUpdateWaiting reports whether c has an in-flight branch update or is
// queued behind another PR in the same repo to update on the current main.
func BranchUpdateWaiting(c *Change) bool {
	if c == nil || c.BranchUpdate == nil || !c.OpenPR() {
		return false
	}
	u := c.BranchUpdate
	if u.From != "" {
		return true
	}
	return u.After > 0 && CIStale(c) != "" && u.Main != "" && SameHead(c.PR.Main, u.Main)
}

// branchUpdateNeedText is the muted line for a self-merging ask on c.
func branchUpdateNeedText(c *Change, head string) string {
	if c.UpdatingBranch(head) {
		return "Updating branch with " + baseName(c.PR)
	}
	if BranchUpdateWaiting(c) && c.BranchUpdate.After > 0 {
		return fmt.Sprintf("Updates with %s after #%d", baseName(c.PR), c.BranchUpdate.After)
	}
	return SelfMergeText
}

// branchUpdateWait is the Waiting claim text for a thread whose stale-green
// merge ask is being updated or queued to update with main, or "".
func branchUpdateWait(t *Thread, on func(repo string) bool) string {
	for _, d := range t.Decisions {
		if !isMergeAsk(d) {
			continue
		}
		c := changeByPR(t, mergeAskURL(d))
		if !BranchUpdateWaiting(c) {
			continue
		}
		if on != nil && !selfMerges(t, d, on) {
			continue
		}
		base := baseName(c.PR)
		if c.BranchUpdate.From != "" {
			if c.PR.Number > 0 {
				return fmt.Sprintf("Updating #%d with %s", c.PR.Number, base)
			}
			return "Updating branch with " + base
		}
		if c.BranchUpdate.After > 0 {
			if c.PR.Number > 0 {
				return fmt.Sprintf("Waiting to update #%d with %s (after #%d)", c.PR.Number, base, c.BranchUpdate.After)
			}
			return fmt.Sprintf("Waiting to update branch with %s (after #%d)", base, c.BranchUpdate.After)
		}
	}
	return ""
}

func branchUpdateExpiry(u *BranchUpdate) time.Time {
	if u.Accepted {
		return u.At.Add(BranchUpdateAcceptedTimeout)
	}
	return u.At.Add(BranchUpdateTimeout)
}

// rebindAcceptedBranchUpdate finishes any accepted async branch update whose
// new merge commit has now been observed on the PR, re-binding its merge ask
// before expiry or merge.gate can close it as "the head moved".
func rebindAcceptedBranchUpdate(t *Thread, now time.Time) []Event {
	var evs []Event
	for i := range t.Changes {
		c := &t.Changes[i]
		u := c.BranchUpdate
		if u == nil || !u.Accepted || u.From == "" || !c.OpenPR() || !c.Phase.InFlight() {
			continue
		}
		if c.PR.Head == "" || SameHead(c.PR.Head, u.From) {
			continue
		}
		res := finishBranchUpdate(t, c, c.PR.URL, u.From, c.PR.Head, u.Main, now)
		evs = append(evs, res.Events...)
	}
	return evs
}

// dropStaleBranchUpdate clears an in-flight BranchUpdate.From whose timeout
// elapsed (for example if the host restarted mid-request).
func dropStaleBranchUpdate(t *Thread, now time.Time) {
	for i := range t.Changes {
		c := &t.Changes[i]
		u := c.BranchUpdate
		if u == nil {
			continue
		}
		if !c.OpenPR() || !c.Phase.InFlight() {
			c.BranchUpdate = nil
			continue
		}
		if u.From != "" && !now.Before(branchUpdateExpiry(u)) {
			u.From = ""
			u.Accepted = false
			if u.Head == "" && u.Count == 0 && u.After == 0 {
				c.BranchUpdate = nil
			}
		}
	}
}

// branchUpdateCheck is when the clock must re-reduce the thread so an
// in-flight branch update without news expires, or nil.
func branchUpdateCheck(t *Thread) *time.Time {
	var out *time.Time
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.UpdatingBranch("") {
			at := branchUpdateExpiry(c.BranchUpdate)
			if out == nil || at.Before(*out) {
				out = &at
			}
		}
	}
	return out
}

func hasOpenMergeAskOn(t *Thread, url, head string) bool {
	for _, d := range t.Decisions {
		if isMergeAsk(d) && samePR(d.Effect.Args["pr"], url) && SameHead(str(d.Effect.Args["head"]), head) {
			return true
		}
	}
	return false
}

func prevBranchUpdateCount(c *Change, head string) int {
	if c == nil || c.BranchUpdate == nil {
		return 0
	}
	u := c.BranchUpdate
	if (u.Head != "" && SameHead(u.Head, head)) || (u.From != "" && SameHead(u.From, head)) {
		return u.Count
	}
	return 0
}

func prevBranchUpdateHead(c *Change) string {
	if c == nil || c.BranchUpdate == nil {
		return ""
	}
	return c.BranchUpdate.Head
}

func reduceBranchUpdate(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[BranchUpdateArgs](in)
	if err != nil {
		return Result{}, err
	}
	if a.PR == "" || a.OldHead == "" {
		return Result{}, errors.New("branch.update needs pr and oldHead")
	}
	c := changeByPR(r.T, a.PR)
	if c == nil || !c.Phase.InFlight() || !c.PR.Open() {
		if c != nil && c.BranchUpdate != nil {
			c.BranchUpdate = nil
		}
		return Result{}, nil
	}
	switch a.Phase {
	case BranchUpdateQueue:
		if a.After <= 0 || !SameHead(c.PR.Head, a.OldHead) || !hasOpenMergeAskOn(r.T, a.PR, a.OldHead) {
			return Result{}, nil
		}
		if c.UpdatingBranch("") {
			return Result{}, nil
		}
		c.BranchUpdate = &BranchUpdate{
			Head:  prevBranchUpdateHead(c),
			Main:  a.Main,
			After: a.After,
			Count: prevBranchUpdateCount(c, a.OldHead),
			At:    now,
		}
		return Result{}, nil

	case BranchUpdateStart:
		if !SameHead(c.PR.Head, a.OldHead) {
			return Result{}, reject(RejectUnavailable, "%s", HeadMoved)
		}
		if !hasOpenMergeAskOn(r.T, a.PR, a.OldHead) {
			return Result{}, reject(RejectUnavailable, "no open merge ask on this head")
		}
		count := prevBranchUpdateCount(c, a.OldHead)
		if count >= MaxBranchUpdates {
			return Result{}, reject(RejectUnavailable, "branch update cap reached")
		}
		c.BranchUpdate = &BranchUpdate{
			From:  a.OldHead,
			Head:  prevBranchUpdateHead(c),
			Main:  a.Main,
			Count: count,
			At:    now,
		}
		return Result{}, nil

	case BranchUpdateAccepted:
		if c.BranchUpdate == nil || !SameHead(c.BranchUpdate.From, a.OldHead) {
			return Result{}, nil
		}
		c.BranchUpdate.Accepted = true
		c.BranchUpdate.At = now
		return Result{}, nil

	case BranchUpdateDone:
		if a.NewHead == "" || SameHead(a.NewHead, a.OldHead) {
			return Result{}, errors.New("branch.update done needs a distinct newHead")
		}
		if c.BranchUpdate == nil || !SameHead(c.BranchUpdate.From, a.OldHead) {
			return Result{}, nil
		}
		return finishBranchUpdate(r.T, c, a.PR, a.OldHead, a.NewHead, a.Main, now), nil

	case BranchUpdateConflict:
		if c.BranchUpdate != nil {
			c.BranchUpdate.From = ""
			c.BranchUpdate.Accepted = false
			c.BranchUpdate.After = 0
			if c.BranchUpdate.Head == "" && c.BranchUpdate.Count == 0 {
				c.BranchUpdate = nil
			}
		}
		if SameHead(c.PR.Head, a.OldHead) {
			p := *c.PR
			p.Conflict = true
			p.MergeState = "DIRTY"
			p.MergeUnknown = false
			c.PR = &p
			setCondition(c, CondConflict, CondFail, "Merge conflict", ByObserved, now)
			c.UpdatedAt = now
			r.T.ActivityAt = now
		}
		return Result{}, nil

	case BranchUpdateAbort:
		if c.BranchUpdate != nil {
			c.BranchUpdate.From = ""
			c.BranchUpdate.Accepted = false
			c.BranchUpdate.After = 0
			if c.BranchUpdate.Head == "" && c.BranchUpdate.Count == 0 {
				c.BranchUpdate = nil
			}
		}
		return Result{}, nil

	default:
		return Result{}, fmt.Errorf("unknown branch.update phase %q", a.Phase)
	}
}

func finishBranchUpdate(t *Thread, c *Change, prURL, oldHead, newHead, main string, now time.Time) Result {
	count := c.BranchUpdate.Count + 1
	c.BranchUpdate = &BranchUpdate{
		Head:  newHead,
		Main:  main,
		Count: count,
		At:    now,
	}
	rebound := false
	for _, ds := range [][]Decision{t.Decisions, t.HeldAsks} {
		for i := range ds {
			d := &ds[i]
			if !isMergeAsk(*d) || !samePR(d.Effect.Args["pr"], prURL) || !SameHead(str(d.Effect.Args["head"]), oldHead) {
				continue
			}
			eff := *d.Effect
			eff.Args = maps.Clone(eff.Args)
			eff.Args["head"] = newHead
			d.Effect = &eff
			d.CreatedAt = now
			rebound = true
		}
	}
	if !rebound {
		return Result{}
	}
	if SameHead(c.PR.Head, oldHead) {
		p := *c.PR
		p.Head = newHead
		p.Checks = ChecksPending
		p.ChecksDone = 0
		p.ChecksTotal = 0
		p.FailedChecks = nil
		p.CIAt = nil
		p.CIBase = ""
		p.MergeUnknown = true
		c.PR = &p
		dropConditions(c, CondMerge, CondTrain)
		setCondition(c, CondChecks, CondPending, "", ByObserved, now)
	}
	c.UpdatedAt = now
	return Result{Events: []Event{{"branch.updated", map[string]any{
		"pr": prURL, "change": c.ID, "from": oldHead, "head": newHead, "main": main, "count": count,
	}}}}
}
