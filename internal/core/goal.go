package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Goals (SPEC 3.19): a level above threads. A goal is the
// owner's: a title, a lead thread, the threads that work on it and its
// points, "done when". It is a record of the host its threads live on. What
// a point is at is worked out from facts each time it is read (goalview.go)
// and never stored.

// Goal is the record (evolving into Workspace per decision 0054).
type Goal struct {
	ID    string `json:"id"` // "goal_<16 hex>"
	Title string `json:"title"`
	// TitleBy is who wrote the title: ByOwner, ByAgent, or "" for one Fyr
	// took from the first message.
	TitleBy string `json:"titleBy,omitempty"`
	// Projects are the ordered host project IDs in scope for this workspace.
	Projects []string `json:"projects,omitempty"`
	// StackID is the optional Stack reference (populated in Phase 5).
	StackID string `json:"stackId,omitempty"`
	// Lead is the optional thread that leads the workspace and that the page's
	// composer writes to; "" means owner-led. Never auto-promoted.
	Lead string `json:"lead,omitempty"`
	// Threads are the members in the order they joined (0 or more allowed). A
	// thread is in at most one workspace that is not finished (ReduceGoal keeps it).
	Threads []string    `json:"threads"`
	Points  []GoalPoint `json:"points"`
	// Removed are the points taken away last, newest last, for the undo; an
	// agent cannot write one of them again.
	Removed []GoalPoint `json:"removed,omitempty"`
	// Deps are enforced cross-thread/cross-repo dependencies (decision 0054):
	// From cannot merge until After reaches observed PhaseLanded.
	Deps      []GoalDep `json:"deps,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// FinishedAt: the owner finished the goal. A finished goal groups
	// nothing.
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	// NotYet is what the goal looked like when the owner said Not yet to
	// finishing it (goalPrint): it is offered again only once that moved.
	NotYet string `json:"notYet,omitempty"`
	// Rules are what Fyr may do alone in the goal.
	Rules GoalRules `json:"rules,omitzero"`
	// UnlinkedTold is when the lead was told which points no fact can close: once per goal.
	UnlinkedTold *time.Time `json:"unlinkedTold,omitempty"`
}

// GoalPoint is one "done when" line.
type GoalPoint struct {
	ID   string `json:"id"` // "p1", unique in its goal and never used again
	Text string `json:"text"`
	// By is who wrote the text last: the owner's is kept against an agent's.
	By string `json:"by"`
	// Check: the owner's own check, done only by their tick.
	Check    bool       `json:"check,omitempty"`
	TickedAt *time.Time `json:"tickedAt,omitempty"`
	// Changes, Runs and Threads are the work behind the point.
	Changes []GoalLink    `json:"changes,omitempty"`
	Runs    []GoalRunLink `json:"runs,omitempty"`
	Threads []string      `json:"threads,omitempty"`
}

// GoalRunLink links a point to an owner-approved Run card (ActionSpec.Request == true).
// Keyed by (Thread, Action) matching core.ActionRun.
type GoalRunLink struct {
	Thread   string     `json:"thread"`
	Action   string     `json:"action"` // e.g. "run-1"
	LinkedAt time.Time  `json:"linkedAt"`
	OkAt     *time.Time `json:"okAt,omitempty"` // fallback once ActionRun is trimmed/cold
	Off      bool       `json:"off,omitempty"`
}

// same reports a link to the same Run card.
func (l GoalRunLink) same(o GoalRunLink) bool { return l.Thread == o.Thread && l.Action == o.Action }

// ChangeRef uniquely addresses a change inside a workspace (never bare
// ChangeID, which hashes key alone; decision 0054).
type ChangeRef struct {
	Thread string `json:"thread"`
	Change string `json:"change"`
}

// String returns the canonical "<thread>/<change>" form, or "" if incomplete.
func (r ChangeRef) String() string {
	if r.Thread == "" || r.Change == "" {
		return ""
	}
	return r.Thread + "/" + r.Change
}

// GoalDep means From cannot merge until After reaches observed PhaseLanded.
type GoalDep struct {
	From  ChangeRef `json:"from"`
	After ChangeRef `json:"after"`
}

// GoalLink names a change of a member thread. LandedAt is when the host saw
// it land: the thread forgets an ended change after a month, the goal does
// not.
type GoalLink struct {
	Thread   string     `json:"thread"`
	Change   string     `json:"change"`
	LandedAt *time.Time `json:"landedAt,omitempty"`
	// Off: the owner took the change off the point. The link stays, so the
	// change does not come back with its thread.
	Off bool `json:"off,omitempty"`
}

const (
	maxGoalTitle   = 80
	maxPointText   = 200
	MaxGoalPoints  = 20
	maxGoalRemoved = 20
)

// The Input kinds of a goal.
const (
	KindGoalCreate  = "goal.create"  // owner: {title, lead, threads}
	KindGoalUpdate  = "goal.update"  // owner, agent: {id, title?, lead?}
	KindGoalPoints  = "goal.points"  // owner, agent: {id, points: [{id?, text?, check?, remove?, restore?}]}
	KindGoalLink    = "goal.link"    // owner, agent: {id, point, thread?, change?, off?}
	KindGoalDep     = "goal.dep"     // owner, agent: {id, fromThread, fromChange, afterThread, afterChange, remove?}
	KindGoalTick    = "goal.tick"    // owner: {id, point, on}
	KindGoalThreads = "goal.threads" // owner: {id, add?, remove?}
	KindGoalFinish  = "goal.finish"  // owner: {id}
	KindGoalReopen  = "goal.reopen"  // owner: {id}
	KindGoalNotYet  = "goal.notYet"  // owner: {id}
	KindGoalDelete  = "goal.delete"  // owner: {id}
	// The host's own: a goal for a thread about to start, a thread a member
	// starts, and the changes it saw land.
	KindGoalStart  = "goal.start"
	KindGoalJoin   = "goal.join"
	KindGoalLanded = "goal.landed"
	// KindGoalUnlinked tells the lead which points no fact can close.
	KindGoalUnlinked = "goal.unlinked"
	// KindGoalTold tells a thread's agent about its goal.
	KindGoalTold = "goal.told"
	// KindGoalNoOffer ends the offer to make a thread a goal.
	KindGoalNoOffer = "thread.noGoalOffer"
	// KindAfterObserved writes or clears host-projected CondAfter on a change (decision 0054).
	KindAfterObserved = "workspace.after"
	// KindDepLanded persists an observed upstream workspace landing on a downstream thread (decision 0054).
	KindDepLanded = "workspace.depLanded"
)

// AfterObservedArgs sets or clears host-projected CondAfter on a thread's change.
type AfterObservedArgs struct {
	Change string     `json:"change"`
	Status CondStatus `json:"status,omitempty"`
	Reason string     `json:"reason,omitempty"`
	Clear  bool       `json:"clear,omitempty"`
}

// GoalStartArgs is goal.start's.
type GoalStartArgs struct {
	Lead     string
	Title    string
	Projects []string
	StackID  string
}

// GoalJoinArgs is goal.join's: Point is the point the new thread works on,
// or "". AsLead joins the new thread as the workspace's lead.
type GoalJoinArgs struct {
	Goal, Thread, Point string
	AsLead              bool
	// Undo takes a thread out again whose start failed.
	Undo bool
}

// GoalLandedArgs is goal.landed's: the landed changes and synced run proofs behind each point.
type GoalLandedArgs struct {
	Goal   string
	Landed map[string][]GoalLink
	Runs   map[string][]GoalRunLink
}

// GoalUnlinkedArgs is goal.unlinked's: the points GoalUnlinked named.
type GoalUnlinkedArgs struct {
	Goal   string
	Points []string
}

// GoalToldArgs is goal.told's: a line for the agent, whether it starts a turn,
// and an optional coalescing key (default "goal").
type GoalToldArgs struct {
	What string
	Wake bool
	Key  string
}

// PointArg is one item of goal.points: without an id it adds a point.
type PointArg struct {
	ID      string  `json:"id,omitempty"`
	Text    *string `json:"text,omitempty"`
	Check   *bool   `json:"check,omitempty"`
	Remove  bool    `json:"remove,omitempty"`
	Restore bool    `json:"restore,omitempty"`
}

// GoalEnv is what a goal's reduce reads beside the goals.
type GoalEnv struct {
	// Look is a thread of the host as a goal reads it, nil for none.
	Look func(id string) *GoalThread
	// On is the auto-merge setting (see ComputeWith).
	On func(repo string) bool
	// Projects are the host's projects by id (optional).
	Projects map[string]*Project
	// Stacks are the host's stacks by id (optional).
	Stacks map[string]*Stack
	// LiveSlots are the host's active live slots by stack id (optional).
	LiveSlots map[string]*HostLiveSlot
	// TryRuns are the live or last Try/Rollback runs by workspace id (optional).
	TryRuns map[string]*WorkspaceTryRun
	// goals are the host's goals, set by ReduceGoal.
	goals map[string]*Goal
}

func (env GoalEnv) look(id string) *GoalThread {
	if env.Look == nil || id == "" {
		return nil
	}
	return env.Look(id)
}

// NewGoalID returns a new goal id.
func NewGoalID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "goal_" + hex.EncodeToString(b)
}

// CloneGoal is a copy that shares nothing with g.
func CloneGoal(g *Goal) *Goal {
	if g == nil {
		return nil
	}
	c := *g
	c.Projects = slices.Clone(g.Projects)
	c.Threads = slices.Clone(g.Threads)
	c.Points = clonePoints(g.Points)
	c.Removed = clonePoints(g.Removed)
	c.Deps = slices.Clone(g.Deps)
	return &c
}

func clonePoints(ps []GoalPoint) []GoalPoint {
	out := slices.Clone(ps)
	for i := range out {
		out[i].Changes, out[i].Runs, out[i].Threads = slices.Clone(out[i].Changes), slices.Clone(out[i].Runs), slices.Clone(out[i].Threads)
	}
	return out
}

// PruneGoalProject returns clones of every goal whose Projects list contained
// projectID, with projectID removed and UpdatedAt set to now.
func PruneGoalProject(gs map[string]*Goal, projectID string, now time.Time) map[string]*Goal {
	if projectID == "" {
		return nil
	}
	var wrote map[string]*Goal
	for id, g := range gs {
		if !slices.Contains(g.Projects, projectID) {
			continue
		}
		c := CloneGoal(g)
		c.Projects = slices.DeleteFunc(c.Projects, func(p string) bool { return p == projectID })
		if len(c.Projects) == 0 {
			c.Projects = nil
		}
		c.UpdatedAt = now
		if wrote == nil {
			wrote = map[string]*Goal{}
		}
		wrote[id] = c
	}
	return wrote
}

// PruneGoalStack returns clones of every goal whose StackID equals stackID,
// with StackID cleared and UpdatedAt set to now.
func PruneGoalStack(gs map[string]*Goal, stackID string, now time.Time) map[string]*Goal {
	if stackID == "" {
		return nil
	}
	var wrote map[string]*Goal
	for id, g := range gs {
		if g.StackID != stackID {
			continue
		}
		c := CloneGoal(g)
		c.StackID = ""
		c.UpdatedAt = now
		if wrote == nil {
			wrote = map[string]*Goal{}
		}
		wrote[id] = c
	}
	return wrote
}

// Point is the goal's point with this id, or nil.
func (g *Goal) Point(id string) *GoalPoint {
	for i := range g.Points {
		if g.Points[i].ID == id {
			return &g.Points[i]
		}
	}
	return nil
}

// GoalOf is the goal thread is in, or nil: finished goals group nothing.
func GoalOf(gs map[string]*Goal, thread string) *Goal {
	for _, g := range gs {
		if g.FinishedAt == nil && slices.Contains(g.Threads, thread) {
			return g
		}
	}
	return nil
}

// ReduceGoal applies one Input of a goal kind: fresh for a kind that makes
// one, else the goal it names. wrote are the goals it changed by id, nil for
// one it deleted; a thread that joins a goal leaves the one it was in, so
// there may be several. It is pure.
func ReduceGoal(gs map[string]*Goal, env GoalEnv, fresh *Goal, in Input, now time.Time) (wrote map[string]*Goal, res Result, err error) {
	k, err := kindOf(in, RecGoal)
	if err != nil {
		return nil, Result{}, err
	}
	cur := fresh
	if !k.Makes {
		id := goalIDOf(in)
		if cur = gs[id]; cur == nil {
			return nil, Result{}, reject(RejectNotFound, "no goal %s", id)
		}
	}
	g, id := CloneGoal(cur), cur.ID
	env.goals = gs
	res, err = k.Reduce(Rec{G: g, GoalEnv: env}, in, now)
	if err != nil {
		return nil, Result{}, asRejection(err)
	}
	if g.ID == "" { // the reduce emptied it: deleted
		return map[string]*Goal{id: nil}, res, nil
	}
	wrote = map[string]*Goal{}
	if g.FinishedAt == nil {
		for _, oid := range slices.Sorted(maps.Keys(gs)) {
			o := gs[oid]
			if oid == id || o.FinishedAt != nil || !slices.ContainsFunc(o.Threads, func(t string) bool { return slices.Contains(g.Threads, t) }) {
				continue
			}
			o = CloneGoal(o)
			var left []string
			for _, t := range o.Threads {
				if slices.Contains(g.Threads, t) {
					left = append(left, t)
				}
			}
			o.Threads = slices.DeleteFunc(o.Threads, func(t string) bool { return slices.Contains(g.Threads, t) })
			if o.Threads == nil {
				o.Threads = []string{}
			}
			// Never auto-promote Threads[0] to Lead: leaving/moving Lead makes it owner-led.
			if o.Lead != "" && !slices.Contains(o.Threads, o.Lead) {
				o.Lead = ""
			}
			res.Follow = append(res.Follow, pruneDepsForThreads(o, left)...)
			o.UpdatedAt = now
			wrote[oid] = o
		}
	}
	if sameGoal(cur, g) && !k.Makes && len(wrote) == 0 {
		return wrote, res, nil
	}
	g.UpdatedAt = now
	wrote[id] = g
	return wrote, res, nil
}

func sameGoal(a, b *Goal) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func goalIDOf(in Input) string {
	switch a := in.Args.(type) {
	case GoalJoinArgs:
		return a.Goal
	case GoalLandedArgs:
		return a.Goal
	case GoalUnlinkedArgs:
		return a.Goal
	}
	return mapArgs(in).Str("id")
}

func init() {
	both := []string{ByOwner, ByAgent}
	for _, k := range []*InputKind{
		{Name: KindGoalCreate, Makes: true, From: ownerOnly, Reduce: reduceGoalCreate},
		{Name: KindGoalUpdate, From: both, Reduce: reduceGoalUpdate},
		{Name: KindGoalPoints, From: both, Reduce: reduceGoalPoints},
		{Name: KindGoalLink, From: both, Reduce: reduceGoalLink},
		{Name: KindGoalDep, From: both, Reduce: reduceGoalDep},
		{Name: KindGoalTick, From: ownerOnly, Reduce: reduceGoalTick},
		{Name: KindGoalThreads, From: ownerOnly, Reduce: reduceGoalThreads},
		{Name: KindGoalFinish, From: ownerOnly, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			res := goalDone(r.G, in, nil)
			if r.G.FinishedAt == nil {
				r.G.FinishedAt = &now
				r.G.Rules = GoalRules{} // finishing ends them
				res.Follow = append(res.Follow, clearAllAfterInputs(r.G.Deps)...)
			}
			return res, nil
		}},
		{Name: KindGoalReopen, From: ownerOnly, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
			g := r.G
			// A thread that joined another goal since stays there.
			g.Threads = slices.DeleteFunc(g.Threads, func(t string) bool {
				o := GoalOf(r.GoalEnv.goals, t)
				return o != nil && o.ID != g.ID
			})
			if g.Threads == nil {
				g.Threads = []string{}
			}
			// Never auto-promote Threads[0] to Lead on reopen.
			if g.Lead != "" && !slices.Contains(g.Threads, g.Lead) {
				g.Lead = ""
			}
			g.FinishedAt, g.NotYet = nil, ""
			return goalDone(r.G, in, nil), nil
		}},
		{Name: KindGoalNotYet, From: ownerOnly, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
			r.G.NotYet = goalPrint(r.G, r.GoalEnv)
			return goalDone(r.G, in, nil), nil
		}},
		{Name: KindGoalDelete, From: ownerOnly, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
			res := goalDone(r.G, in, map[string]any{"title": r.G.Title})
			res.Follow = append(res.Follow, clearAllAfterInputs(r.G.Deps)...)
			*r.G = Goal{}
			return res, nil
		}},
		{Name: KindGoalStart, Makes: true, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[GoalStartArgs](in)
			if err != nil {
				return Result{}, err
			}
			g := r.G
			threads := []string{}
			if a.Lead != "" {
				threads = []string{a.Lead}
			}
			projs := union(nil, a.Projects)
			stackID := strings.TrimSpace(a.StackID)
			if stackID != "" && r.GoalEnv.Stacks != nil {
				st := r.GoalEnv.Stacks[stackID]
				if st == nil {
					return Result{}, reject(RejectNotFound, "no stack %q", stackID)
				}
				if len(projs) == 0 {
					projs = union(nil, st.ProjectIDs())
				}
			}
			if err := validateGoalProjects(projs, r.GoalEnv); err != nil {
				return Result{}, err
			}
			g.Title, g.Lead, g.Threads, g.Points, g.CreatedAt = goalTitle(a.Title), a.Lead, threads, []GoalPoint{}, now
			g.Projects, g.StackID = projs, stackID
			return goalDone(g, in, nil), nil
		}},
		{Name: KindGoalJoin, From: observed, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
			a, err := argsOf[GoalJoinArgs](in)
			if err != nil {
				return Result{}, err
			}
			if a.Undo {
				gone := func(t string) bool { return t == a.Thread }
				r.G.Threads = slices.DeleteFunc(r.G.Threads, gone)
				if r.G.Threads == nil {
					r.G.Threads = []string{}
				}
				if a.AsLead && r.G.Lead == a.Thread {
					r.G.Lead = ""
				}
				for i := range r.G.Points {
					r.G.Points[i].Threads = slices.DeleteFunc(r.G.Points[i].Threads, gone)
				}
				return Result{Follow: pruneDepsForThreads(r.G, []string{a.Thread})}, nil
			}
			if r.G.FinishedAt != nil {
				return Result{}, reject(RejectConflict, "the goal %q is finished", r.G.Title)
			}
			if a.AsLead {
				if r.G.Lead != "" && r.G.Lead != a.Thread {
					return Result{}, reject(RejectConflict, "the workspace %q already has a lead", r.G.Title)
				}
				r.G.Lead = a.Thread
			}
			if a.Point != "" {
				p := r.G.Point(a.Point)
				if p == nil {
					return Result{}, reject(RejectNotFound, "no point %q in the goal %q", a.Point, r.G.Title)
				}
				p.Threads, p.TickedAt = union(p.Threads, []string{a.Thread}), nil
			}
			r.G.Threads = union(r.G.Threads, []string{a.Thread})
			return goalDone(r.G, in, map[string]any{"thread": a.Thread, "point": a.Point, "asLead": a.AsLead}), nil
		}},
		{Name: KindGoalLanded, From: observed, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
			a, err := argsOf[GoalLandedArgs](in)
			if err != nil {
				return Result{}, err
			}
			for i := range r.G.Points {
				p := &r.G.Points[i]
				for _, l := range a.Landed[p.ID] {
					if j := slices.IndexFunc(p.Changes, l.same); j >= 0 {
						if !p.Changes[j].Off {
							p.Changes[j].LandedAt = l.LandedAt
						}
					} else {
						p.Changes = append(p.Changes, l)
					}
				}
				for _, l := range a.Runs[p.ID] {
					if j := slices.IndexFunc(p.Runs, l.same); j >= 0 && !p.Runs[j].Off {
						p.Runs[j].OkAt = l.OkAt
					}
				}
			}
			return Result{}, nil
		}},
		{Name: KindGoalUnlinked, From: observed, Reduce: reduceGoalUnlinked},
	} {
		k.On = RecGoal
		RegisterKind(k)
	}
	RegisterKind(&InputKind{Name: KindGoalTold, From: observed, Untouched: true, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
		_, err := argsOf[GoalToldArgs](in)
		return Result{}, err
	}})
	RegisterKind(&InputKind{Name: KindGoalNoOffer, From: ownerOnly, Untouched: true, Reduce: func(r Rec, _ Input, _ time.Time) (Result, error) {
		r.T.NoGoalOffer = true
		return Result{}, nil
	}})
	RegisterKind(&InputKind{Name: KindAfterObserved, From: observed, Reduce: reduceAfterObserved})
	RegisterKind(&InputKind{Name: KindDepLanded, From: observed, Reduce: reduceDepLanded})
}

// same reports a link to the same change.
func (l GoalLink) same(o GoalLink) bool { return l.Thread == o.Thread && l.Change == o.Change }

// goalDone is what each reducer of a goal returns: one event and the id.
func goalDone(g *Goal, in Input, data map[string]any) Result {
	d := map[string]any{"by": in.Source.Principal()}
	maps.Copy(d, data)
	if in.From != "" {
		d["from"] = in.From
	}
	if in.Origin != "" {
		d["origin"] = in.Origin // V0.round-measure: a goal's card answered in the Round
	}
	return Result{Events: []Event{{in.Kind, d}}, Reply: map[string]any{"id": g.ID}}
}

// goalTitle is s as a goal's title: its first line, cut.
func goalTitle(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if s = strings.TrimSpace(s); s == "" {
		return "New goal"
	}
	if utf8.RuneCountInString(s) > maxGoalTitle {
		s = strings.TrimSpace(string([]rune(s)[:maxGoalTitle-1])) + "…"
	}
	return s
}

// told is the Follow that tells thread's agent what.
func told(thread, what string, wake bool) Input {
	return toldKey(thread, "", what, wake)
}

func toldKey(thread, key, what string, wake bool) Input {
	return Input{Source: Observer(ObsHost), Kind: KindGoalTold, Thread: thread, Args: GoalToldArgs{What: what, Wake: wake, Key: key}}
}

func goalNotices(r Reduced) []Notice {
	a, ok := r.In.Args.(GoalToldArgs)
	if r.In.Kind != KindGoalTold || !ok {
		return nil
	}
	key := a.Key
	if key == "" {
		key = "goal"
	}
	n := Notice{About: "thread", Key: key, What: a.What}
	if a.Wake {
		n.Urgency = Wake
	}
	return []Notice{n}
}

// strList is a list of non-empty strings argument.
func (a Args) strList(k string) []string {
	var out []string
	switch xs := a[k].(type) {
	case []string:
		out = union(nil, xs)
	case []any:
		for _, x := range xs {
			if s, ok := x.(string); ok && s != "" {
				out = union(out, []string{s})
			}
		}
	}
	return out
}

func validateGoalProjects(ps []string, env GoalEnv) error {
	if env.Projects == nil {
		return nil
	}
	for _, id := range ps {
		if env.Projects[id] == nil {
			return reject(RejectNotFound, "no project %q", id)
		}
	}
	return nil
}

// reduceGoalCreate makes a workspace/goal of 0+ threads and optional projects
// and lead ("" = owner-led).
func reduceGoalCreate(r Rec, in Input, now time.Time) (Result, error) {
	a, g := mapArgs(in), r.G
	g.Lead = a.trimmed("lead")
	var lead *GoalThread
	if g.Lead != "" {
		lead = r.GoalEnv.look(g.Lead)
		if lead == nil {
			return Result{}, reject(RejectNotFound, "no thread %q to lead the goal", g.Lead)
		}
	}
	g.Projects = a.strList("projects")
	g.StackID = a.trimmed("stackId")
	if g.StackID != "" && r.GoalEnv.Stacks != nil {
		st := r.GoalEnv.Stacks[g.StackID]
		if st == nil {
			return Result{}, reject(RejectNotFound, "no stack %q", g.StackID)
		}
		if len(g.Projects) == 0 {
			g.Projects = union(nil, st.ProjectIDs())
		}
	}
	if err := validateGoalProjects(g.Projects, r.GoalEnv); err != nil {
		return Result{}, err
	}
	g.Title, g.TitleBy = goalTitle(a.Str("title")), ByOwner
	if a.trimmed("title") == "" {
		if lead != nil {
			g.Title, g.TitleBy = goalTitle(lead.T.Title), ""
		} else {
			g.Title, g.TitleBy = goalTitle(""), ""
		}
	}
	threads := []string{}
	if g.Lead != "" {
		threads = union([]string{g.Lead}, a.strList("threads"))
	} else {
		threads = union(threads, a.strList("threads"))
	}
	g.Threads = threads
	for _, id := range g.Threads {
		if r.GoalEnv.look(id) == nil {
			return Result{}, reject(RejectNotFound, "no thread %q", id)
		}
	}
	g.Points, g.CreatedAt = []GoalPoint{}, now
	res := goalDone(g, in, map[string]any{"threads": g.Threads, "projects": g.Projects})
	for _, id := range g.Threads {
		if id == g.Lead {
			res.Follow = append(res.Follow, told(id, fmt.Sprintf("The owner made the workspace %q of this thread's work, and this thread leads it. %s %s", g.Title, leadRole, leadText), true))
		} else {
			res.Follow = append(res.Follow, told(id, joinedText(g), false))
		}
	}
	return res, nil
}

// leadRole is what a lead does and does not do: it hands the work to threads,
// so it is free when the owner writes to it. It holds from the start, also
// before the workspace has another thread: nothing would tell a lead alone
// to hand over the second piece. Only work that is one piece stays with it.
const leadRole = "You lead the work and do not do it: plan, start a thread with a full brief for each piece of work (a small fix too), follow the threads, clear what blocks them and report to the owner. Do not change code, run long tests or builds, or open PRs here. Yours are reading, short checks, questions and Run cards, your notes, and what the owner explicitly asks you to do yourself. Finish a change you already have open here. If the whole workspace is one piece of work and has no other thread, do it here."

// leadText explains optional points to the lead: each point is closed by an
// observed fact (merged change or approved Run card) or by the owner's check.
const leadText = "Points are optional: for structured goals or releases, you may write short \"done when\" points with workspace {points: [{text}]} in the owner's terms (leave the list empty for iterative local work). Each point is closed by a merged change (workspace {point, change}), an owner-approved Run card (workspace {point, run}), or a check: true that the owner judges. Keep any list finite; the owner may edit it and you do not need to wait for that."

func joinedText(g *Goal) string {
	return fmt.Sprintf("The owner put this thread in the workspace %q. Call workspace {} to read live projects, threads, changes and points; link work to a point with workspace {point, change} or workspace {point, run}.", g.Title)
}

func reduceGoalUpdate(r Rec, in Input, _ time.Time) (Result, error) {
	a, g, by := mapArgs(in), r.G, in.Source.Principal()
	res := goalDone(g, in, nil)
	if t := a.trimmed("title"); t != "" && goalTitle(t) != g.Title {
		if err := CanWrite(FieldGoalTitle, by, g.TitleBy, "this goal"); err != nil {
			return Result{}, err
		}
		g.Title, g.TitleBy = goalTitle(t), by
	}
	rawLead, hasLead := a["lead"]
	clearLead, _ := a["clearLead"].(bool)
	if hasLead || clearLead {
		if by != ByOwner {
			return Result{}, reject(RejectRights, "only the owner chooses a goal's lead")
		}
		l := ""
		if !clearLead && rawLead != nil {
			s, ok := rawLead.(string)
			if !ok {
				return Result{}, reject(RejectBadArgs, "lead must be a thread id or empty")
			}
			l = strings.TrimSpace(s)
		}
		switch {
		case l == "":
			if g.Lead != "" {
				prev := g.Lead
				g.Lead = ""
				res.Follow = append(res.Follow, toldKey(prev, "workspace:members", fmt.Sprintf("The owner stepped this thread down as lead of the workspace %q; the owner now leads it, and this thread does its own work again.", g.Title), false))
			}
		case !slices.Contains(g.Threads, l):
			return Result{}, reject(RejectBadArgs, "the lead must be one of the goal's threads")
		case l != g.Lead:
			prev := g.Lead
			g.Lead = l
			if prev == "" {
				manifest := WorkspaceText(g, l, r.GoalEnv)
				res.Follow = append(res.Follow, toldKey(l, "workspace:members", fmt.Sprintf("This thread now leads the workspace %q. %s\n\n%s", g.Title, leadRole, manifest), false))
				for _, mid := range g.Threads {
					if mid != l {
						res.Follow = append(res.Follow, toldKey(mid, "workspace:members", fmt.Sprintf("The owner made thread %s the lead of the workspace %q.", l, g.Title), false))
					}
				}
			} else {
				res.Follow = append(res.Follow, toldKey(l, "workspace:members", fmt.Sprintf("This thread now leads the workspace %q. %s workspace {} reads it.", g.Title, leadRole), false))
				res.Follow = append(res.Follow, toldKey(prev, "workspace:members", fmt.Sprintf("The owner made thread %s the lead of the workspace %q in this thread's place. This thread is a member and does its own work again.", l, g.Title), false))
			}
		}
	}
	if _, hasProjects := a["projects"]; hasProjects {
		if by != ByOwner {
			return Result{}, reject(RejectRights, "only the owner chooses a workspace's projects")
		}
		ps := a.strList("projects")
		if err := validateGoalProjects(ps, r.GoalEnv); err != nil {
			return Result{}, err
		}
		g.Projects = ps
	}
	if _, hasStack := a["stackId"]; hasStack {
		if by != ByOwner {
			return Result{}, reject(RejectRights, "only the owner sets a workspace's stack")
		}
		sid := a.trimmed("stackId")
		if sid != "" && r.GoalEnv.Stacks != nil && r.GoalEnv.Stacks[sid] == nil {
			return Result{}, reject(RejectNotFound, "no stack %q", sid)
		}
		g.StackID = sid
	}
	return res, nil
}

func reduceGoalPoints(r Rec, in Input, _ time.Time) (Result, error) {
	g, by := r.G, in.Source.Principal()
	raw, _ := json.Marshal(mapArgs(in)["points"])
	var ps []PointArg
	if err := json.Unmarshal(raw, &ps); err != nil || len(ps) == 0 {
		return Result{}, fmt.Errorf("%w: points is a list of {id?, text?, check?, remove?}", ErrBadArgs)
	}
	for _, a := range ps {
		if err := g.setPoint(a, by); err != nil {
			return Result{}, err
		}
	}
	if len(g.Points) > MaxGoalPoints {
		return Result{}, reject(RejectBadArgs, "a goal holds at most %d points; 3 to 7 is right for most", MaxGoalPoints)
	}
	return goalDone(g, in, map[string]any{"points": ps}), nil
}

func (g *Goal) setPoint(a PointArg, by string) error {
	text := ""
	if a.Text != nil {
		text = strings.Join(strings.Fields(*a.Text), " ")
		if utf8.RuneCountInString(text) > maxPointText {
			return reject(RejectBadArgs, "a point is one line of at most %d characters", maxPointText)
		}
	}
	if a.ID == "" {
		if text == "" {
			return reject(RejectBadArgs, "a new point needs a text")
		}
		eq := func(p GoalPoint) bool { return strings.EqualFold(p.Text, text) }
		if by != ByOwner && slices.ContainsFunc(g.Removed, eq) {
			return reject(RejectRights, "the point %q was removed; do not add it again", text)
		}
		if slices.ContainsFunc(g.Points, eq) {
			return nil // a retry
		}
		g.Points = append(g.Points, GoalPoint{ID: g.nextPoint(), Text: text, By: by, Check: a.Check != nil && *a.Check})
		return nil
	}
	if a.Restore {
		i := slices.IndexFunc(g.Removed, func(p GoalPoint) bool { return p.ID == a.ID })
		if by != ByOwner || i < 0 {
			return reject(RejectNotFound, "no removed point %q", a.ID)
		}
		g.Points = append(g.Points, g.Removed[i])
		slices.SortStableFunc(g.Points, func(x, y GoalPoint) int { return pointNo(x.ID) - pointNo(y.ID) })
		g.Removed = slices.Delete(g.Removed, i, i+1)
		return nil
	}
	p := g.Point(a.ID)
	if p == nil {
		return reject(RejectNotFound, "no point %q in this goal", a.ID)
	}
	textMoves, checkMoves := text != "" && text != p.Text, a.Check != nil && *a.Check != p.Check
	if !textMoves && !checkMoves && !a.Remove {
		return nil
	}
	if err := CanWrite(FieldGoalPoint, by, p.By, fmt.Sprintf("the point %q", p.Text)); err != nil {
		return err
	}
	// An agent cannot get past the owner's judgement by an edit: a check
	// stays a check, and what the owner ticked stays as it was ticked.
	if by != ByOwner && (p.TickedAt != nil || p.Check && (a.Remove || checkMoves)) {
		return reject(RejectRights, "the point %q is the owner's to judge; only they can change it", p.Text)
	}
	if a.Remove {
		g.Removed = keepLast(append(g.Removed, *p), maxGoalRemoved)
		g.Points = slices.DeleteFunc(g.Points, func(x GoalPoint) bool { return x.ID == a.ID })
		return nil
	}
	if textMoves {
		p.Text = text
	}
	if checkMoves {
		p.Check, p.TickedAt = *a.Check, nil
	}
	p.By = by
	return nil
}

func pointNo(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "p"))
	return n
}

// nextPoint is the id after the highest one the goal still knows.
func (g *Goal) nextPoint() string {
	n := 0
	for _, p := range slices.Concat(g.Points, g.Removed) {
		n = max(n, pointNo(p.ID))
	}
	return "p" + strconv.Itoa(n+1)
}

// reduceGoalLink ties a change, an owner-approved Run card, or a thread of the
// workspace to a point. New work on a point the owner ticked opens it again.
// Only the owner takes a link away: without it an agent could make a point done
// by dropping what is not.
func reduceGoalLink(r Rec, in Input, now time.Time) (Result, error) {
	a, g := mapArgs(in), r.G
	p := g.Point(a.trimmed("point"))
	if p == nil {
		return Result{}, reject(RejectNotFound, "no point %q in this goal", a.Str("point"))
	}
	id, ref, runID := a.trimmed("thread"), a.trimmed("change"), a.trimmed("run")
	if ref != "" && runID != "" {
		return Result{}, reject(RejectBadArgs, "give either change or run, not both")
	}
	off, _ := a["off"].(bool)
	if off && in.Source.Principal() != ByOwner {
		return Result{}, reject(RejectRights, "only the owner takes a link off a point")
	}
	if !slices.Contains(g.Threads, id) {
		return Result{}, reject(RejectBadArgs, "thread %q is not in this goal", id)
	}
	data := map[string]any{"point": p.ID, "thread": id, "off": off}
	if runID != "" {
		return reduceGoalLinkRun(r, in, g, p, id, runID, off, data, now)
	}
	if ref == "" {
		switch {
		case off:
			p.Threads = slices.DeleteFunc(p.Threads, func(t string) bool { return t == id })
		case !slices.Contains(p.Threads, id):
			p.Threads, p.TickedAt = append(p.Threads, id), nil
		}
		return goalDone(g, in, data), nil
	}
	l := GoalLink{Thread: id, Change: ref}
	if th := r.GoalEnv.look(id); th != nil {
		if c := FindChange(th.T, ref); c != nil {
			l.Change = c.ID
		} else if !off {
			return Result{}, reject(RejectNotFound, "thread %s has no change %q", id, ref)
		}
	}
	data["change"] = l.Change
	i := slices.IndexFunc(p.Changes, l.same)
	switch {
	case off && i >= 0:
		p.Changes[i].Off = true
	case off:
		l.Off = true
		p.Changes = append(p.Changes, l)
	case i < 0:
		p.Changes, p.TickedAt = append(p.Changes, l), nil
	case p.Changes[i].Off:
		if in.Source.Principal() != ByOwner {
			return Result{}, reject(RejectRights, "the owner took this change off the point")
		}
		p.Changes[i].Off, p.TickedAt = false, nil
	}
	return goalDone(g, in, data), nil
}

func reduceGoalLinkRun(r Rec, in Input, g *Goal, p *GoalPoint, threadID, runID string, off bool, data map[string]any, now time.Time) (Result, error) {
	data["run"] = runID
	th := r.GoalEnv.look(threadID)
	var okAt *time.Time
	if !off {
		if th == nil {
			return Result{}, reject(RejectNotFound, "no thread %q", threadID)
		}
		spec := findThreadOffer(th.T, runID)
		lr := lastRunOf(th.T.Runs, runID, OnThread)
		switch {
		case spec != nil && !spec.Request:
			return Result{}, reject(RejectBadArgs, "action %q on thread %s is not an owner-approved Run card", runID, threadID)
		case spec == nil && (lr == nil || !lr.Request):
			return Result{}, reject(RejectNotFound, "thread %s has no Run card %q", threadID, runID)
		}
		if lr != nil && !lr.Running && lr.OK {
			at := lr.At
			if lr.EndedAt != nil {
				at = *lr.EndedAt
			}
			okAt = &at
		}
	}
	l := GoalRunLink{Thread: threadID, Action: runID, LinkedAt: now, OkAt: okAt}
	i := slices.IndexFunc(p.Runs, l.same)
	switch {
	case off && i >= 0:
		p.Runs[i].Off = true
	case off:
		l.Off = true
		p.Runs = append(p.Runs, l)
	case i < 0:
		// A replacement Run card from the same thread supersedes any earlier
		// failed non-Off Run link on the same point cleanly.
		if th != nil {
			p.Runs = slices.DeleteFunc(p.Runs, func(e GoalRunLink) bool {
				if e.Off || e.Thread != threadID || e.Action == runID {
					return false
				}
				lr := lastRunOf(th.T.Runs, e.Action, OnThread)
				return lr != nil && !lr.Running && !lr.OK
			})
		}
		p.Runs, p.TickedAt = append(p.Runs, l), nil
	case p.Runs[i].Off:
		if in.Source.Principal() != ByOwner {
			return Result{}, reject(RejectRights, "the owner took this run off the point")
		}
		p.Runs[i].Off, p.Runs[i].LinkedAt, p.Runs[i].OkAt, p.TickedAt = false, now, okAt, nil
	default:
		p.Runs[i].OkAt = okAt
	}
	return goalDone(g, in, data), nil
}

func findThreadOffer(t *Thread, id string) *ActionSpec {
	if t == nil {
		return nil
	}
	for i := range t.Offers {
		if t.Offers[i].ID == id {
			return &t.Offers[i]
		}
	}
	return nil
}

func reduceGoalTick(r Rec, in Input, now time.Time) (Result, error) {
	a := mapArgs(in)
	p := r.G.Point(a.trimmed("point"))
	if p == nil {
		return Result{}, reject(RejectNotFound, "no point %q in this goal", a.Str("point"))
	}
	if !p.Check {
		return Result{}, reject(RejectConflict, "Fyr works this point out from its changes; make it your own check to tick it")
	}
	on, _ := a["on"].(bool)
	switch {
	case !on:
		p.TickedAt = nil
	case p.TickedAt == nil:
		p.TickedAt = &now
	}
	return goalDone(r.G, in, map[string]any{"point": p.ID, "on": on}), nil
}

func reduceGoalThreads(r Rec, in Input, _ time.Time) (Result, error) {
	a, g := mapArgs(in), r.G
	if g.FinishedAt != nil {
		return Result{}, reject(RejectConflict, "this goal is finished")
	}
	add, remove := a.strList("add"), a.strList("remove")
	if len(add)+len(remove) == 0 {
		return Result{}, fmt.Errorf("%w: add or remove is a list of thread ids", ErrBadArgs)
	}
	res := goalDone(g, in, map[string]any{"add": add, "remove": remove})
	var removed []string
	for _, id := range remove {
		if slices.Contains(g.Threads, id) {
			removed = append(removed, id)
			g.Threads = slices.DeleteFunc(g.Threads, func(t string) bool { return t == id })
			if g.Threads == nil {
				g.Threads = []string{}
			}
			// Removing Lead clears Lead to owner-led (never auto-promote).
			if id == g.Lead {
				g.Lead = ""
			}
			res.Follow = append(res.Follow, told(id, fmt.Sprintf("The owner took this thread out of the workspace %q; it is separate work now.", g.Title), false))
		}
	}
	res.Follow = append(res.Follow, pruneDepsForThreads(g, removed)...)
	for _, id := range add {
		if r.GoalEnv.look(id) == nil {
			return Result{}, reject(RejectNotFound, "no thread %q", id)
		}
		if !slices.Contains(g.Threads, id) {
			g.Threads = append(g.Threads, id)
			res.Follow = append(res.Follow, told(id, joinedText(g), false))
		}
	}
	if len(add) > 0 && g.Lead != "" {
		if lead := r.GoalEnv.look(g.Lead); lead != nil {
			busy := lead.T.Running || lead.T.RunningTasks() > 0
			res.Follow = append(res.Follow, toldKey(g.Lead, "workspace:members", fmt.Sprintf("The owner added %s to the workspace %q. workspace {} reads the workspace.", strings.Join(add, ", "), g.Title), !busy))
		}
	}
	return res, nil
}

// WorkspaceDirectoryPrompt returns a static ~60-token directory of the
// workspace's projects for prompt injection (SPEC 3.18 prompt-cache friendly:
// changes only when g.Projects or g.Title changes). Returns "" when g is nil
// or has no projects.
func WorkspaceDirectoryPrompt(g *Goal, threadProjectID string, projects map[string]*Project) string {
	if g == nil || len(g.Projects) == 0 {
		return ""
	}
	var lines []string
	for _, pid := range g.Projects {
		p := projects[pid]
		if p == nil {
			continue
		}
		line := fmt.Sprintf("  - %s (%s)", p.Name, p.ID)
		if p.Folder != "" {
			line += ": " + p.Folder
		}
		if pid == threadProjectID {
			line += " (this thread's folder)"
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Workspace %q spans:\n", g.Title)
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	b.WriteString("  Call workspace {} for live threads, branches, worktree paths, SHAs, and PRs.\n")
	b.WriteString(`  Call project_learn {project: "<name>"} for another project's playbook, and thread_new {project: "<name>", ...} to start work there.`)
	return b.String()
}

