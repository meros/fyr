package core

import (
	"fmt"
	"hash/fnv"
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
}

// goalChange is a change behind a point, as the point reads it.
type goalChange struct {
	link GoalLink
	th   *GoalThread // nil: the thread is gone or left the goal
	c    *Change     // nil: the thread no longer keeps it
}

// landed is a fact: GitHub or git showed it, or the host saw it land before
// the thread forgot the change. An agent's report that its change landed
// does not count.
func (x goalChange) landed() bool {
	if x.c == nil {
		return x.link.LandedAt != nil
	}
	return x.c.Phase.Reached(PhaseLanded) && (x.c.PhaseBy != ByAgent || x.c.ForgeMerged())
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
	landed, all := 0, true
	for _, x := range g.changesOf(p, env) {
		seen(x.link.Thread, x.th)
		switch {
		case x.landed():
			landed++
		case !x.dropped():
			all = false
		}
		switch x.side(env.On) {
		case PointYours:
			yours = firstOf(yours, x.link.Thread)
		case PointMoving:
			moving = firstOf(moving, x.link.Thread)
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
	case landed > 0 && all && !works:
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
	return len(p.Threads) > 0 || slices.ContainsFunc(p.Changes, func(l GoalLink) bool { return !l.Off })
}

// progress is how much of the work behind a point landed, and what keeps a
// point nobody works on from being done.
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
	left := work - landed - claimed - reverted
	switch {
	case !p.begun():
	case reverted > 0:
		missing = "A change behind it was reverted"
	case left > 1:
		missing = fmt.Sprintf("%d changes have not landed", left)
	case left == 1 && open != "":
		missing = "Not landed: " + open
	case left == 1:
		missing = "1 change has not landed"
	case claimed > 0:
		missing = "The agent says it landed, but Fyr has seen no merge"
	case landed == 0:
		missing = "Its work ended, but no merged change is linked to it"
	}
	return landed, work, missing
}

// tickHolds reports that the owner's tick still stands: no change behind the
// point was opened after it and is still open.
func (g *Goal) tickHolds(p *GoalPoint, env GoalEnv) bool {
	return p.TickedAt != nil && !slices.ContainsFunc(g.changesOf(p, env), func(x goalChange) bool {
		return x.c != nil && x.c.CreatedAt.After(*p.TickedAt) && !x.landed() && !x.dropped()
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
		case len(p.Threads) == 0 && !slices.ContainsFunc(p.Changes, func(l GoalLink) bool { return !l.Off }):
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
	case v.Moving > 0:
		v.Section = WorkingSec
	}
	v.Still, v.Acts = goalStill(g, &v, env), goalActs(g, env)
	return v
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
		fmt.Fprintf(h, "%s|%s|%v|%s|%v|%v\n", p.ID, p.Text, p.Check, states[i], p.Threads, len(g.changesOf(p, env)))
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

// GoalText is the goal as the agent's goal tool reads it.
func GoalText(g *Goal, self string, env GoalEnv) string {
	var b strings.Builder
	v := ViewGoal(g, env)
	fmt.Fprintf(&b, "goal %q · %d of %d done", g.Title, v.Done, len(v.Points))
	if g.FinishedAt != nil {
		b.WriteString(" · finished")
	}
	b.WriteString("\npoints:\n")
	if len(v.Points) == 0 {
		b.WriteString("  none yet\n")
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
			fmt.Fprintf(&b, " · %d of %d changes landed", p.Landed, p.Work)
		}
		if p.Missing != "" {
			fmt.Fprintf(&b, " · not done: %s", p.Missing)
		}
		for _, id := range p.Threads {
			fmt.Fprintf(&b, " · thread %s", id)
		}
		for _, l := range p.Changes {
			if !l.Off {
				fmt.Fprintf(&b, " · change %s of %s", l.Change, l.Thread)
			}
		}
		b.WriteString("\n")
	}
	b.WriteString("threads:\n")
	for _, id := range g.Threads {
		th := env.look(id)
		if th == nil {
			continue
		}
		fmt.Fprintf(&b, "- %s %s: %s", id, th.Att.State, th.T.Title)
		if id == g.Lead {
			b.WriteString(" (lead)")
		}
		if id == self {
			b.WriteString(" (this thread)")
		}
		b.WriteString("\n")
	}
	return b.String()
}
