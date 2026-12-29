package core

import (
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strings"
	"time"
)

// What a goal's points are at (SPEC 3.19). It is worked out
// from the member threads' records and attention each time it is read: no
// agent's claim and no model's words take part.

// PointState is what a point is at.
type PointState string

const (
	PointOpen   PointState = "open"
	PointMoving PointState = "moving"
	PointYours  PointState = "yours"
	PointDone   PointState = "done"
)

// GoalThread is a thread as a goal reads it: its record (a cold thread's row
// will do) and its attention.
type GoalThread struct {
	T   *Thread
	Att Attention
}

func (th *GoalThread) moving() bool {
	return th != nil && (th.Att.Section == WorkingSec || !th.T.Asleep() && (th.T.Running || th.T.RunningTasks() > 0))
}

func (th *GoalThread) yours() bool { return th != nil && th.Att.Section == NeedsYou }

// GoalPointView is a point with what Fyr worked out.
type GoalPointView struct {
	GoalPoint
	State PointState `json:"state"`
	// Open is the thread to open for the point: the one that waits for the
	// owner, else one that moves, else the newest behind it; "" for none.
	Open string `json:"open,omitempty"`
	// Landed of Work are the changes behind the point that landed, of those
	// that were not dropped.
	Landed int `json:"landed,omitempty"`
	Work   int `json:"work,omitempty"`
	// Begun: something is linked to the point. An open point that is begun is
	// not "not started": Missing says in a line what keeps it from done.
	Begun   bool   `json:"begun,omitempty"`
	Missing string `json:"missing,omitempty"`
}

// GoalNeeds counts the member threads that wait for the owner, by move.
type GoalNeeds struct {
	Answer  int `json:"answer,omitempty"`  // a question
	Merge   int `json:"merge,omitempty"`   // a change to merge
	Run     int `json:"run,omitempty"`     // a command to run
	Allow   int `json:"allow,omitempty"`   // another yes: a tool call, an effect
	Unblock int `json:"unblock,omitempty"` // something broke
	Settle  int `json:"settle,omitempty"`  // an offer to settle
	// Check counts the owner's own checks whose work is done.
	Check int `json:"check,omitempty"`
}

func (n GoalNeeds) sum() int {
	return n.Answer + n.Merge + n.Run + n.Allow + n.Unblock + n.Settle + n.Check
}

// GoalView is a goal as clients see it.
type GoalView struct {
	Goal
	Points []GoalPointView `json:"points"`
	// ProjectID is the lead thread's project.
	ProjectID string `json:"projectId,omitempty"`
	Done      int    `json:"done"` // of len(Points)
	// Section is where the goal's one row sits: needs when a member or a
	// check waits for the owner or the goal can be finished, working when
	// something moves, else seen.
	Section Section   `json:"section"`
	Needs   GoalNeeds `json:"needs"`
	Moving  int       `json:"moving"` // member threads that move by themselves
	// Waiting are those of Moving that wait: on a machine, a time or a hold.
	Waiting int `json:"waiting"`
	// Ready: every point is done and nothing is open in the threads. Offer:
	// Ready, and the owner did not say Not yet to the goal as it is now.
	Ready bool `json:"ready,omitempty"`
	Offer bool `json:"offer,omitempty"`
	// Unread: a member has a result the owner has not seen.
	Unread bool `json:"unread,omitempty"`
	// ActivityAt is the newest activity of the members.
	ActivityAt time.Time `json:"activityAt"`
	// Still is the thread to open when something in the goal waits for the
	// owner and nothing in it moves; Acts is what Fyr did under the goal's
	// rules, newest first.
	Still string        `json:"still,omitempty"`
	Acts  []GoalActView `json:"acts,omitempty"`
	// LiveSlot is non-nil when this workspace currently holds its stack's
	// HostLiveSlot on this host (decision 0054).
	LiveSlot *WorkspaceLiveView `json:"liveSlot,omitempty"`
	// TryRun is the live or last Try / Rollback execution for this workspace.
	TryRun *WorkspaceTryRun `json:"tryRun,omitempty"`
}

// goalChange is a change behind a point, as the point reads it.
type goalChange struct {
	link GoalLink
	th   *GoalThread // nil: the thread is gone or left the goal
	c    *Change     // nil: the thread no longer keeps it
}

// changeObservedLanded is Fyr's exact observed-landing predicate: GitHub or
// git showed it landed; an agent's self-attested change_update {phase: "landed"}
// never counts.
func changeObservedLanded(c *Change) bool {
	return c != nil && c.Phase.Reached(PhaseLanded) && (c.PhaseBy != ByAgent || c.ForgeMerged())
}

// landed is a fact: GitHub or git showed it, or the host saw it land before
// the thread forgot the change. An agent's report that its change landed
// does not count.
func (x goalChange) landed() bool {
	if x.c == nil {
		return x.link.LandedAt != nil
	}
	return changeObservedLanded(x.c)
}

// dropped: the change ended without landing, so the point does not wait for
// it. A reverted one does hold the point open: its work is undone.
func (x goalChange) dropped() bool {
	if x.c == nil {
		return x.link.LandedAt == nil
	}
	return !x.landed() && (x.c.Phase == PhaseAbandoned || x.c.IsDone())
}