// GoalPrompt is what the prompt of an agent in thread says about the workspace
// it is in: a line or two.
func GoalPrompt(g *Goal, thread string) string {
	if g == nil {
		return ""
	}
	if thread == g.Lead {
		s := fmt.Sprintf("This thread leads the workspace %q. "+leadRole+" workspace {} reads its live projects, threads, changes and points. The workspace page shows the start of your last message to the owner, so begin it with where the workspace stands. Threads you start with thread_new join it; give them the point they work on if points exist, or separate: true for work that does not belong to it.", g.Title)
		if len(g.Points) == 0 {
			s += " " + leadText
			if g.TitleBy == "" {
				s += " Give the workspace a short title in the same call (title) if helpful."
			}
		}
		return s
	}
	s := fmt.Sprintf("This thread is part of the workspace %q.", g.Title)
	for _, p := range g.Points {
		if slices.Contains(p.Threads, thread) {
			s += fmt.Sprintf(" It works on the point %s: %q.", p.ID, p.Text)
		}
	}
	if g.Lead != "" {
		s += fmt.Sprintf(" Its lead is thread %s: tell it with thread_send, in a few lines, when your work is delivered or something it can clear stands in your way.", g.Lead)
	}
	return s + " workspace {} reads the workspace; link work to a point with workspace {point, change} or workspace {point, run}."
}

