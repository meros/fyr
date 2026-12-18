package core

import (
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Changes are records (SPEC 0.5 V0.59, decision 0018): one model for a git
// branch, a PR, a server change, a migration, a design or a document.

// Who set a phase or a condition.
const (
	ByAgent    = "agent"
	ByObserved = "observed"
	ByOwner    = "owner"
)

const (
	maxChanges   = 50
	maxRevisions = 20
	endedKeep    = 30 * 24 * time.Hour
)

// Change is one change a thread makes or asks for.
type Change struct {
	ID         string      `json:"id"`
	Key        string      `json:"key"`
	Kind       ChangeKind  `json:"kind"`
	Title      string      `json:"title"`
	Targets    []string    `json:"targets,omitempty"`
	Branch     string      `json:"branch,omitempty"`
	Revisions  []Revision  `json:"revisions,omitempty"`
	Phase      Phase       `json:"phase"`
	Label      string      `json:"label,omitempty"`
	Conditions []Condition `json:"conditions,omitempty"`
	Evidence   []Evidence  `json:"evidence,omitempty"`
	Group      string      `json:"group,omitempty"`
	After      []string    `json:"after,omitempty"`
	// The thread DTO adds ready and need here (api.ChangeView, V0.change-view).
	// Sensitive is why the change's merge is sensitive (V0.sensitive-pr):
	// stored, the reason an agent gave on a merge ask; in the thread DTO,
	// SensitiveWhy, which also reads the PR's GitHub label.
	Sensitive string `json:"sensitive,omitempty"`
	// TrainFresh: a passed merge train vouches that the PR's head on this
	// main is the tree it tested (V0.fresh-ci). The thread DTO adds ciStale
	// after it (api.ChangeView).
	TrainFresh *TrainFresh `json:"trainFresh,omitempty"`
	// TrainTold: the heads Fyr woke the agent on about a train (V0.train-notice-wake).
	TrainTold TrainTold `json:"trainTold,omitzero"`
	// PR is the code change's pull request as GitHub last reported it (#32);
	// its "pr" evidence is the link the Changes board shows.
	PR *PR `json:"pr,omitempty"`
	// Dismissed: the owner put the merged or closed PR away (V0.36); it is
	// never the thread's main PR again.
	Dismissed bool `json:"dismissed,omitempty"`
	// Actions the owner can press (V0.60): declared by the agent, or built in
	// from what Fyr observed, and their last runs.
	Actions
	// V0.66: the failed checks' annotations while the PR is open. The deploy
	// watch of its merge commit is a Rule of the thread (#46).
	Annotations []Annotation `json:"annotations,omitempty"`
	PhaseBy     string       `json:"phaseBy"`
	CreatedAt   time.Time    `json:"createdAt"`
	UpdatedAt   time.Time    `json:"updatedAt"`
	// LandedAt is when the change first reached landed (V0.70): a failure
	// recorded before it is history and no longer blocks; one reported in
	// the same call as the landing, or later, blocks.
	LandedAt *time.Time `json:"landedAt,omitempty"`
	// Staged are the stage moments Fyr already acted on for this change
	// (V0.playbook-moments): "ask:<stage>" for the owner's check,
	// "run:<stage>" for a deploy command's Run card. Each happens once.
	Staged []string `json:"staged,omitempty"`
	// Aliases are other keys that name this change: an agent's key for a
	// code change it joined by repo and branch (V0.70 (2)).
	Aliases []string `json:"aliases,omitempty"`
	// Workspace is where the change's git facts are read (decision 0019):
	// set on a host record by the git observer, and on a thread's code
	// change when it links one.
	Workspace *Workspace `json:"workspace,omitempty"`
	// Observed is the host record of the same repo and branch that this
	// thread's change follows (#35): its git facts are copied here.
	Observed string `json:"observed,omitempty"`
	// The thread DTO and change_list add threads here: the threads that
	// reference a host record (api.ChangeView).
	// Parked is the owner's Not now (V0.84): it holds while the change is
	// as the owner saw it.
	Parked *Park `json:"parked,omitempty"`
	// Done: the change is finished and off the board (V0.98); Ended keeps
	// its meaning for rules and settle.
	Done *DoneMark `json:"done,omitempty"`
	// TouchedAt is when a fact of the change last moved: a push, a PR
	// event, a report, an owner action (V0.98 (4)). A poll that reads the
	// same PR again does not move it.
	TouchedAt *time.Time `json:"touchedAt,omitempty"`
	// AutoApproved is set when Fyr approved the change's merge by the repo
	// setting, with no press (V0.102).
	AutoApproved *AutoApproval `json:"autoApproved,omitempty"`
	// Merging is set while a merge Fyr started on the change's PR is in
	// flight (V0.merge-in-flight): from the effect's start until GitHub
	// reports the PR merged, the merge is refused, or MergingFor passes.
	Merging *Merging `json:"merging,omitempty"`
	// SettleOnLand is the agent's word, given with its merge ask, that
	// nothing is left once this change lands (V0.merge-settle): at the
	// landing Fyr does what settle_request would, and the merge's success
	// does not wake the agent. A merge that does not happen drops it.
	SettleOnLand *SettleOnLand `json:"settleOnLand,omitempty"`
	// ThenOnLand is the agent's word, given with its merge ask, that its
	// next step is a check on a stage (V0.merge-then-stage): the merge's
	// success does not wake it, and the landing arms a watch on the stage.
	ThenOnLand *ThenOnLand `json:"thenOnLand,omitempty"`
	// AfterOnLand is the agent's short note, given with its merge ask, of
	// what it will do right after the PR lands (V0.merge-post-intent): the
	// merge's success wakes the agent as before, and Fyr and the owner can
	// see why the thread stays open.
	AfterOnLand string `json:"afterOnLand,omitempty"`
}

// Park is when the owner pressed Not now on a change, and a fingerprint of
// what they saw then (V0.84).
type Park struct {
	At   time.Time `json:"at"`
	Seen string    `json:"seen"`
}

// Revision is one version of a change: a commit, a plan digest, a doc version.
type Revision struct {
	ID      string    `json:"id"`
	Summary string    `json:"summary,omitempty"`
	URL     string    `json:"url,omitempty"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

// Condition is one independent fact about a change.
type Condition struct {
	Type   CondType   `json:"type"`
	Status CondStatus `json:"status"`
	Reason string     `json:"reason,omitempty"`
	Source string     `json:"source"`
	At     time.Time  `json:"at"`
}

// Evidence links proof: a PR, a plan, a log, a preview, a deployment.
type Evidence struct {
	Kind       string `json:"kind"`
	URL        string `json:"url,omitempty"`
	Attachment string `json:"attachment,omitempty"`
	Title      string `json:"title,omitempty"`
}

// FindChange is the change with this id or key, or nil.
func FindChange(t *Thread, ref string) *Change {
	if ref == "" {
		return nil
	}
	for i := range t.Changes {
		if t.Changes[i].ID == ref {
			return &t.Changes[i]
		}
	}
	for i := range t.Changes {
		if t.Changes[i].Key == ref || slices.Contains(t.Changes[i].Aliases, ref) {
			return &t.Changes[i]
		}
	}
	return changeByPRRef(t, ref)
}

var (
	repoNumRe = regexp.MustCompile(`^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#(\d+)$`)
	numRe     = regexp.MustCompile(`^#(\d+)$`)
)

// changeByPRRef is the change whose PR a reference names (V0.101): a PR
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

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// ChangeOpen is what the agent (or an observer) starts a change with.
type ChangeOpen struct {
	Key, Title, Branch, Group string
	Kind                      ChangeKind
	Targets, After            []string
	Revision                  *Revision
	Evidence                  []Evidence
	// Workspace is the worktree Fyr made for the change
	// (V0.change-worktree), or nil.
	Workspace *Workspace
}

// ChangeID is a change's id: stable for its key, so a retried call or a
// second observer finds the same change.
func ChangeID(key string) string {
	h := fnv.New64a()
	h.Write([]byte(key))
	return fmt.Sprintf("c_%012x", h.Sum64()&0xffffffffffff)
}

// OpenChange returns the change with o.Key, or makes it. A new change
// starts in working. Fields given on a known key fill only what is empty, so
// a second call never undoes the first.
func OpenChange(t *Thread, o ChangeOpen, by string, now time.Time) (*Change, bool, error) {
	o.Key = strings.TrimSpace(o.Key)
	if o.Key == "" {
		return nil, false, errors.New("key is required: a stable name for this change, for example \"k8s:prod/api replicas\"")
	}
	if o.Kind != "" && !o.Kind.Valid() {
		return nil, false, fmt.Errorf("kind must be one of %s", strings.Join(Names(ChangeKinds()), ", "))
	}
	c := FindChange(t, o.Key)
	if c == nil && o.Kind == KindCode && o.Branch != "" {
		// One change per repo and branch (V0.70 (2)): the agent's key joins
		// the change Fyr already keeps for that branch, unless it already
		// holds a different PR.
		if c = codeChangeOn(t, o.Branch, o.Targets, firstPRURL(o.Evidence)); c != nil {
			c.Aliases = union(c.Aliases, []string{o.Key})
		}
	}
	if c != nil {
		if c.Title == "" {
			c.Title = o.Title
		}
		if c.Branch == "" {
			c.Branch = o.Branch
		}
		if c.Group == "" {
			c.Group = o.Group
		}
		c.Targets = union(c.Targets, o.Targets)
		c.After = union(c.After, o.After)
		if o.Workspace != nil { // a worktree made again replaces the one that went
			w := *o.Workspace
			c.Workspace = &w
		}
		for _, ev := range o.Evidence {
			addEvidence(c, ev)
		}
		if o.Revision != nil {
			addRevision(c, *o.Revision, now)
		}
		c.UpdatedAt = now
		linkRef(t, c)
		return joinPRWork(t, c, now), false, nil
	}
	if o.Kind == "" {
		o.Kind = KindOther
	}
	if strings.TrimSpace(o.Title) == "" {
		o.Title = o.Key
	}
	nc := Change{ID: ChangeID(o.Key), Key: o.Key, Kind: o.Kind, Title: strings.TrimSpace(o.Title), Targets: union(nil, o.Targets), Branch: o.Branch,
		Group: o.Group, After: union(nil, o.After), Phase: PhaseWorking, PhaseBy: by, CreatedAt: now, UpdatedAt: now}
	if o.Workspace != nil {
		w := *o.Workspace
		nc.Workspace = &w
	}
	for _, ev := range o.Evidence {
		addEvidence(&nc, ev)
	}
	if o.Revision != nil {
		addRevision(&nc, *o.Revision, now)
	}
	t.Changes = append(t.Changes, nc)
	trimChanges(t, now)
	c = FindChange(t, nc.ID)
	linkRef(t, c)
	// V0.87 (2): the change Fyr made for this work's PR folds into it.
	return joinPRWork(t, c, now), true, nil
}

// ReviseChange adds a revision; the same id twice is one revision. A new
// revision sets the observed and reported conditions back to pending: they
// were about the old one.
func ReviseChange(c *Change, r Revision, now time.Time) bool {
	if !addRevision(c, r, now) {
		return false
	}
	dropConditions(c, CondTrain) // V0.merge-train: a new head is out of the train
	for i := range c.Conditions {
		if c.Conditions[i].Source != ByOwner && c.Conditions[i].Status != CondPending {
			c.Conditions[i].Status, c.Conditions[i].Reason, c.Conditions[i].At = CondPending, "", now
		}
	}
	c.UpdatedAt = now
	return true
}

// ChangeUpdate is a status report: each set field changes.
type ChangeUpdate struct {
	Phase      Phase
	Label      *string
	Conditions []Condition
}

// StillOpenText is the reply to the agent's abandoned on a PR GitHub shows
// open (V0.101): the card leaves, the PR stays.
const StillOpenText = "Still open on GitHub. Close it with gh pr close if it is dead."

// ReportChange is the agent's report (change_update, V0.101): a value for
// a field Fyr observes is not refused but ignored, and the reply names
// what Fyr reads; abandoned on a PR GitHub shows open is taken, and the
// reply says it is still open. The owner's overrides still refuse (an end,
// a Done). It returns the notes for the reply.
func ReportChange(t *Thread, c *Change, u ChangeUpdate, by string, now time.Time) ([]string, error) {
	if by != ByAgent {
		return nil, UpdateChange(t, c, u, by, now)
	}
	var notes []string
	if c.MarkedDone() && u.Phase != "" && u.Phase != c.Phase {
		return nil, reject(RejectRights, "the owner marked %q done; open a new change with another key if the work goes on", c.Title)
	}
	if u.Phase.Valid() && u.Phase != c.Phase && c.PhaseBy == ByObserved {
		if u.Phase == PhaseAbandoned && c.PR.Open() {
			setPhase(t, c, PhaseAbandoned, ByAgent, now)
			c.Offers, c.Annotations = nil, nil
			notes = append(notes, StillOpenText)
		} else {
			notes = append(notes, observedNote(c))
		}
		u.Phase = ""
	}
	conds := u.Conditions[:0:0]
	for _, k := range u.Conditions {
		if x := condition(c, k.Type); x != nil && x.Source == ByObserved && k.Status.Valid() && condField(k.Type, k.Status) == "" {
			if x.Status != k.Status {
				notes = append(notes, observedCondNote(c, x))
			}
			continue
		}
		conds = append(conds, k)
	}
	u.Conditions = conds
	return notes, UpdateChange(t, c, u, by, now)
}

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

// UpdateChange applies a status report from by (V0.59 (2)). What by may
// write is the field rights table (rights.go).
func UpdateChange(t *Thread, c *Change, u ChangeUpdate, by string, now time.Time) error {
	if u.Phase != "" {
		if !u.Phase.Valid() {
			return fmt.Errorf("phase must be %s", OrList(Phases()))
		}
		if u.Phase != c.Phase {
			if err := CanWrite(FieldChangePhase, by, c.PhaseBy, fmt.Sprintf("the phase of %q (%s)", c.Title, c.Phase)); err != nil {
				return err
			}
		}
	}
	for _, k := range u.Conditions {
		if k.Type == "" {
			return errors.New("each condition needs a type")
		}
		if !k.Status.Valid() {
			return fmt.Errorf("condition %q: status must be %s", k.Type, OrList(CondStatuses()))
		}
		if f := condField(k.Type, k.Status); f != "" {
			if err := CanWrite(f, by, "", fmt.Sprintf("%q", k.Type)); err != nil {
				return err
			}
		}
		cur := ""
		if x := condition(c, k.Type); x != nil {
			cur = x.Source
		}
		if err := CanWrite(FieldChangeCondition, by, cur, fmt.Sprintf("%q of %q", k.Type, c.Title)); err != nil {
			return err
		}
	}
	if u.Phase != "" {
		setPhase(t, c, u.Phase, by, now)
	}
	if u.Label != nil {
		c.Label = *u.Label
	}
	for _, k := range u.Conditions {
		setCondition(c, k.Type, k.Status, k.Reason, by, now)
	}
	c.UpdatedAt = now
	return nil
}

// maxEndReason is the longest reason the owner gives for an end.
const maxEndReason = 200

// endChange is the owner's change.end {change, phase?, reason?} (V0.72): it
// ends any change that has not ended, observed ones too (the owner decides),
// as abandoned (the default) or reverted. The reason becomes the label; the
// change's actions go, and nothing polls its PR again.
func endChange(t *Thread, v *View, a Args, now time.Time) (Result, error) {
	c := FindChange(t, strings.TrimSpace(a.Str("change")))
	if c == nil {
		return Result{}, NoChange(a.Str("change"))
	}
	if c.Phase.Ended() {
		return Result{}, reject(RejectUnavailable, "%q is already %s", c.Title, c.Phase)
	}
	phase := Phase(strings.TrimSpace(a.Str("phase")))
	if phase == "" {
		phase = PhaseAbandoned
	}
	if !phase.Ended() {
		return Result{}, fmt.Errorf("%w: phase must be abandoned or reverted", ErrBadArgs)
	}
	if err := CanWrite(FieldChangePhase, ByOwner, c.PhaseBy, fmt.Sprintf("the phase of %q", c.Title)); err != nil {
		return Result{}, err
	}
	reason := strings.Join(strings.Fields(a.Str("reason")), " ")
	if r := []rune(reason); len(r) > maxEndReason {
		reason = string(r[:maxEndReason-1]) + "…"
	}
	setPhase(t, c, phase, ByOwner, now)
	c.Label, c.Offers, c.Annotations = reason, nil, nil
	c.UpdatedAt = now
	v.SeenAt = now
	return Result{}, nil
}

// AttachEvidence adds proof; the same kind and URL (or attachment) twice is one.
func AttachEvidence(c *Change, evs []Evidence, now time.Time) error {
	for _, ev := range evs {
		if ev.Kind == "" || (ev.URL == "" && ev.Attachment == "") {
			return errors.New("evidence needs a kind and a url or an attachment")
		}
	}
	for _, ev := range evs {
		addEvidence(c, ev)
	}
	c.UpdatedAt = now
	return nil
}

// ChangePRObserved writes a PR snapshot into the thread's code change for
// that PR (V0.59 (4), #32): found by the PR URL, else by its head branch, else
// made. Open is review, merged landed, closed abandoned, and missing (V0.72)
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
	c := onePRChange(t, p.URL, now) // V0.87 (2): two changes that hold the PR fold into one
	if p.State == PRMissing && c == nil {
		return nil // V0.72: no change is made for a PR that does not exist
	}
	if c != nil && madeForPR(c) && p.Branch != "" {
		// V0.98 (5): the PR of gh pr create came without a branch; now that
		// its head is read, it joins the open change on that branch.
		if x := changeOnPRBranch(t, p.Branch, p.Repo, c.ID); x != nil {
			c = joinInto(t, x.ID, c.ID, now)
		}
	}
	if c != nil && CanWrite(FieldChangePhase, ByObserved, c.PhaseBy, "") != nil {
		return c // V0.72: the owner ended it; a fact does not move it again
	}
	if c != nil && c.Phase == PhaseAbandoned && c.PhaseBy == ByAgent && p.Open() {
		return c // V0.101: the agent abandoned it; the PR still open does not bring it back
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
		// V0.136: a refused merge was about the old head; V0.review-correctness (1):
		// so were its checks and its review, read again below.
		dropConditions(c, CondMerge, CondTrain) // V0.merge-train: a push leaves the train
		dropObserved(c, CondChecks, CondReview)
	}
	snap := p
	snap.Annotations = nil
	snap.Closes = nil // V0.thread-issues: they live on the thread
	if snap.UnresolvedThreads < 0 && c.PR != nil {
		// V0.review-thread-notice: a read that could not see the threads
		// (gh pr view) keeps the count the last read saw; threads outlive a push.
		snap.UnresolvedThreads = c.PR.UnresolvedThreads
	}
	if snap.MergeUnknown && c.PR != nil && !headChanged {
		// V0.mergeable-unknown: GitHub is recomputing mergeable on the same head;
		// the last known answer stays, so UNKNOWN between two CONFLICTING reads
		// is no "resolved" and no "resolved → conflicting". V0.mergeable-unknown-head:
		// a new head does not inherit the old head's conflict while UNKNOWN.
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
		// A train's word is about an open PR's place in it (V0.train-home):
		// a merged, closed or missing PR no longer shows "train failed".
		dropObserved(c, CondTrain)
	}
	armBuiltins(t, c, now)
	if oldState != PRMerged {
		// V0.82: a merged PR is read again while its checks settle; a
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
		// V0.review-correctness (1): no checks on this head (none yet, or a repo
		// without CI); what the last head's checks said no longer holds.
		dropObserved(c, CondChecks)
	}
	// V0.review-thread-notice: unresolved review threads fail the review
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
		// V0.review-correctness (1): no decision (dismissed, or none required).
		dropObserved(c, CondReview)
	}
	switch {
	case p.MergeUnknown:
		// V0.mergeable-unknown: not known; on the same head the condition stays
		// as it was. V0.mergeable-unknown-head: on a new head, a prior observed
		// conflict is pending until GitHub answers, so Blocking() clears without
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

// GitFacts are what the host reads from one checkout: the thread's folder
// or a change's workspace.
type GitFacts struct {
	Repo   string // the origin remote, normalised (github.com/owner/name), or the root folder
	Path   string // the checkout's root folder
	Branch string
	Base   string
	// BaseHead is where the base points (origin/main); V0.76 (1): a branch behind it is not merged into it.
	BaseHead string
	Ahead    int // commits since the merge base with the base
	Unpushed int // commits not on the upstream; all when there is none
	Dirty    int // changed and untracked files
	Head     string
	Default  string // the default branch, from origin/HEAD, or "" (V0.95 (4))
}

// Blocking is a failed condition of the change (a PR's checks, review or
// conflict among them), or "". A change the owner parked does not block
// while it is as they saw it (V0.84). Whether it waits on the owner is
// ChangeNeed (V0.101).
func (c *Change) Blocking() string {
	if c.ParkHolds() {
		return ""
	}
	return c.blocks()
}

// blocks is Blocking without the owner's Not now.
func (c *Change) blocks() string {
	if c.Phase.Ended() || c.MarkedDone() {
		return ""
	}
	for _, k := range c.Conditions {
		if k.Status == CondFail && (c.LandedAt == nil || !k.At.Before(*c.LandedAt)) {
			if k.Reason != "" {
				return k.Reason
			}
			return string(k.Type) + " failed"
		}
	}
	return ""
}

// --- helpers ---

// setPhase moves a change; t is its thread, nil for a host record.
func setPhase(t *Thread, c *Change, phase Phase, by string, now time.Time) {
	if c.Phase == phase && c.PhaseBy == by {
		return
	}
	moved := c.Phase != phase
	c.Phase, c.PhaseBy, c.UpdatedAt = phase, by, now
	switch {
	case phase.Reached(PhaseLanded) && c.LandedAt == nil:
		c.LandedAt = &now
	case !phase.Reached(PhaseLanded) && !phase.Ended():
		c.LandedAt = nil
	}
	if !phase.InFlight() {
		// V0.train-late-observed: a train's word is about an open PR's place
		// in it; leaving in-flight drops the observed train condition.
		dropObserved(c, CondTrain)
	}
	if moved && phase != PhaseWorking && t != nil {
		t.ActivityAt = now
	}
}

func condition(c *Change, typ CondType) *Condition {
	for i := range c.Conditions {
		if c.Conditions[i].Type == typ {
			return &c.Conditions[i]
		}
	}
	return nil
}

// threadsSuffix ends the reason of a review condition that fails only for
// unresolved review threads (V0.review-thread-notice).
const threadsSuffix = " unresolved review thread"

// ThreadsReason is the review condition's reason for n unresolved threads:
// "1 unresolved review thread", "3 unresolved review threads".
func ThreadsReason(n int) string {
	if n == 1 {
		return "1" + threadsSuffix
	}
	return fmt.Sprintf("%d%ss", n, threadsSuffix)
}

// threadsOnly reports whether k is a review condition Fyr observed failing
// only for unresolved review threads, not for a requested change.
func threadsOnly(k *Condition) bool {
	return k != nil && k.Type == CondReview && k.Status == CondFail && k.Source == ByObserved &&
		(strings.HasSuffix(k.Reason, threadsSuffix) || strings.HasSuffix(k.Reason, threadsSuffix+"s"))
}

func setCondition(c *Change, typ CondType, status CondStatus, reason, by string, now time.Time) {
	if k := condition(c, typ); k != nil {
		if k.Status != status || k.Reason != reason || k.Source != by {
			k.Status, k.Reason, k.Source, k.At = status, reason, by, now
		}
		return
	}
	c.Conditions = append(c.Conditions, Condition{Type: typ, Status: status, Reason: reason, Source: by, At: now})
}

func addRevision(c *Change, r Revision, now time.Time) bool {
	if r.ID == "" {
		return false
	}
	for _, x := range c.Revisions {
		if x.ID == r.ID {
			return false
		}
	}
	if r.By == "" {
		r.By = ByAgent
	}
	r.At = now
	c.Revisions = append(c.Revisions, r)
	c.Revisions = keepLast(c.Revisions, maxRevisions)
	return true
}

// addEvidence adds proof once. The first "pr" evidence of a change without a
// PR gives it one, open until GitHub reports otherwise (#32).
func addEvidence(c *Change, ev Evidence) {
	for _, x := range c.Evidence {
		if x.Kind == ev.Kind && x.URL == ev.URL && x.Attachment == ev.Attachment {
			return
		}
	}
	c.Evidence = append(c.Evidence, ev)
	if ev.Kind == "pr" && c.PR == nil && ev.URL != "" {
		repo, n := parsePRURL(ev.URL)
		c.PR = &PR{URL: ev.URL, Repo: repo, Number: n, State: PROpen, Checks: ChecksPending}
	}
}

// changeOnPRBranch is the change a PR found by its head branch attaches to
// (V0.59 (4), V0.87 (2)): a change of any kind on that branch in the PR's
// repo (V0.98 (5)) that is open and has no PR, other than skip, the one that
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
		if t.Changes[i].PRURL() == url {
			return &t.Changes[i]
		}
	}
	return nil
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
// final is still read (V0.82).
const settleAfterMerge = 24 * time.Hour