func (g *Goal) member(env GoalEnv, id string) *GoalThread {
	if !slices.Contains(g.Threads, id) {
		return nil
	}
	return env.look(id)
}

// changesOf are the changes behind a point: those linked to it, and the PRs
// and branches of a thread linked to it when that thread works on this
// point only. A change linked to a point by
// name counts there and nowhere else.
func (g *Goal) changesOf(p *GoalPoint, env GoalEnv) []goalChange {
	var out []goalChange
	for _, l := range p.Changes {
		if l.Off || !slices.Contains(g.Threads, l.Thread) {
			continue
		}
		x := goalChange{link: l, th: g.member(env, l.Thread)}
		if x.th != nil {
			x.c = changeByID(x.th.T, l.Change)
		}
		out = append(out, x)
	}
	for _, id := range p.Threads {
		th := g.member(env, id)
		if th == nil || slices.ContainsFunc(g.Points, func(o GoalPoint) bool { return o.ID != p.ID && slices.Contains(o.Threads, id) }) {
			continue
		}
		for i := range th.T.Changes {
			c := &th.T.Changes[i]
			l := GoalLink{Thread: id, Change: c.ID}
			if !c.HasForgeItem() && (c.Kind != KindCode || c.Branch == "") || slices.ContainsFunc(g.Points, func(o GoalPoint) bool { return slices.ContainsFunc(o.Changes, l.same) }) {
				continue
			}
			out = append(out, goalChange{link: l, th: th, c: c})
		}
	}
	return out
}

func changeByID(t *Thread, id string) *Change {
	for i := range t.Changes {
		if t.Changes[i].ID == id {
			return &t.Changes[i]
		}
	}
	return nil
}

// side is whose move an unlanded change is: the owner's when it needs them,
// or when its thread does for something other than another change.
func (x goalChange) side(on func(string) bool) PointState {
	if x.c == nil || x.th == nil || x.landed() || x.dropped() {
		return PointOpen
	}
	t := x.th.T
	if x.th.yours() && x.th.Att.Group != GroupSettle {
		mine := func(c *Change) bool { n := ChangeNeedWith(t, c, on); return n != nil && !n.Muted }
		if mine(x.c) {
			return PointYours
		}
		other := false
		for i := range t.Changes {
			other = other || mine(&t.Changes[i])
		}
		if !other {
			return PointYours
		}
	}
	if x.th.moving() || !t.Asleep() && x.c.ForgeBusy() {
		return PointMoving
	}
	return PointOpen
}

// goalRun is an owner-approved Run card behind a point, as the point reads it.
type goalRun struct {
	link GoalRunLink
	th   *GoalThread // nil: the thread is gone or left the workspace
	spec *ActionSpec // standing offer on the thread, if present
	run  *ActionRun  // live lastRunOf(th.T.Runs, link.Action, OnThread)
}

type runProofState int

const (
	runProofMissing  runProofState = iota
	runProofAwaiting               // spec present, never run yet -> PointYours
	runProofRunning                // live run currently running -> PointMoving
	runProofFailed                 // live run ended !OK -> re-opens point
	runProofOK                     // live run ended OK, or cold/trimmed fallback OkAt != nil
)

func (x goalRun) state() runProofState {
	// Live-check lastRunOf first: a failed re-run ALWAYS beats stale OkAt.
	if x.run != nil {
		switch {
		case x.run.Running:
			return runProofRunning
		case x.run.OK:
			return runProofOK
		default:
			return runProofFailed
		}
	}
	if x.spec != nil && x.spec.Request {
		return runProofAwaiting
	}
	// Cold/trimmed fallback only when no live run or standing unrun spec exists.
	if x.link.OkAt != nil {
		return runProofOK
	}
	return runProofMissing
}

func (g *Goal) runsOf(p *GoalPoint, env GoalEnv) []goalRun {
	var out []goalRun
	for _, l := range p.Runs {
		if l.Off || !slices.Contains(g.Threads, l.Thread) {
			continue
		}
		x := goalRun{link: l, th: g.member(env, l.Thread)}
		if x.th != nil {
			x.spec = findThreadOffer(x.th.T, l.Action)
			x.run = lastRunOf(x.th.T.Runs, l.Action, OnThread)
		}
		out = append(out, x)
	}
	return out
}