// unlinked reports a point no fact can close: not a check, and no change,
// run or thread behind it.
func (p *GoalPoint) unlinked() bool {
	return !p.Check && !p.begun()
}

// unclosable reports a point no fact will close: nothing is linked to it, or
// what is linked ended without a landing/ok run Fyr saw. Its threads are all
// settled or gone, so nobody is on it.
func (g *Goal) unclosable(p *GoalPoint, env GoalEnv) bool {
	if p.Check {
		return false
	}
	if p.unlinked() {
		return true
	}
	if st, _ := g.linkedState(p, env); st != PointOpen {
		return false
	}
	over := func(id string) bool { th := g.member(env, id); return th == nil || th.T.Settle.At != nil }
	return !slices.ContainsFunc(p.Threads, func(id string) bool { return !over(id) }) &&
		!slices.ContainsFunc(p.Changes, func(l GoalLink) bool { return !l.Off && !over(l.Thread) }) &&
		!slices.ContainsFunc(p.Runs, func(l GoalRunLink) bool { return !l.Off && !over(l.Thread) })
}

// GoalUnlinked are the points to name to the lead now, or nil: those no fact can close, once the goal's work
// looks finished. Skips 0-point workspaces and owner-led workspaces (no lead).
func GoalUnlinked(g *Goal, env GoalEnv) []string {
	if g.FinishedAt != nil || g.UnlinkedTold != nil || len(g.Points) == 0 || g.Lead == "" {
		return nil
	}
	var ids []string
	for i := range g.Points {
		if g.unclosable(&g.Points[i], env) {
			ids = append(ids, g.Points[i].ID)
		}
	}
	if ids == nil {
		return nil
	}
	if lead := env.look(g.Lead); lead != nil && (lead.T.SettleAsk != nil || lead.T.Settle.At != nil) {
		return ids
	}
	states, _ := PointStates(g, env)
	done := false
	for i := range g.Points {
		p := &g.Points[i]
		if p.Check || slices.Contains(ids, p.ID) {
			continue
		}
		if states[i] != PointDone {
			return nil
		}
		done = true
	}
	if !done || slices.ContainsFunc(g.Threads, func(id string) bool { return env.look(id).moving() }) {
		return nil
	}
	return ids
}

