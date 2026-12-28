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

// Goal is the record.
type Goal struct {
	ID    string `json:"id"` // "goal_<16 hex>"
	Title string `json:"title"`
	// TitleBy is who wrote the title: ByOwner, ByAgent, or "" for one Fyr
	// took from the first message.
	TitleBy string `json:"titleBy,omitempty"`
	// Lead is the thread that plans the goal and that the goal page's
	// composer writes to; it is one of Threads.
	Lead string `json:"lead"`
	// Threads are the members in the order they joined. A thread is in at
	// most one goal that is not finished (ReduceGoal keeps it).
	Threads []string    `json:"threads"`
	Points  []GoalPoint `json:"points"`
	// Removed are the points taken away last, newest last, for the undo; an
	// agent cannot write one of them again.
	Removed   []GoalPoint `json:"removed,omitempty"`
	CreatedAt time.Time   `json:"createdAt"`
	UpdatedAt time.Time   `json:"updatedAt"`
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
	// Changes and Threads are the work behind the point.
	Changes []GoalLink `json:"changes,omitempty"`
	Threads []string   `json:"threads,omitempty"`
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
)

// GoalStartArgs is goal.start's.
type GoalStartArgs struct{ Lead, Title string }

// GoalJoinArgs is goal.join's: Point is the point the new thread works on,
// or "".
type GoalJoinArgs struct {
	Goal, Thread, Point string
	// Undo takes a thread out again whose start failed.
	Undo bool
}

// GoalLandedArgs is goal.landed's: the landed changes behind each point.
type GoalLandedArgs struct {
	Goal   string
	Landed map[string][]GoalLink
}

// GoalUnlinkedArgs is goal.unlinked's: the points GoalUnlinked named.
type GoalUnlinkedArgs struct {
	Goal   string
	Points []string
}

// GoalToldArgs is goal.told's: a line for the agent, and whether it starts a
// turn.
type GoalToldArgs struct {
	What string
	Wake bool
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
	c.Threads = slices.Clone(g.Threads)
	c.Points = clonePoints(g.Points)
	c.Removed = clonePoints(g.Removed)
	return &c
}

func clonePoints(ps []GoalPoint) []GoalPoint {
	out := slices.Clone(ps)
	for i := range out {
		out[i].Changes, out[i].Threads = slices.Clone(out[i].Changes), slices.Clone(out[i].Threads)
	}
	return out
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
			o.Threads = slices.DeleteFunc(o.Threads, func(t string) bool { return slices.Contains(g.Threads, t) })
			if len(o.Threads) == 0 {
				return nil, Result{}, reject(RejectConflict, "that would leave the goal %q without a thread; delete or finish it first", o.Title)
			}
			if !slices.Contains(o.Threads, o.Lead) {
				o.Lead = o.Threads[0]
			}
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
		{Name: KindGoalTick, From: ownerOnly, Reduce: reduceGoalTick},
		{Name: KindGoalThreads, From: ownerOnly, Reduce: reduceGoalThreads},
		{Name: KindGoalFinish, From: ownerOnly, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			if r.G.FinishedAt == nil {
				r.G.FinishedAt = &now
				r.G.Rules = GoalRules{} // finishing ends them
			}
			return goalDone(r.G, in, nil), nil
		}},
		{Name: KindGoalReopen, From: ownerOnly, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
			g := r.G
			// A thread that joined another goal since stays there.
			g.Threads = slices.DeleteFunc(g.Threads, func(t string) bool {
				o := GoalOf(r.GoalEnv.goals, t)
				return o != nil && o.ID != g.ID
			})
			if len(g.Threads) == 0 {
				return Result{}, reject(RejectConflict, "its threads are in other goals now")
			}
			if !slices.Contains(g.Threads, g.Lead) {
				g.Lead = g.Threads[0]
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
			*r.G = Goal{}
			return res, nil
		}},
		{Name: KindGoalStart, Makes: true, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			a, err := argsOf[GoalStartArgs](in)
			if err != nil {
				return Result{}, err
			}
			g := r.G
			g.Title, g.Lead, g.Threads, g.Points, g.CreatedAt = goalTitle(a.Title), a.Lead, []string{a.Lead}, []GoalPoint{}, now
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
				for i := range r.G.Points {
					r.G.Points[i].Threads = slices.DeleteFunc(r.G.Points[i].Threads, gone)
				}
				return Result{}, nil
			}
			if r.G.FinishedAt != nil {
				return Result{}, reject(RejectConflict, "the goal %q is finished", r.G.Title)
			}
			if a.Point != "" {
				p := r.G.Point(a.Point)
				if p == nil {
					return Result{}, reject(RejectNotFound, "no point %q in the goal %q", a.Point, r.G.Title)
				}
				p.Threads, p.TickedAt = union(p.Threads, []string{a.Thread}), nil
			}
			r.G.Threads = union(r.G.Threads, []string{a.Thread})
			return goalDone(r.G, in, map[string]any{"thread": a.Thread, "point": a.Point}), nil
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
	return Input{Source: Observer(ObsHost), Kind: KindGoalTold, Thread: thread, Args: GoalToldArgs{What: what, Wake: wake}}
}