// linkedState is a point's state from its links alone, and the thread to
// open for it.
func (g *Goal) linkedState(p *GoalPoint, env GoalEnv) (PointState, string) {
	var yours, moving, newest string
	var at time.Time
	seen := func(id string, th *GoalThread) {
		if th != nil && (newest == "" || th.T.ActivityAt.After(at)) {
			newest, at = id, th.T.ActivityAt
		}
	}
	landed, allChanges := 0, true
	for _, x := range g.changesOf(p, env) {
		seen(x.link.Thread, x.th)
		switch {
		case x.landed():
			landed++
		case !x.dropped():
			allChanges = false
		}
		switch x.side(env.On) {
		case PointYours:
			yours = firstOf(yours, x.link.Thread)
		case PointMoving:
			moving = firstOf(moving, x.link.Thread)
		}
	}
	okRuns, allRunsOK := 0, true
	for _, x := range g.runsOf(p, env) {
		seen(x.link.Thread, x.th)
		switch x.state() {
		case runProofOK:
			okRuns++
		case runProofAwaiting:
			allRunsOK = false
			yours = firstOf(yours, x.link.Thread)
		case runProofRunning:
			allRunsOK = false
			moving = firstOf(moving, x.link.Thread)
		default:
			allRunsOK = false
			if x.th.yours() {
				yours = firstOf(yours, x.link.Thread)
			} else if x.th.moving() {
				moving = firstOf(moving, x.link.Thread)
			}
		}
	}
	works := false
	for _, id := range p.Threads {
		th := g.member(env, id)
		seen(id, th)
		if th.yours() {
			yours = firstOf(yours, id)
		}
		if th.moving() {
			works, moving = true, firstOf(moving, id)
		}
	}
	switch {
	case landed+okRuns > 0 && allChanges && allRunsOK && !works:
		return PointDone, newest
	case yours != "":
		return PointYours, yours
	case moving != "":
		return PointMoving, moving
	}
	return PointOpen, newest
}

// begun reports that something is linked to the point.
func (p *GoalPoint) begun() bool {
	return len(p.Threads) > 0 ||
		slices.ContainsFunc(p.Changes, func(l GoalLink) bool { return !l.Off }) ||
		slices.ContainsFunc(p.Runs, func(l GoalRunLink) bool { return !l.Off })
}

// progress is how much of the work behind a point landed/succeeded, and what
// keeps a point nobody works on from being done.
func (g *Goal) progress(p *GoalPoint, env GoalEnv) (landed, work int, missing string) {
	claimed, reverted, open := 0, 0, ""
	for _, x := range g.changesOf(p, env) {
		switch {
		case x.landed():
			landed++
			work++
		case x.c != nil && x.c.Phase == PhaseReverted:
			reverted++
			work++
		case x.dropped():
		default:
			work++
			if x.c != nil && x.c.Phase.Reached(PhaseLanded) {
				claimed++
			} else if x.c != nil {
				open = firstOf(open, x.c.Title)
			}
		}
	}
	runFailed, runPending, failedWhy := 0, 0, ""
	for _, x := range g.runsOf(p, env) {
		work++
		switch x.state() {
		case runProofOK:
			landed++
		case runProofFailed:
			runFailed++
			if x.spec != nil && x.spec.Why != "" {
				failedWhy = firstOf(failedWhy, x.spec.Why)
			}
		default:
			runPending++
		}
	}
	leftChanges := (work - len(g.runsOf(p, env))) - (landed - countOKRuns(g.runsOf(p, env))) - claimed - reverted
	switch {
	case !p.begun():
	case reverted > 0:
		missing = "A change behind it was reverted"
	case runFailed > 0 && failedWhy != "":
		missing = "Run failed: " + failedWhy
	case runFailed > 0:
		missing = "A linked run failed"
	case runPending > 0:
		missing = "A linked run has not succeeded"
	case leftChanges > 1:
		missing = fmt.Sprintf("%d changes have not landed", leftChanges)
	case leftChanges == 1 && open != "":
		missing = "Not landed: " + open
	case leftChanges == 1:
		missing = "1 change has not landed"
	case claimed > 0:
		missing = "The agent says it landed, but Fyr has seen no merge"
	case landed == 0:
		missing = "Its work ended, but no merged change is linked to it"
	}
	return landed, work, missing
}

func countOKRuns(rs []goalRun) int {
	n := 0
	for _, r := range rs {
		if r.state() == runProofOK {
			n++
		}
	}
	return n
}

// tickHolds reports that the owner's tick still stands: no change or run behind
// the point was opened/linked after it and is still open.
func (g *Goal) tickHolds(p *GoalPoint, env GoalEnv) bool {
	if p.TickedAt == nil {
		return false
	}
	if slices.ContainsFunc(g.changesOf(p, env), func(x goalChange) bool {
		return x.c != nil && x.c.CreatedAt.After(*p.TickedAt) && !x.landed() && !x.dropped()
	}) {
		return false
	}
	return !slices.ContainsFunc(g.runsOf(p, env), func(x goalRun) bool {
		return x.link.LinkedAt.After(*p.TickedAt) && x.state() != runProofOK
	})
}

// PointStates are the states of g's points in their order, and the thread to
// open for each.
func PointStates(g *Goal, env GoalEnv) ([]PointState, []string) {
	states, open := make([]PointState, len(g.Points)), make([]string, len(g.Points))
	rest := true // every point that is not a check is done
	for i := range g.Points {
		p := &g.Points[i]
		states[i], open[i] = g.linkedState(p, env)
		if !p.Check {
			rest = rest && states[i] == PointDone
		}
	}
	for i := range g.Points {
		p := &g.Points[i]
		switch {
		case !p.Check:
		case g.tickHolds(p, env):
			states[i] = PointDone
		case states[i] == PointDone:
			states[i] = PointYours // the work is done; the owner judges it
		case !p.begun():
			// A check with no work of its own waits for the rest of the goal.
			if rest && !slices.ContainsFunc(g.Threads, func(id string) bool { return env.look(id).moving() }) {
				states[i] = PointYours
			}
		}
	}
	return states, open
}