// reduceGoalUnlinked tells the lead, once, which points no fact can close
// and the ways out. It changes no point.
func reduceGoalUnlinked(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[GoalUnlinkedArgs](in)
	if err != nil {
		return Result{}, err
	}
	g := r.G
	if g.FinishedAt != nil || g.UnlinkedTold != nil || g.Lead == "" {
		return Result{}, nil
	}
	var names []string
	for _, id := range a.Points {
		if p := g.Point(id); p != nil && g.unclosable(p, r.GoalEnv) {
			name := fmt.Sprintf("%s %q", p.ID, p.Text)
			if _, _, why := g.progress(p, r.GoalEnv); why != "" {
				name += " (" + why + ")"
			} else {
				name += " (nothing is linked to it)"
			}
			names = append(names, name)
		}
	}
	if names == nil {
		return Result{}, nil
	}
	g.UnlinkedTold = &now
	what := fmt.Sprintf("In the workspace %q no fact can show these points done: %s. "+
		"Link the change or approved Run card that did it with workspace {point, change} or workspace {point, run} (a thread linked to two points brings its changes to neither), or rewrite it as a check the owner judges now (workspace {points: [{id, check: true}]}); "+
		"a point the owner wrote is theirs to change, so ask them. Never tick, finish or remove it.", g.Title, strings.Join(names, ", "))
	res := goalDone(g, in, map[string]any{"points": a.Points})
	res.Follow = []Input{told(g.Lead, what, true)}
	return res, nil
}