func goalNotices(r Reduced) []Notice {
	a, ok := r.In.Args.(GoalToldArgs)
	if r.In.Kind != KindGoalTold || !ok {
		return nil
	}
	n := Notice{About: "thread", Key: "goal", What: a.What}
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

// reduceGoalCreate makes a goal of threads that run already: the owner chose
// each of them.
func reduceGoalCreate(r Rec, in Input, now time.Time) (Result, error) {
	a, g := mapArgs(in), r.G
	g.Lead = a.trimmed("lead")
	lead := r.GoalEnv.look(g.Lead)
	if lead == nil {
		return Result{}, reject(RejectNotFound, "no thread %q to lead the goal", g.Lead)
	}
	g.Title, g.TitleBy = goalTitle(a.Str("title")), ByOwner
	if a.trimmed("title") == "" {
		g.Title, g.TitleBy = goalTitle(lead.T.Title), ""
	}
	g.Threads = union([]string{g.Lead}, a.strList("threads"))
	for _, id := range g.Threads {
		if r.GoalEnv.look(id) == nil {
			return Result{}, reject(RejectNotFound, "no thread %q", id)
		}
	}
	g.Points, g.CreatedAt = []GoalPoint{}, now
	res := goalDone(g, in, map[string]any{"threads": g.Threads})
	for _, id := range g.Threads {
		if id == g.Lead {
			res.Follow = append(res.Follow, told(id, fmt.Sprintf("The owner made the goal %q of this thread's work, and this thread leads it. %s", g.Title, leadText), true))
		} else {
			res.Follow = append(res.Follow, told(id, joinedText(g), false))
		}
	}
	return res, nil
}

// leadText asks the lead for the points: each one
// closed by a fact or by the owner's judgement.
const leadText = "Write what must be true for it to be done as 3 to 7 short points with the tool goal {points: [{text}]}, in the owner's terms. Each point is closed by a change Fyr sees merge (link it with goal {point, change}), or is a check: true that the owner judges when the work ends, not after a period. An audit is a check or your own PR. Keep the list finite. The owner sees the points as a draft and may change them; do not wait for that, go on with the work."

func joinedText(g *Goal) string {
	return fmt.Sprintf("The owner put this thread in the goal %q. Link what you do to its point with the tool goal {point, change}; goal {} reads the goal.", g.Title)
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
	if l := a.trimmed("lead"); l != "" && l != g.Lead {
		if by != ByOwner {
			return Result{}, reject(RejectRights, "only the owner chooses a goal's lead")
		}
		if !slices.Contains(g.Threads, l) {
			return Result{}, reject(RejectBadArgs, "the lead must be one of the goal's threads")
		}
		g.Lead = l
		res.Follow = append(res.Follow, told(l, fmt.Sprintf("This thread now leads the goal %q. goal {} reads it.", g.Title), false))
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

// reduceGoalLink ties a change or a thread of the goal to a point. New work
// on a point the owner ticked opens it again. Only the owner takes a link
// away: without it an agent could make a point done by dropping what is not.
func reduceGoalLink(r Rec, in Input, _ time.Time) (Result, error) {
	a, g := mapArgs(in), r.G
	p := g.Point(a.trimmed("point"))
	if p == nil {
		return Result{}, reject(RejectNotFound, "no point %q in this goal", a.Str("point"))
	}
	id, ref := a.trimmed("thread"), a.trimmed("change")
	off, _ := a["off"].(bool)
	if off && in.Source.Principal() != ByOwner {
		return Result{}, reject(RejectRights, "only the owner takes a link off a point")
	}
	if !slices.Contains(g.Threads, id) {
		return Result{}, reject(RejectBadArgs, "thread %q is not in this goal", id)
	}
	data := map[string]any{"point": p.ID, "thread": id, "off": off}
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
	for _, id := range remove {
		if id == g.Lead {
			return Result{}, reject(RejectConflict, "this thread leads the goal; choose another lead first")
		}
		if slices.Contains(g.Threads, id) {
			g.Threads = slices.DeleteFunc(g.Threads, func(t string) bool { return t == id })
			res.Follow = append(res.Follow, told(id, fmt.Sprintf("The owner took this thread out of the goal %q; it is separate work now.", g.Title), false))
		}
	}
	for _, id := range add {
		if r.GoalEnv.look(id) == nil {
			return Result{}, reject(RejectNotFound, "no thread %q", id)
		}
		if !slices.Contains(g.Threads, id) {
			g.Threads = append(g.Threads, id)
			res.Follow = append(res.Follow, told(id, joinedText(g), false))
		}
	}
	return res, nil
}

// GoalPrompt is what the prompt of an agent in thread says about the goal it
// is in: a line or two.
func GoalPrompt(g *Goal, thread string) string {
	if g == nil {
		return ""
	}
	if thread == g.Lead {
		s := fmt.Sprintf("This thread leads the goal %q: a level above threads that the owner sees as one row. goal {} reads its points and threads. The goal's page shows the start of your last message to the owner, so begin it with where the goal stands. Threads you start with thread_new join it; give them the point they work on, or separate: true for work that does not belong to it.", g.Title)
		if len(g.Points) == 0 {
			s += " It has no points yet. " + leadText
			if g.TitleBy == "" {
				s += " Give the goal a short title in the same call (title)."
			}
		}
		return s
	}
	s := fmt.Sprintf("This thread is part of the goal %q.", g.Title)
	for _, p := range g.Points {
		if slices.Contains(p.Threads, thread) {
			s += fmt.Sprintf(" It works on the point %s: %q.", p.ID, p.Text)
		}
	}
	return s + " goal {} reads the goal; link a change that serves another point with goal {point, change}."
}

// unlinked reports a point no fact can close: not a check, and no change or
// thread behind it.
func (p *GoalPoint) unlinked() bool {
	return !p.Check && len(p.Threads) == 0 && !slices.ContainsFunc(p.Changes, func(l GoalLink) bool { return !l.Off })
}

// unclosable reports a point no fact will close: nothing is linked to it, or
// what is linked ended without a landing Fyr saw. Its threads are all settled
// or gone, so nobody is on it.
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
		!slices.ContainsFunc(p.Changes, func(l GoalLink) bool { return !l.Off && !over(l.Thread) })
}

// GoalUnlinked are the points to name to the lead now, or nil: those no fact can close, once the goal's work
// looks finished. That is the lead asking to settle (or settled), or every
// other point that is not a check done and no member moving. Once per goal.
func GoalUnlinked(g *Goal, env GoalEnv) []string {
	if g.FinishedAt != nil || g.UnlinkedTold != nil {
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
// and the two ways out. It changes no point.
func reduceGoalUnlinked(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[GoalUnlinkedArgs](in)
	if err != nil {
		return Result{}, err
	}
	g := r.G
	if g.FinishedAt != nil || g.UnlinkedTold != nil {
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
	what := fmt.Sprintf("In the goal %q no fact can show these points done: %s. "+
		"Link the change that did it by name with goal {point, change} (a thread linked to two points brings its changes to neither), or rewrite it as a check the owner judges now (goal {points: [{id, check: true}]}); "+
		"a point the owner wrote is theirs to change, so ask them. Never tick, finish or remove it.", g.Title, strings.Join(names, ", "))
	res := goalDone(g, in, map[string]any{"points": a.Points})
	res.Follow = []Input{told(g.Lead, what, true)}
	return res, nil
}