// ViewGoal is g as clients see it now.
func ViewGoal(g *Goal, env GoalEnv) GoalView {
	v := GoalView{Goal: *CloneGoal(g), Points: make([]GoalPointView, len(g.Points)), Section: SeenSec, ActivityAt: g.CreatedAt}
	states, open := PointStates(g, env)
	for i, p := range v.Goal.Points {
		v.Points[i] = GoalPointView{GoalPoint: p, State: states[i], Open: open[i], Begun: p.begun()}
		pv := &v.Points[i]
		if pv.Landed, pv.Work, pv.Missing = g.progress(&p, env); states[i] != PointOpen {
			pv.Missing = ""
		}
		switch {
		case states[i] == PointDone:
			v.Done++
		case states[i] == PointYours && p.Check:
			v.Needs.Check++
		}
	}
	if lead := env.look(g.Lead); lead != nil {
		v.ProjectID = lead.T.ProjectID
	}
	if v.ProjectID == "" && len(g.Projects) > 0 {
		v.ProjectID = g.Projects[0]
	}
	openWork := false
	for _, id := range g.Threads {
		th := env.look(id)
		if th == nil {
			continue
		}
		if th.T.ActivityAt.After(v.ActivityAt) {
			v.ActivityAt = th.T.ActivityAt
		}
		v.Unread = v.Unread || th.Att.State == Done
		if th.yours() {
			v.Needs.count(th, env.On)
		} else if th.moving() {
			v.Moving++
			if th.Att.State == Waiting {
				v.Waiting++
			}
		}
		openWork = openWork || th.moving() || th.yours() && th.Att.Group != GroupSettle || !NothingOpen(th.T)
	}
	v.Ready = g.FinishedAt == nil && len(g.Points) > 0 && v.Done == len(g.Points) && !openWork
	v.Offer = v.Ready && g.NotYet != goalPrint(g, env)
	switch {
	case v.Needs.sum() > 0 || v.Offer:
		v.Section = NeedsYou
	case v.Moving > 0 || (g.FinishedAt == nil && len(g.Threads) == 0):
		// An empty newly created open workspace stays in WorkingSec (never SeenSec/Finished).
		v.Section = WorkingSec
	}
	v.Still, v.Acts = goalStill(g, &v, env), goalActs(g, env)
	v.LiveSlot = workspaceLiveView(g, env)
	if tr := env.TryRuns[g.ID]; tr != nil {
		v.TryRun = CloneTryRun(tr)
	}
	return v
}