// reduceGoalDep adds or removes a canonical cross-thread/cross-repo dependency
// {id, fromThread, fromChange, afterThread, afterChange, remove?} on a workspace.
// Validates that both threads belong to the workspace and rejects cycles.
func reduceGoalDep(r Rec, in Input, _ time.Time) (Result, error) {
	a, g := mapArgs(in), r.G
	if g.FinishedAt != nil {
		return Result{}, reject(RejectConflict, "this workspace is finished")
	}
	fromThread := a.trimmed("fromThread")
	fromChange := a.trimmed("fromChange")
	afterThread := a.trimmed("afterThread")
	afterChange := a.trimmed("afterChange")
	remove, _ := a["remove"].(bool)
	if fromThread == "" || fromChange == "" || afterThread == "" || afterChange == "" {
		return Result{}, fmt.Errorf("%w: fromThread, fromChange, afterThread and afterChange are required", ErrBadArgs)
	}
	if !remove {
		if !slices.Contains(g.Threads, fromThread) {
			return Result{}, reject(RejectBadArgs, "thread %q is not in this workspace", fromThread)
		}
		if !slices.Contains(g.Threads, afterThread) {
			return Result{}, reject(RejectBadArgs, "thread %q is not in this workspace", afterThread)
		}
	}
	if th := r.GoalEnv.look(fromThread); th != nil {
		if c := FindChange(th.T, fromChange); c != nil {
			fromChange = c.ID
		} else if !remove {
			return Result{}, reject(RejectNotFound, "thread %s has no change %q", fromThread, fromChange)
		}
	}
	if th := r.GoalEnv.look(afterThread); th != nil {
		if c := FindChange(th.T, afterChange); c != nil {
			afterChange = c.ID
		} else if !remove {
			return Result{}, reject(RejectNotFound, "thread %s has no change %q", afterThread, afterChange)
		}
	}
	dep := GoalDep{
		From:  ChangeRef{Thread: fromThread, Change: fromChange},
		After: ChangeRef{Thread: afterThread, Change: afterChange},
	}
	data := map[string]any{
		"fromThread":  dep.From.Thread,
		"fromChange":  dep.From.Change,
		"afterThread": dep.After.Thread,
		"afterChange": dep.After.Change,
		"remove":      remove,
	}
	if remove {
		idx := slices.Index(g.Deps, dep)
		if idx < 0 {
			return goalDone(g, in, data), nil
		}
		g.Deps = slices.Delete(g.Deps, idx, idx+1)
		if len(g.Deps) == 0 {
			g.Deps = nil
		}
		res := goalDone(g, in, data)
		if !hasRemainingDepFor(g.Deps, dep.From) {
			res.Follow = append(res.Follow, clearAfterInput(dep.From))
		}
		return res, nil
	}
	if dep.From == dep.After {
		return Result{}, reject(RejectConflict, "a change cannot depend on itself")
	}
	if slices.Contains(g.Deps, dep) {
		return goalDone(g, in, data), nil
	}
	if depCreatesCycle(g.Deps, dep) {
		return Result{}, reject(RejectConflict, "dependency %s -> %s would create a cycle", dep.From, dep.After)
	}
	g.Deps = append(g.Deps, dep)
	return goalDone(g, in, data), nil
}

