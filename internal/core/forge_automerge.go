package core

import (
	"fmt"
	"maps"
	"regexp"
	"strings"
	"time"
)

// Auto-merge: in a repo the owner opted in, Fyr approves an agent's
// merge ask itself once the PR is ready on the head the ask named. The
// setting is the owner's alone (KindAutoMergeSet, a host command with a
// receipt); the approval is an observer's Input (KindAutoMerge) that the
// engine sends for a repo in the setting. No agent tool sends either.
const (
	KindAutoMergeSet = "host.autoMerge"
	KindAutoMerge    = "merge.autoApproved"
	// EffectAutoMergeSet stores the owner's setting on the host.
	EffectAutoMergeSet EffectKind = "autoMerge.set"
)

// AutoMergeArgs names the merge ask Fyr approves and the repo whose setting
// allows it.
type AutoMergeArgs struct {
	Decision string `json:"decision"`
	Repo     string `json:"repo"`
}

// AutoApproval is on a change whose merge Fyr approved by the repo setting:
// the board and the thread say so.
// A deploy Fyr approved by the auto-deploy setting has Deploy and no Repo;
// Head is the commit it builds.
type AutoApproval struct {
	Repo   string    `json:"repo,omitempty"`
	Deploy bool      `json:"deploy,omitempty"`
	Head   string    `json:"head"`
	At     time.Time `json:"at"`
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// RepoKey is the form a repo is stored and compared in: owner/name in lower
// case; "" when s is not a repo name.
func RepoKey(s string) string {
	s = strings.TrimSpace(s)
	if !repoName.MatchString(s) {
		return ""
	}
	return strings.ToLower(s)
}

// autoMergeable is the repo of the PR that the open merge ask d acts on when
// Fyr may merge it now with no press, or why not: the PR is ready ("Merge", which needs green checks and an idle thread) on the head the
// ask named, and the merge guard passes.
func autoMergeable(t *Thread, d Decision) (repo, why string) {
	return mergeableByFyr(t, d, t.Running || t.RunningTasks() > 0)
}

// mergeableByFyr is autoMergeable with the thread's run given: false asks
// whether Fyr merges it once the run is over.
func mergeableByFyr(t *Thread, d Decision, running bool) (repo, why string) {
	return mergeableBy(t, d, running, true)
}

// mergeableBy is mergeableByFyr; fresh false leaves out the fresh-CI rule.
func mergeableBy(t *Thread, d Decision, running, fresh bool) (repo, why string) {
	if d.Kind != DecisionEffect || d.Effect == nil || d.Effect.Action != FyrMerge {
		return "", "not a merge ask"
	}
	a := d.Effect.Args
	url, _ := a["pr"].(string)
	head, _ := a["head"].(string)
	c := changeByPR(t, url)
	switch {
	case c == nil || c.PR == nil || c.PR.Head == "":
		return "", "Fyr has not read the PR"
	case !SameHead(c.PR.Head, head):
		return "", HeadMoved
	case ChangeReady(c, running) != ReadyMerge:
		return "", "The PR is not ready to merge"
	case fresh && CIStale(c) != "": // the green must have seen today's main
		return "", CIStaleWhy + ": Fyr merges it after a green on current main"
	}
	if why := FyrEffects[FyrMerge].Blocked(t, a); why != "" {
		return "", why
	}
	if why := askSensitive(t, a); why != "" { // the owner's press only
		return "", "The PR is sensitive (" + why + "): the owner merges it"
	}
	return c.PR.Repo, ""
}

// selfMerges reports a merge ask Fyr will merge by itself once the thread's
// run and tasks are over, in a repo of the setting.
func selfMerges(t *Thread, d Decision, on func(repo string) bool) bool {
	if on == nil {
		return false
	}
	repo, why := mergeableBy(t, d, false, false)
	if why != "" || !on(repo) {
		return false
	}
	// a stale green merges by itself only on the green of the
	// merge train that holds it now (or just passed it, until the poll reads
	// that green); else it is the owner's to press.
	c := changeByPR(t, mergeAskURL(d))
	if CIStale(c) == "" {
		return true
	}
	if BranchUpdateWaiting(c) {
		return true
	}
	k := condition(c, CondTrain)
	return k != nil && (k.Status == CondPending || k.Status == CondOK)
}

func mergeAskURL(d Decision) string {
	url, _ := d.Effect.Args["pr"].(string)
	return url
}

// ownerAsks are the open decisions that wait on the owner: all but the merges
// Fyr will do by itself.
func ownerAsks(t *Thread, on func(repo string) bool) []Decision {
	var out []Decision
	for _, d := range t.Decisions {
		if !selfMerges(t, d, on) {
			out = append(out, d)
		}
	}
	return out
}

// AutoMergeAsks are the thread's open merge asks that Fyr may merge now, with
// their repo; the engine sends KindAutoMerge for the repos in the setting.
func AutoMergeAsks(t *Thread) []AutoMergeArgs {
	var out []AutoMergeArgs
	for _, d := range t.Decisions {
		if repo, why := autoMergeable(t, d); why == "" {
			out = append(out, AutoMergeArgs{Decision: d.ID, Repo: repo})
		}
	}
	return out
}

// StaleAsk is an open merge ask whose PR is green on an older main and
// otherwise ready to auto-merge once CI passes on current main.
type StaleAsk struct {
	Decision    string
	Repo        string
	PR          string
	Number      int
	Head        string
	Main        string
	AskedAt     time.Time
	Updates     int
	QueuedAfter int
	Updating    bool
}

// StaleAutoMergeAsks are the idle thread's open merge asks blocked from
// auto-merge only by stale CI on a known main (not sensitive, not stacked, no
// conflict, no missing scope).
func StaleAutoMergeAsks(t *Thread) []StaleAsk {
	if t == nil || t.ArchivedAt != nil || t.Running || t.RunningTasks() > 0 {
		return nil
	}
	var out []StaleAsk
	for _, d := range t.Decisions {
		repo, why := mergeableBy(t, d, false, false)
		if why != "" {
			continue
		}
		c := changeByPR(t, mergeAskURL(d))
		if c == nil || !c.Phase.InFlight() || c.IsDone() || c.Dismissed || c.InMerge() {
			continue
		}
		p := c.PR
		if p == nil || !p.Open() || p.Stacked || p.BaseOpen > 0 || p.Main == "" || CIStale(c) == "" {
			continue
		}
		s := StaleAsk{
			Decision: d.ID,
			Repo:     repo,
			PR:       p.URL,
			Number:   p.Number,
			Head:     p.Head,
			Main:     p.Main,
			AskedAt:  d.CreatedAt,
			Updates:  prevBranchUpdateCount(c, p.Head),
			Updating: c.UpdatingBranch(p.Head),
		}
		if c.BranchUpdate != nil && c.BranchUpdate.After > 0 && SameHead(c.BranchUpdate.Main, p.Main) {
			s.QueuedAfter = c.BranchUpdate.After
		}
		out = append(out, s)
	}
	return out
}

func init() {
	RegisterKind(&InputKind{Name: KindAutoMergeSet, On: RecHost, From: ownerOnly, Await: true, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
		a := mapArgs(in)
		repo := RepoKey(a.Str("repo"))
		if repo == "" {
			return Result{}, reject(RejectBadArgs, "repo must be owner/name, got %q", a.Str("repo"))
		}
		on, ok := a["on"].(bool)
		if !ok {
			return Result{}, reject(RejectBadArgs, "on must be true or false")
		}
		return Result{Effects: []Effect{{Kind: EffectAutoMergeSet, RunFx: &RunFx{Request: &EffectReq{Action: KindAutoMergeSet, Args: map[string]any{"repo": repo, "on": on}}}}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindAutoMerge, From: observed, Reduce: reduceAutoMerge})
}

// reduceAutoMerge closes the merge ask as approved by the repo setting and
// runs the merge bound to the ask's head, as the owner's yes would.
func reduceAutoMerge(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[AutoMergeArgs](in)
	if err != nil {
		return Result{}, err
	}
	t := r.T
	idx := -1
	for i, d := range t.Decisions {
		if d.ID == a.Decision {
			idx = i
		}
	}
	if idx < 0 {
		return Result{}, reject(RejectNotFound, "no open decision %q", a.Decision)
	}
	d := t.Decisions[idx]
	repo, why := autoMergeable(t, d)
	if why != "" {
		return Result{}, reject(RejectUnavailable, "%s", why)
	}
	if RepoKey(repo) != RepoKey(a.Repo) {
		return Result{}, reject(RejectBadArgs, "the PR is in %s, not %s", repo, a.Repo)
	}
	t.Decisions = append(t.Decisions[:idx:idx], t.Decisions[idx+1:]...)
	if len(t.Decisions) == 0 {
		t.Decisions = nil
	}
	req := *d.Effect
	req.Args = maps.Clone(req.Args)
	req.Args["auto"] = repo
	req.Ask = d.ID
	head, _ := req.Args["head"].(string)
	if id, _ := req.Args["change"].(string); id != "" {
		if c := FindChange(t, id); c != nil {
			c.AutoApproved = &AutoApproval{Repo: repo, Head: head, At: now}
			c.UpdatedAt = now
			t.QuietMerge = c.ID
		}
	}
	answer := fmt.Sprintf("Auto-approved: %s merges without a press (head %s).", repo, shortSHA(head))
	return Result{
		Events: []Event{{"decision.closed", map[string]any{
			"id": d.ID, "answer": answer, "auto": true, "action": req.Action, "args": req.Args,
		}}},
		Effects: []Effect{{Kind: EffectRun, Allow: true, RunFx: &RunFx{Request: &req}}},
	}, nil
}

// PushQuiet reports that the thread's attention state is only an auto-merge
// at work or a question Fyr read in text, so it sends no push; on says whether a repo is in the
// setting. Three states qualify: an ask Fyr approves itself, the PR that
// reads Ready while its approved merge runs, and done after that merge (the
// ask closing, or the turn the merge's result woke). A refused merge, a new
// head, a live deploy, a question and a message from anyone end it.
func PushQuiet(t *Thread, state State, on func(repo string) bool) bool {
	switch state {
	case Asking:
		for _, d := range t.Decisions {
			if !selfMerges(t, d, on) {
				return false
			}
		}
		return len(t.Decisions) > 0
	case Done:
		return autoMerged(t) != nil
	case Waiting:
		// the approved merge is in flight.
		c := autoMerged(t)
		return c != nil && c.InMerge()
	case Blocked:
		c := autoMerged(t)
		if c == nil || t.Unresponsive != nil {
			return false
		}
		ready, n := ThreadNeed(t)
		return n != nil && n.Cause == CauseReady && ready.ID == c.ID
	}
	return false
}

// autoMerged is the change whose auto-approved merge is still the thread's
// latest news, or nil.
func autoMerged(t *Thread) *Change {
	if t.QuietMerge == "" {
		return nil
	}
	c := FindChange(t, t.QuietMerge)
	if c == nil || c.AutoApproved == nil || c.AutoApproved.Repo == "" || c.PR == nil || c.Phase == PhaseLive || !SameHead(c.PR.Head, c.AutoApproved.Head) {
		return nil
	}
	if k := condition(c, CondMerge); k != nil && k.Status == CondFail {
		return nil
	}
	return c
}

// autoLine is the first sentence of an auto-approved effect's result.
func autoLine(req EffectReq) string {
	if on, _ := req.Args["autoDeploy"].(bool); on && req.Action == FyrDeploy {
		commit, _ := req.Args["commit"].(string)
		return fmt.Sprintf("Auto-approved by the auto-deploy setting (%s).", shortSHA(commit))
	}
	repo, _ := req.Args["auto"].(string)
	if repo == "" {
		return ""
	}
	return fmt.Sprintf("Auto-approved by the auto-merge setting of %s.", repo)
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}