func sameSHA(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func workspaceLiveView(g *Goal, env GoalEnv) *WorkspaceLiveView {
	if g == nil || g.StackID == "" || env.LiveSlots == nil {
		return nil
	}
	slot := env.LiveSlots[g.StackID]
	if slot == nil || slot.WorkspaceID != g.ID {
		return nil
	}
	lv := &WorkspaceLiveView{
		StackID: slot.StackID,
		Heads:   maps.Clone(slot.Heads),
		At:      slot.At,
	}
	moved := 0
	for _, tid := range g.Threads {
		th := env.look(tid)
		if th == nil {
			continue
		}
		for i := range th.T.Changes {
			c := &th.T.Changes[i]
			if !c.Phase.InFlight() || c.IsDone() || c.Branch == "" {
				continue
			}
			cur := changeHead(c)
			ref := ChangeRef{Thread: tid, Change: c.ID}.String()
			if len(slot.BranchHeads) > 0 {
				rec, exists := slot.BranchHeads[ref]
				if !exists || (cur != "" && !sameSHA(cur, rec)) {
					moved++
				}
				continue
			}
			if cur == "" {
				continue
			}
			pid := workspaceChangeProjectID(th.T, c, env.Projects)
			if rec, ok := slot.Heads[pid]; ok && rec != "" && !sameSHA(cur, rec) {
				moved++
			}
		}
	}
	lv.MovedBranches = moved
	return lv
}

func workspaceChangeProjectID(t *Thread, c *Change, projects map[string]*Project) string {
	if projects != nil && c != nil && c.Workspace != nil && c.Workspace.Path != "" {
		if pid := MatchFolder(projects, c.Workspace.Path); pid != "" {
			return pid
		}
	}
	if t != nil {
		return t.ProjectID
	}
	return ""
}

// count adds th, which waits for the owner, under its move.
func (n *GoalNeeds) count(th *GoalThread, on func(string) bool) {
	switch {
	case th.Att.Group == GroupAnswer:
		n.Answer++
	case th.Att.Group == GroupSettle:
		n.Settle++
	case th.Att.Group == GroupUnblock:
		n.Unblock++
	case th.Att.Kind == ClaimRunRequest:
		n.Run++
	case th.Att.Kind == ClaimNeed, slices.ContainsFunc(ownerAsks(th.T, on), func(d Decision) bool { return d.Effect != nil && d.Effect.Action == FyrMerge }):
		n.Merge++
	default:
		n.Allow++
	}
}

// goalPrint is what the goal looks like for Not yet: its points with their
// states and links, its threads, and their last activity.
func goalPrint(g *Goal, env GoalEnv) string {
	h := fnv.New64a()
	states, _ := PointStates(g, env)
	for i := range g.Points {
		p := &g.Points[i]
		fmt.Fprintf(h, "%s|%s|%v|%s|%v|%v|%v\n", p.ID, p.Text, p.Check, states[i], p.Threads, len(g.changesOf(p, env)), len(g.runsOf(p, env)))
	}
	for _, id := range g.Threads {
		fmt.Fprint(h, id)
		if th := env.look(id); th != nil {
			fmt.Fprintf(h, "|%d", th.T.ActivityAt.UnixNano())
		}
		fmt.Fprintln(h)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// GoalLandings are the landed changes behind g's points that the record does
// not hold yet, by point: the host writes them down, so a point stays done
// after its thread forgot the change.
func GoalLandings(g *Goal, env GoalEnv, now time.Time) map[string][]GoalLink {
	var out map[string][]GoalLink
	for i := range g.Points {
		p := &g.Points[i]
		for _, x := range g.changesOf(p, env) {
			if x.c == nil || !x.landed() || x.link.LandedAt != nil {
				continue
			}
			at := now
			if x.c.LandedAt != nil {
				at = *x.c.LandedAt
			}
			x.link.LandedAt = &at
			if out == nil {
				out = map[string][]GoalLink{}
			}
			out[p.ID] = append(out[p.ID], x.link)
		}
	}
	return out
}

// GoalRunUpdates returns run links whose persisted OkAt differs from live
// observed ActionRun state: setting OkAt when a run passed, and clearing OkAt
// when a re-run failed so the point re-opens.
func GoalRunUpdates(g *Goal, env GoalEnv, now time.Time) map[string][]GoalRunLink {
	var out map[string][]GoalRunLink
	for i := range g.Points {
		p := &g.Points[i]
		for _, x := range g.runsOf(p, env) {
			if x.run == nil || x.run.Running {
				continue
			}
			switch {
			case x.run.OK && x.link.OkAt == nil:
				at := now
				if x.run.EndedAt != nil {
					at = *x.run.EndedAt
				} else if !x.run.At.IsZero() {
					at = x.run.At
				}
				l := x.link
				l.OkAt = &at
				if out == nil {
					out = map[string][]GoalRunLink{}
				}
				out[p.ID] = append(out[p.ID], l)
			case !x.run.OK && x.link.OkAt != nil:
				l := x.link
				l.OkAt = nil
				if out == nil {
					out = map[string][]GoalRunLink{}
				}
				out[p.ID] = append(out[p.ID], l)
			}
		}
	}
	return out
}

// GoalQuietUntil reports whether workspace g is quiet at now: only when EVERY
// project in g.Projects AND every open (unsettled, unarchived) member thread is
// quiet. Returns the earliest end time across those quiet stretches, or false
// if any is not quiet (or if g has neither projects nor open member threads).
func GoalQuietUntil(g *Goal, env GoalEnv, projectQuiet func(projectID string) (time.Time, bool)) (time.Time, bool) {
	if g == nil || projectQuiet == nil {
		return time.Time{}, false
	}
	var earliest time.Time
	checked := false
	check := func(pid string) bool {
		if pid == "" {
			return false
		}
		until, ok := projectQuiet(pid)
		if !ok {
			return false
		}
		if !checked || until.Before(earliest) {
			earliest = until
		}
		checked = true
		return true
	}
	for _, pid := range g.Projects {
		if !check(pid) {
			return time.Time{}, false
		}
	}
	for _, tid := range g.Threads {
		th := env.look(tid)
		if th == nil || th.T.Settle.At != nil || th.T.ArchivedAt != nil {
			continue
		}
		if !check(th.T.ProjectID) {
			return time.Time{}, false
		}
	}
	return earliest, checked
}

// GoalPriority returns the maximum priority across g.Projects (high > normal > low).
// An empty project list returns "" (normal).
func GoalPriority(g *Goal, resolve func(projectID string) ResolvedProject) string {
	if g == nil || len(g.Projects) == 0 || resolve == nil {
		return ""
	}
	best := -2
	for _, pid := range g.Projects {
		r := resolve(pid).Rank()
		if r > best {
			best = r
		}
	}
	switch {
	case best > 0:
		return PriorityHigh
	case best < 0:
		return PriorityLow
	default:
		return ""
	}
}

// GoalText is the workspace/goal live manifest as the agent's workspace (and
// goal alias) tool reads it.
func GoalText(g *Goal, self string, env GoalEnv) string {
	return WorkspaceText(g, self, env)
}

// WorkspaceText returns host-observed live facts for a workspace: projects,
// member threads, observed changes across all projects, and points (including
// linked Run cards with their why and command).
func WorkspaceText(g *Goal, self string, env GoalEnv) string {
	var b strings.Builder
	v := ViewGoal(g, env)
	fmt.Fprintf(&b, "workspace %q · %d of %d done", g.Title, v.Done, len(v.Points))
	if g.Lead == "" {
		b.WriteString(" · owner-led")
	}
	if g.FinishedAt != nil {
		b.WriteString(" · finished")
	}
	if g.StackID != "" {
		if st := env.Stacks[g.StackID]; st != nil {
			fmt.Fprintf(&b, "\nstack: %s (%s)", st.Name, st.ID)
		} else {
			fmt.Fprintf(&b, "\nstack: %s", g.StackID)
		}
		if v.LiveSlot != nil {
			fmt.Fprintf(&b, "\nliveSlot: live on this host (since %s)", v.LiveSlot.At.UTC().Format(time.RFC3339))
			if v.LiveSlot.MovedBranches == 1 {
				b.WriteString(" · 1 branch moved since last try")
			} else if v.LiveSlot.MovedBranches > 1 {
				fmt.Fprintf(&b, " · %d branches moved since last try", v.LiveSlot.MovedBranches)
			}
		} else if slot := env.LiveSlots[g.StackID]; slot != nil && slot.WorkspaceID != "" {
			fmt.Fprintf(&b, "\nliveSlot: held by workspace %s (since %s)", slot.WorkspaceID, slot.At.UTC().Format(time.RFC3339))
		}
	}
	if v.TryRun != nil {
		switch {
		case v.TryRun.Running:
			fmt.Fprintf(&b, "\nlastTry: %s running (started %s)", v.TryRun.Kind, v.TryRun.At.UTC().Format(time.RFC3339))
		case v.TryRun.OK:
			fmt.Fprintf(&b, "\nlastTry: %s ok (exit 0)", v.TryRun.Kind)
		default:
			fmt.Fprintf(&b, "\nlastTry: %s failed (exit %d)", v.TryRun.Kind, v.TryRun.Exit)
		}
	}
	if len(g.Projects) > 0 {
		b.WriteString("\nprojects:\n")
		for _, pid := range g.Projects {
			if p := env.Projects[pid]; p != nil {
				fmt.Fprintf(&b, "- %s (%s)", p.Name, p.ID)
				if p.Folder != "" {
					fmt.Fprintf(&b, ": %s", p.Folder)
				}
				b.WriteByte('\n')
			} else {
				fmt.Fprintf(&b, "- %s\n", pid)
			}
		}
	} else {
		b.WriteByte('\n')
	}
	b.WriteString("points:\n")
	if len(v.Points) == 0 {
		b.WriteString("  none\n")
	}
	for _, p := range v.Points {
		fmt.Fprintf(&b, "- %s %s: %s", p.ID, p.State, p.Text)
		if p.Check {
			b.WriteString(" (the owner's own check)")
		}
		if p.By == ByOwner {
			b.WriteString(" (the owner's words)")
		}
		if p.Work > 0 {
			fmt.Fprintf(&b, " · %d of %d done", p.Landed, p.Work)
		}
		if p.Missing != "" {
			fmt.Fprintf(&b, " · not done: %s", p.Missing)
		}
		for _, id := range p.Threads {
			fmt.Fprintf(&b, " · thread %s", id)
		}
		for _, l := range p.Changes {
			if !l.Off {
				fmt.Fprintf(&b, " · change %s/%s", l.Thread, l.Change)
			}
		}
		for _, x := range g.runsOf(&p.GoalPoint, env) {
			fmt.Fprintf(&b, " · run %s/%s (%s)", x.link.Thread, x.link.Action, runProofLabel(x.state()))
			if x.spec != nil {
				if x.spec.Why != "" {
					fmt.Fprintf(&b, " why=%q", x.spec.Why)
				}
				if x.spec.Command != "" {
					fmt.Fprintf(&b, " cmd=%q", x.spec.Command)
				}
			}
		}
		b.WriteByte('\n')
	}
	b.WriteString("threads:\n")
	if len(g.Threads) == 0 {
		b.WriteString("  none\n")
	}
	var changeLines []string
	for _, id := range g.Threads {
		th := env.look(id)
		if th == nil {
			continue
		}
		fmt.Fprintf(&b, "- %s %s: %s", id, th.Att.State, th.T.Title)
		if th.T.ProjectID != "" {
			if p := env.Projects[th.T.ProjectID]; p != nil {
				fmt.Fprintf(&b, " [project %s]", p.Name)
			} else {
				fmt.Fprintf(&b, " [project %s]", th.T.ProjectID)
			}
		}
		if id == g.Lead {
			b.WriteString(" (lead)")
		}
		if id == self {
			b.WriteString(" (this thread)")
		}
		b.WriteByte('\n')
		for i := range th.T.Changes {
			changeLines = append(changeLines, formatWorkspaceChange(id, th.T, &th.T.Changes[i], g.Deps, env.Projects))
		}
	}
	b.WriteString("changes:\n")
	if len(changeLines) == 0 {
		b.WriteString("  none\n")
	} else {
		for _, l := range changeLines {
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func runProofLabel(st runProofState) string {
	switch st {
	case runProofOK:
		return "passed"
	case runProofRunning:
		return string(TaskRunning)
	case runProofAwaiting:
		return "awaiting approval"
	case runProofFailed:
		return "failed"
	default:
		return "missing"
	}
}

func formatWorkspaceChange(threadID string, t *Thread, c *Change, deps []GoalDep, projects map[string]*Project) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("- %s/%s", threadID, c.ID))
	if proj := workspaceChangeProject(t, c, projects); proj != "" {
		parts = append(parts, "project="+proj)
	}
	if repo := RecordRepo(c); repo != "" {
		parts = append(parts, "repo="+repo)
	} else if repo := c.ForgeRepo(); repo != "" {
		parts = append(parts, "repo="+repo)
	}
	if c.Branch != "" {
		parts = append(parts, "branch="+c.Branch)
	}
	if c.Workspace != nil && c.Workspace.Path != "" {
		parts = append(parts, "worktree="+c.Workspace.Path)
	}
	if head := changeHead(c); head != "" {
		if len(head) > 12 {
			head = head[:12]
		}
		parts = append(parts, "head="+head)
	}
	if len(c.Revisions) > 0 {
		if sum := c.Revisions[len(c.Revisions)-1].Summary; sum != "" {
			parts = append(parts, "ahead="+sum)
		}
	}
	if k := condition(c, CondClean); k != nil && k.Status == CondPending {
		if k.Reason != "" {
			parts = append(parts, "dirty="+k.Reason)
		} else {
			parts = append(parts, "dirty=true")
		}
	}
	if k := condition(c, CondPushed); k != nil && k.Status == CondPending && k.Reason != "" {
		parts = append(parts, "unpushed="+k.Reason)
	}
	parts = append(parts, "phase="+openPhase(c, AtRest(t, c)))
	if u := c.ForgeURL(); u != "" {
		parts = append(parts, "pr="+u)
	}
	if k := condition(c, CondChecks); k != nil {
		ch := "checks=" + string(k.Status)
		if k.Reason != "" {
			ch += "(" + k.Reason + ")"
		}
		parts = append(parts, ch)
	}
	if w := heldText(t, c); w != "" {
		parts = append(parts, "mergeAsk=held("+w+")")
	}
	var afters []string
	for _, d := range deps {
		if d.From.Thread == threadID && d.From.Change == c.ID {
			afters = append(afters, d.After.String())
		}
	}
	if len(afters) > 0 {
		parts = append(parts, "after=["+strings.Join(afters, ",")+"]")
	}
	if k := condition(c, CondAfter); k != nil {
		af := "afterStatus=" + string(k.Status)
		if k.Reason != "" {
			af += "(" + k.Reason + ")"
		}
		parts = append(parts, af)
	}
	return strings.Join(parts, " · ")
}

// ChangeLandedFact builds a DepLandedFact when c has observed-landed and its
// landed commit SHA is ready. Squash-merge safe: for forge PRs (c.HasForgeItem()),
// waits until c.ForgeMerged() && MergeSHA != ""; falls back to RecordHead(c)
// only when !c.HasForgeItem().
func ChangeLandedFact(threadID string, t *Thread, c *Change, projects map[string]*Project, now time.Time) (DepLandedFact, bool) {
	if c == nil || !changeObservedLanded(c) {
		return DepLandedFact{}, false
	}
	var sha, repo string
	if c.HasForgeItem() {
		if !c.ForgeMerged() {
			return DepLandedFact{}, false
		}
		sha, repo = c.LandedCommit()
		if sha == "" {
			return DepLandedFact{}, false
		}
	} else {
		sha = RecordHead(c)
		repo = RecordRepo(c)
	}
	at := now
	if c.LandedAt != nil {
		at = *c.LandedAt
	}
	if repo == "" {
		repo = RecordRepo(c)
	}
	return DepLandedFact{
		Thread:   threadID,
		Change:   c.ID,
		Project:  workspaceChangeProject(t, c, projects),
		Repo:     repo,
		PRURL:    c.ForgeURL(),
		PRNumber: c.ForgeNumber(),
		MergeSHA: sha,
		At:       at,
	}, true
}

// depChangeLabel returns an owner-readable name for an upstream change
// (e.g. "acme-wm #108" or "acme-wm (feat/proto)").
func depChangeLabel(up ChangeRef, upTh *GoalThread, upC *Change, projects map[string]*Project) string {
	var t *Thread
	if upTh != nil {
		t = upTh.T
	}
	proj := workspaceChangeProject(t, upC, projects)
	if upC != nil {
		if n := upC.ForgeNumber(); n > 0 {
			if proj != "" {
				return fmt.Sprintf("%s #%d", proj, n)
			}
			if repo := upC.ForgeRepo(); repo != "" {
				return fmt.Sprintf("%s #%d", repo, n)
			}
			return fmt.Sprintf("PR #%d", n)
		}
		name := upC.Title
		if name == "" {
			name = upC.Branch
		}
		if name != "" {
			if proj != "" {
				return fmt.Sprintf("%s (%s)", proj, name)
			}
			return name
		}
	}
	return up.String()
}

// GoalAfterUpdates computes host-projected aggregate transitive CondAfter
// Inputs for every From change in an open workspace g whose observed CondAfter
// differs from the computed aggregate. Zero fan-in clobbering, transitive
// closure (A -> B -> C), observed-landing predicate only, and idempotent.
func GoalAfterUpdates(g *Goal, env GoalEnv) []Input {
	if g == nil || g.FinishedAt != nil || len(g.Deps) == 0 {
		return nil
	}
	adj := map[ChangeRef][]ChangeRef{}
	var froms []ChangeRef
	seenFrom := map[ChangeRef]bool{}
	for _, d := range g.Deps {
		adj[d.From] = append(adj[d.From], d.After)
		if !seenFrom[d.From] {
			seenFrom[d.From] = true
			froms = append(froms, d.From)
		}
	}
	slices.SortFunc(froms, func(a, b ChangeRef) int {
		if c := strings.Compare(a.Thread, b.Thread); c != 0 {
			return c
		}
		return strings.Compare(a.Change, b.Change)
	})

	var out []Input
	for _, from := range froms {
		fromTh := g.member(env, from.Thread)
		if fromTh == nil {
			continue
		}
		fromC := changeByID(fromTh.T, from.Change)
		if fromC == nil || !fromC.Phase.InFlight() || fromC.IsDone() {
			continue
		}
		// Walk transitively over all ancestors of from.
		visited := map[ChangeRef]bool{from: true}
		queue := append([]ChangeRef(nil), adj[from]...)
		var failed, pending []string
		for len(queue) > 0 {
			up := queue[0]
			queue = queue[1:]
			if visited[up] {
				continue
			}
			visited[up] = true
			for _, next := range adj[up] {
				if !visited[next] {
					queue = append(queue, next)
				}
			}
			upTh := g.member(env, up.Thread)
			var upC *Change
			if upTh != nil {
				upC = changeByID(upTh.T, up.Change)
			}
			label := depChangeLabel(up, upTh, upC, env.Projects)
			switch {
			case upTh == nil || upC == nil:
				failed = append(failed, fmt.Sprintf("Upstream %s was closed/reverted", label))
			case upC.Phase == PhaseAbandoned || upC.Phase == PhaseReverted || upC.ForgeClosed():
				failed = append(failed, fmt.Sprintf("Upstream %s was closed/reverted", label))
			case !changeObservedLanded(upC):
				pending = append(pending, label)
			}
		}
		var status CondStatus
		var reason string
		switch {
		case len(failed) > 0:
			status, reason = CondFail, failed[0]
		case len(pending) > 0:
			status = CondPending
			if len(pending) == 1 {
				reason = "Waiting for " + pending[0]
			} else {
				reason = fmt.Sprintf("Waiting for %s (+%d more)", pending[0], len(pending)-1)
			}
		default:
			status, reason = CondOK, ""
		}
		if k := condition(fromC, CondAfter); k != nil && k.Source == ByObserved && k.Status == status && k.Reason == reason {
			continue
		}
		out = append(out, Input{
			Source: Observer(ObsHost),
			Kind:   KindAfterObserved,
			Thread: from.Thread,
			Args:   AfterObservedArgs{Change: from.Change, Status: status, Reason: reason},
		})
	}
	return out
}

// GoalDepLandings computes host-projected KindDepLanded Inputs for an open
// workspace g by scanning BOTH g.Deps AND active sibling watch {kind: "changeLanded"}
// rules on every member thread. Squash-merge safe and idempotent.
func GoalDepLandings(g *Goal, env GoalEnv, now time.Time) []Input {
	if g == nil || g.FinishedAt != nil {
		return nil
	}
	type pair struct {
		target string
		up     ChangeRef
	}
	seen := map[pair]bool{}
	var pairs []pair
	add := func(target string, up ChangeRef) {
		if target == "" || up.Thread == "" || up.Change == "" {
			return
		}
		p := pair{target: target, up: up}
		if !seen[p] {
			seen[p] = true
			pairs = append(pairs, p)
		}
	}
	for _, d := range g.Deps {
		add(d.From.Thread, d.After)
	}
	for _, mid := range g.Threads {
		th := g.member(env, mid)
		if th == nil {
			continue
		}
		for _, r := range th.T.Rules {
			r.When.walk(func(w When) bool {
				if w.Kind == WhenDepLanded {
					if upTh, upCh, ok := strings.Cut(w.Change, "/"); ok {
						add(mid, ChangeRef{Thread: upTh, Change: upCh})
					}
				}
				return false
			})
		}
	}
	var out []Input
	for _, p := range pairs {
		targetTh := g.member(env, p.target)
		upTh := g.member(env, p.up.Thread)
		if targetTh == nil || upTh == nil {
			continue
		}
		upC := changeByID(upTh.T, p.up.Change)
		fact, ok := ChangeLandedFact(p.up.Thread, upTh.T, upC, env.Projects, now)
		if !ok {
			continue
		}
		if cur, exists := targetTh.T.DepLanded[p.up.String()]; exists && cur == fact {
			continue
		}
		out = append(out, Input{
			Source: Observer(ObsHost),
			Kind:   KindDepLanded,
			Thread: p.target,
			Args:   fact,
		})
	}
	return out
}

func workspaceChangeProject(t *Thread, c *Change, projects map[string]*Project) string {
	if projects == nil {
		if t != nil {
			return t.ProjectID
		}
		return ""
	}
	if c != nil && c.Workspace != nil && c.Workspace.Path != "" {
		if pid := MatchFolder(projects, c.Workspace.Path); pid != "" && projects[pid] != nil {
			return projects[pid].Name
		}
	}
	if t != nil && t.ProjectID != "" {
		if p := projects[t.ProjectID]; p != nil {
			return p.Name
		}
		return t.ProjectID
	}
	return ""
}