// depCreatesCycle reports whether adding dep to deps introduces a directed cycle.
func depCreatesCycle(deps []GoalDep, add GoalDep) bool {
	if add.From == add.After {
		return true
	}
	visited := map[ChangeRef]bool{}
	queue := []ChangeRef{add.After}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == add.From {
			return true
		}
		if visited[cur] {
			continue
		}
		visited[cur] = true
		for _, d := range deps {
			if d.From == cur && !visited[d.After] {
				queue = append(queue, d.After)
			}
		}
	}
	return false
}

func hasRemainingDepFor(deps []GoalDep, from ChangeRef) bool {
	return slices.ContainsFunc(deps, func(d GoalDep) bool { return d.From == from })
}

func clearAfterInput(from ChangeRef) Input {
	return Input{
		Source: Observer(ObsHost),
		Kind:   KindAfterObserved,
		Thread: from.Thread,
		Args:   AfterObservedArgs{Change: from.Change, Clear: true},
	}
}

func clearAllAfterInputs(deps []GoalDep) []Input {
	seen := map[ChangeRef]bool{}
	var out []Input
	for _, d := range deps {
		if seen[d.From] {
			continue
		}
		seen[d.From] = true
		out = append(out, clearAfterInput(d.From))
	}
	return out
}

// pruneDepsForThreads removes any deps touching threads in removed and returns
// Follow inputs clearing CondAfter on affected From changes that have no
// remaining deps (or whose thread left the workspace).
func pruneDepsForThreads(g *Goal, removed []string) []Input {
	if len(removed) == 0 || len(g.Deps) == 0 {
		return nil
	}
	var affected []ChangeRef
	keep := g.Deps[:0:0]
	for _, d := range g.Deps {
		if slices.Contains(removed, d.From.Thread) || slices.Contains(removed, d.After.Thread) {
			if !slices.Contains(affected, d.From) {
				affected = append(affected, d.From)
			}
			continue
		}
		keep = append(keep, d)
	}
	if len(keep) == 0 {
		g.Deps = nil
	} else {
		g.Deps = keep
	}
	var follow []Input
	for _, from := range affected {
		if slices.Contains(removed, from.Thread) || !hasRemainingDepFor(g.Deps, from) {
			follow = append(follow, clearAfterInput(from))
		}
	}
	return follow
}