// PRURLs are the PR URLs to poll: the thread's changes in flight that are
// not done, (V0.82) a landed or live change whose PR snapshot is not final,
// within settleAfterMerge of the merge, and (V0.98 (1)) a merged stacked PR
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

func union(a, b []string) []string {
	for _, x := range b {
		x = strings.TrimSpace(x)
		if x == "" {
			continue
		}
		dup := false
		for _, y := range a {
			if y == x {
				dup = true
				break
			}
		}
		if !dup {
			a = append(a, x)
		}
	}
	return a
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// trimChanges keeps at most maxChanges: ended or done (V0.98 (2)) changes
// older than 30 days go first, then the oldest ended or done ones, then the
// oldest.
func trimChanges(t *Thread, now time.Time) {
	gone := func(c *Change) bool { return c.Phase.Ended() || c.IsDone() }
	keep := t.Changes[:0]
	for _, c := range t.Changes {
		if gone(&c) && now.Sub(c.UpdatedAt) > endedKeep {
			continue
		}
		keep = append(keep, c)
	}
	t.Changes = keep
	for len(t.Changes) > maxChanges {
		idx := -1
		for i, c := range t.Changes {
			if gone(&c) && (idx < 0 || c.UpdatedAt.Before(t.Changes[idx].UpdatedAt)) {
				idx = i
			}
		}
		if idx < 0 {
			sort.SliceStable(t.Changes, func(i, j int) bool { return t.Changes[i].UpdatedAt.Before(t.Changes[j].UpdatedAt) })
			idx = 0
		}
		t.Changes = append(t.Changes[:idx], t.Changes[idx+1:]...)
	}
	if t.MainChange != "" && FindChange(t, t.MainChange) == nil {
		if next := t.nextPRChange(""); next != nil {
			t.MainChange = next.ID
		} else {
			t.MainChange = ""
		}
	}
}

func dropConditions(c *Change, types ...CondType) {
	out := c.Conditions[:0]
	for _, k := range c.Conditions {
		if !slices.Contains(types, k.Type) {
			out = append(out, k)
		}
	}
	c.Conditions = out
}

// dropObserved drops the conditions of these types that Fyr read
// (ByObserved); what the owner or an agent set stays.
func dropObserved(c *Change, types ...CondType) {
	out := c.Conditions[:0]
	for _, k := range c.Conditions {
		if k.Source != ByObserved || !slices.Contains(types, k.Type) {
			out = append(out, k)
		}
	}
	c.Conditions = out
}

// DropEndedTrain drops the train condition Fyr read from a change that is
// not in flight (V0.train-home (4)): a train's word is about an open PR's
// place in it. It is run by store migrations 3 (V0.train-home-store) and 4
// (V0.train-late-observed). It reports whether c changed.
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

// codeChangeOn is the thread's code change on branch in the same repo, not
// landed (in flight), or nil. Without a repo on either side the branch alone
// decides. When prURL is non-empty, a change that already owns a different PR
// is skipped so a second PR on the same branch gets its own tracked change.
func codeChangeOn(t *Thread, branch string, targets []string, prURL string) *Change {
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.Kind == KindCode && c.Branch == branch && c.Phase.InFlight() && sameRepo(c.Targets, targets) {
			if prURL != "" && c.PRURL() != "" && c.PRURL() != prURL {
				continue
			}
			return c
		}
	}
	return nil
}

// sameRepo reports targets that share a repo, or a side that names none.
func sameRepo(a, b []string) bool {
	repos := func(ts []string) []string {
		var out []string
		for _, x := range ts {
			if strings.HasPrefix(x, "repo:") {
				out = append(out, x)
			}
		}
		return out
	}
	x, y := repos(a), repos(b)
	return len(x) == 0 || len(y) == 0 || slices.ContainsFunc(x, func(r string) bool { return slices.Contains(y, r) })
}