// reduceAfterObserved writes or clears host-projected CondAfter on a thread's
// change. Idempotent: leaves the change untouched when status and reason match.
func reduceAfterObserved(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[AfterObservedArgs](in)
	if err != nil {
		return Result{}, err
	}
	c := FindChange(r.T, a.Change)
	if c == nil {
		return Result{}, nil
	}
	if a.Clear || a.Status == "" || !c.Phase.InFlight() || c.IsDone() {
		n := len(c.Conditions)
		dropObserved(c, CondAfter)
		if len(c.Conditions) != n {
			c.UpdatedAt = now
		}
		return Result{}, nil
	}
	if !a.Status.Valid() {
		return Result{}, fmt.Errorf("%w: status must be %s", ErrBadArgs, OrList(CondStatuses()))
	}
	if k := condition(c, CondAfter); k != nil && k.Source == ByObserved && k.Status == a.Status && k.Reason == a.Reason {
		return Result{}, nil
	}
	setCondition(c, CondAfter, a.Status, a.Reason, ByObserved, now)
	c.UpdatedAt = now
	return Result{}, nil
}

const maxDepLanded = 100

// reduceDepLanded persists an observed upstream workspace landing on r.T so
// WhenDepLanded evaluates purely over one Thread (SPEC 5.1, decision 0054).
func reduceDepLanded(r Rec, in Input, _ time.Time) (Result, error) {
	f, err := argsOf[DepLandedFact](in)
	if err != nil {
		return Result{}, err
	}
	ref := ChangeRef{Thread: f.Thread, Change: f.Change}.String()
	if ref == "" {
		return Result{}, fmt.Errorf("%w: thread and change are required", ErrBadArgs)
	}
	if cur, ok := r.T.DepLanded[ref]; ok && cur == f {
		return Result{}, nil
	}
	if r.T.DepLanded == nil {
		r.T.DepLanded = map[string]DepLandedFact{}
	}
	r.T.DepLanded[ref] = f
	for len(r.T.DepLanded) > maxDepLanded {
		old := ""
		for k, v := range r.T.DepLanded {
			if old == "" || v.At.Before(r.T.DepLanded[old].At) || (v.At.Equal(r.T.DepLanded[old].At) && k < old) {
				old = k
			}
		}
		delete(r.T.DepLanded, old)
	}
	return Result{}, nil
}
