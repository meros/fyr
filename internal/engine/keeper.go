package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

// Keeper (decision 0044): the engine runs the keeper job's calls, keeps
// Keeper's own state (the owner's track edits and grants, the brief, the
// lane, the daily budget) in the host's kv table, and builds the tracks
// from the threads it holds. Facts are core's templates; the model's words
// come back as JSON and land as inferred lines.

// KeeperCall runs one Keeper call: task is "card", "brief" or "lane";
// thread is the thread a card serves (for the usage ledger), "" otherwise.
// *agent.Manager's Keeper implements it.
type KeeperCall func(ctx context.Context, task, thread, prompt string) (string, error)

const (
	keeperTimeout = 120 * time.Second
	// keeperTailEvents is how far back a card reads the thread's log; what
	// it keeps of it is threadText's cap (thread_read's 8000 characters).
	keeperTailEvents = 400
	keeperAskChars   = 1200
	// The daily budgets: calls per day of each job. A spent budget stops
	// the job with a reason, never in silence.
	keeperCardBudget = 300
	keeperLaneBudget = 120

	keeperStateKey  = "keeper.state"
	keeperBudgetKey = "keeper.budget"

	// keeperBriefLines caps a brief (V0.keeper-now (4): three lines, of
	// which the model writes at most one).
	keeperBriefLines = 3
	keeperLaneKeep   = 60
)

// Grant levels (V0.keeper-steer): what Keeper may propose on a project.
const (
	GrantWatch = "watch"
	GrantTidy  = "tidy"
	GrantSteer = "steer"
)

// KeeperState is Keeper's own record on the host.
type KeeperState struct {
	Edits core.TrackEdits `json:"edits,omitzero"`
	// Grants is the level per project id; "" is the default for all.
	Grants map[string]string `json:"grants,omitempty"`
	Brief  *KeeperBrief      `json:"brief,omitempty"`
	Lane   []KeeperMsg       `json:"lane,omitempty"`
	// SeenAt is the owner's anchor, "since you looked" (V0.keeper-now (5)):
	// set only by Mark seen, on every host; SeenFront names the front that
	// set it ("phone:<id>", "desktop:<id>").
	SeenAt    time.Time `json:"seenAt,omitzero"`
	SeenFront string    `json:"seenFront,omitempty"`
}

// KeeperBrief is the brief of what changed since the owner looked.
type KeeperBrief struct {
	Kind  string            `json:"kind"` // return, morning, wrap
	Since time.Time         `json:"since"`
	At    time.Time         `json:"at"`
	Lines []core.KeeperLine `json:"lines"`
	// More is how many changed tracks the lines leave out.
	More int `json:"more,omitempty"`
	// Landed is how many tracks landed since Since: folded into a count,
	// never a line each (V0.keeper-now (4)).
	Landed int    `json:"landed,omitempty"`
	Error  string `json:"error,omitempty"`
}

// KeeperMsg is one message of the lane: the owner's, or Keeper's answer
// with its lines, the tracks it names and its proposals.
type KeeperMsg struct {
	ID        string            `json:"id"`
	From      string            `json:"from"` // owner, keeper
	Text      string            `json:"text,omitempty"`
	Track     string            `json:"track,omitempty"`
	Lines     []core.KeeperLine `json:"lines,omitempty"`
	Tracks    []string          `json:"tracks,omitempty"`
	Proposals []KeeperProposal  `json:"proposals,omitempty"`
	// TrackTitles are the titles of Tracks, in their order.
	TrackTitles []string  `json:"trackTitles,omitempty"`
	At          time.Time `json:"at"`
	Error       string    `json:"error,omitempty"`
}

// KeeperProposal is an act Keeper proposes; the owner's Accept runs it with
// the owner's own commands (settle, snooze and pin with their undo; a
// nudge is a message; a plan starts threads). Keeper never runs it itself,
// never answers a question and never approves.
type KeeperProposal struct {
	ID      string   `json:"id"`
	Action  string   `json:"action"` // settle, snooze, pin, nudge, merge, plan, join
	Threads []string `json:"threads,omitempty"`
	// Titles are the titles of Threads, in their order (V0.keeper-now (2)).
	Titles []string `json:"titles,omitempty"`
	Why    string   `json:"why"`
	// Text is a nudge's message; Plan the threads a plan starts.
	Text  string       `json:"text,omitempty"`
	Plan  []KeeperStep `json:"plan,omitempty"`
	Track string       `json:"track,omitempty"`
	State string       `json:"state,omitempty"` // "", accepted, declined
}

// KeeperStep is one thread of a plan.
type KeeperStep struct {
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	Cwd    string `json:"cwd"`
}

// KeeperView is GET /api/keeper. Tracks are only those in motion and Landed
// those that landed since the owner looked, never older than a day
// (V0.keeper-now (1)); threads of a project in its quiet hours are in none
// of it.
type KeeperView struct {
	Tracks []core.Track `json:"tracks"`
	Landed []core.Track `json:"landed"`
	// Headline is the Now card's line ("2 wait for you · 3 moving · 5
	// landed since you looked"); Counts its numbers; LandedSince where
	// Landed starts; Older how many idle tracks are left out.
	Headline    string            `json:"headline"`
	Counts      core.KeeperCounts `json:"counts"`
	LandedSince time.Time         `json:"landedSince"`
	Older       int               `json:"older,omitempty"`
	LooseEnds   []core.LooseEnd   `json:"looseEnds"`
	// The Now card (V0.keeper-now (5)): trouble a row cannot show, the
	// overview per project since Anchor, and what is ready to settle.
	Exceptions []core.KeeperException `json:"exceptions"`
	Projects   []core.KeeperProject   `json:"projects"`
	Settle     []core.KeeperSettle    `json:"settle"`
	// Anchor is the "since" the overview counts from: the front's (the
	// newest of its hosts') or this host's SeenAt; SeenFront who set it.
	Anchor    time.Time         `json:"anchor,omitzero"`
	SeenFront string            `json:"seenFront,omitempty"`
	Brief     *KeeperBrief      `json:"brief,omitempty"`
	Lane      []KeeperMsg       `json:"lane"`
	Grants    map[string]string `json:"grants"`
	SeenAt    time.Time         `json:"seenAt,omitzero"`
	Budget    KeeperBudget      `json:"budget"`
}

// KeeperBudget is the day's use of each job.
type KeeperBudget struct {
	Day  string         `json:"day"`
	Used map[string]int `json:"used"`
	Max  map[string]int `json:"max"`
}

// keeperRT is the engine's Keeper runtime.
type keeperRT struct {
	mu    sync.Mutex
	busy  map[string]bool   // threads with a card call going
	again map[string]string // the newest return asked while one was going
	lane  sync.Mutex        // one lane or brief call at a time
	// tracks is the tracks of the last build and the revision sum it read.
	tracks    []core.Track
	tracksKey string
}

// --- State in the kv table -------------------------------------------------

func (e *Engine) keeperLoad() KeeperState {
	var s KeeperState
	if raw, _ := e.st.GetKV(keeperStateKey); raw != "" {
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			log.Printf("keeper state: %v", err)
		}
	}
	return s
}

func (e *Engine) keeperSave(s KeeperState) error {
	if len(s.Lane) > keeperLaneKeep {
		s.Lane = s.Lane[len(s.Lane)-keeperLaneKeep:]
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return e.st.SetKV(keeperStateKey, string(b))
}

// keeperUpdate changes the state under the runtime's lock.
func (e *Engine) keeperUpdate(f func(*KeeperState) error) error {
	e.keeper.mu.Lock()
	defer e.keeper.mu.Unlock()
	s := e.keeperLoad()
	if err := f(&s); err != nil {
		return err
	}
	return e.keeperSave(s)
}

// keeperSpend counts one call of job against the day's budget, or says why
// the budget stops it.
func (e *Engine) keeperSpend(job string) error {
	e.keeper.mu.Lock()
	defer e.keeper.mu.Unlock()
	b := e.keeperBudgetLocked()
	if b.Used[job] >= b.Max[job] {
		return fmt.Errorf("Keeper's daily budget for %s is used up (%d calls); it starts again tomorrow", job, b.Max[job])
	}
	b.Used[job]++
	raw, _ := json.Marshal(b)
	return e.st.SetKV(keeperBudgetKey, string(raw))
}

func (e *Engine) keeperBudgetLocked() KeeperBudget {
	day := e.Now().Format("2006-01-02")
	b := KeeperBudget{Day: day, Used: map[string]int{}}
	if raw, _ := e.st.GetKV(keeperBudgetKey); raw != "" {
		json.Unmarshal([]byte(raw), &b)
	}
	if b.Day != day || b.Used == nil {
		b = KeeperBudget{Day: day, Used: map[string]int{}}
	}
	b.Max = map[string]int{core.JobKeeper: keeperCardBudget, core.JobKeeperLane: keeperLaneBudget}
	return b
}

// --- Return cards ------------------------------------------------------------

// keeperCard runs the keeper job for one return of a thread and lands its
// card. One call per thread at a time; a return asked meanwhile runs after
// it, and a result for a return the thread has left lands nothing.
func (e *Engine) keeperCard(threadID, sig string, run int) {
	if e.Keeper == nil {
		return // a host with no Keeper job writes no cards
	}
	e.keeper.mu.Lock()
	if e.keeper.busy == nil {
		e.keeper.busy, e.keeper.again = map[string]bool{}, map[string]string{}
	}
	if e.keeper.busy[threadID] {
		e.keeper.again[threadID] = fmt.Sprintf("%d\x00%s", run, sig)
		e.keeper.mu.Unlock()
		return
	}
	e.keeper.busy[threadID] = true
	e.keeper.mu.Unlock()
	for {
		made := e.makeKeeperCard(threadID, sig, run)
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsKeeper), Kind: core.KindKeeperMade, Thread: threadID, Args: made}); err != nil {
			log.Printf("thread %s: keeper card: %v", threadID, err)
		}
		e.keeper.mu.Lock()
		next, ok := e.keeper.again[threadID]
		delete(e.keeper.again, threadID)
		if !ok {
			delete(e.keeper.busy, threadID)
			e.keeper.mu.Unlock()
			return
		}
		e.keeper.mu.Unlock()
		fmt.Sscanf(next, "%d", &run)
		_, sig, _ = strings.Cut(next, "\x00")
	}
}

// makeKeeperCard reads the thread and asks the model for its words. The
// facts are not asked for: core renders them when the card lands.
func (e *Engine) makeKeeperCard(threadID, sig string, run int) core.KeeperMade {
	made := core.KeeperMade{For: sig, Run: run}
	th, ok := e.Thread(threadID)
	if !ok {
		made.Error = "no such thread"
		return made
	}
	all := e.keeperVisible()
	made.Related = core.RelatedFacts(&th, all)
	made.Lineage = core.LineageFacts(&th, all)
	if e.Keeper == nil {
		made.Error = "this host has no Keeper job"
		return made
	}
	if err := e.keeperSpend(core.JobKeeper); err != nil {
		made.Error = err.Error()
		return made
	}
	prompt := e.keeperCardPrompt(&th, made)
	ctx, cancel := context.WithTimeout(context.Background(), keeperTimeout)
	defer cancel()
	out, err := e.Keeper(ctx, "card", threadID, prompt)
	if err != nil {
		made.Error = err.Error()
		return made
	}
	w, err := ParseKeeperWords(out)
	if err != nil {
		made.Error = err.Error()
		return made
	}
	made.Words = w
	return made
}

// keeperCardPrompt is what a card call reads: the owner's first ask, the
// thread's records as Fyr's facts, the threads around it, and the tail of
// its conversation (thread_read's cap).
func (e *Engine) keeperCardPrompt(t *core.Thread, made core.KeeperMade) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Thread: %s\n", oneLine(t.Title))
	if p := e.projectNameOf(t); p != "" {
		fmt.Fprintf(&b, "Project: %s\n", p)
	}
	head, _ := e.st.EventsFor(t.ID, 0, 30, false)
	if ask := firstAsk(head); ask != "" {
		fmt.Fprintf(&b, "\nThe owner's first ask:\n%s\n", clipStart(ask, keeperAskChars))
	}
	b.WriteString("\nFyr's facts (true; do not repeat them, do not contradict them):\n")
	for _, l := range append(append(core.KeeperFacts(t), made.Related...), made.Lineage...) {
		fmt.Fprintf(&b, "- %s\n", l.Text)
	}
	for _, c := range t.Changes {
		if c.Dismissed {
			continue
		}
		fmt.Fprintf(&b, "- Change %q", c.Title)
		if p := c.PR; p != nil && p.Number > 0 {
			fmt.Fprintf(&b, " (#%d %s)", p.Number, p.Title)
		}
		b.WriteString("\n")
	}
	if d := core.KeeperSuggest(t, e.Now()); d != nil {
		fmt.Fprintf(&b, "\nThe owner's move now: %s (%s)\n", d.Label, d.Text)
	}
	tail, _ := e.st.EventsFor(t.ID, 0, keeperTailEvents, true)
	fmt.Fprintf(&b, "\nThe end of the conversation:\n%s\n", threadText(tail))
	return b.String()
}

// firstAsk is the owner's first message of the log.
func firstAsk(evs []store.Event) string {
	for _, t := range readTurns(evs) {
		if t.Kind == turnUser {
			s := strings.TrimSpace(t.Text)
			if label, prompt, ok := core.PressBrief(s); ok {
				s = strings.TrimSpace(label + "\n" + prompt)
			}
			if s != "" && !strings.HasPrefix(s, "[Fyr]") {
				return s
			}
		}
	}
	return ""
}

// keeperWire is a line as the model writes it: text and refs as labels.
type keeperWire struct {
	Text string   `json:"text"`
	Refs []string `json:"refs"`
}

func (w keeperWire) line() core.KeeperLine {
	l := core.KeeperLine{Text: w.Text, Kind: core.LineInferred}
	for _, r := range w.Refs {
		l.Refs = append(l.Refs, core.KeeperRef{Label: r})
	}
	return l
}

func wires(ws []keeperWire) []core.KeeperLine {
	var out []core.KeeperLine
	for _, w := range ws {
		out = append(out, w.line())
	}
	return out
}

// ParseKeeperWords reads a card call's answer: one JSON object, perhaps in
// a code fence or after a line of text.
func ParseKeeperWords(out string) (core.KeeperWords, error) {
	var x struct {
		Why      []keeperWire `json:"why"`
		Did      []keeperWire `json:"did"`
		Means    []keeperWire `json:"means"`
		Look     *keeperWire  `json:"look"`
		Decision string       `json:"decision"`
	}
	if err := unmarshalLoose(out, &x); err != nil {
		return core.KeeperWords{}, err
	}
	w := core.KeeperWords{Why: wires(x.Why), Did: wires(x.Did), Means: wires(x.Means), Decision: x.Decision}
	if x.Look != nil && strings.TrimSpace(x.Look.Text) != "" {
		l := x.Look.line()
		w.Look = &l
	}
	return w, nil
}

// unmarshalLoose finds the JSON object in a model's answer.
func unmarshalLoose(out string, v any) error {
	s := strings.TrimSpace(out)
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j < i {
		return errors.New("the model gave no JSON")
	}
	if err := json.Unmarshal([]byte(s[i:j+1]), v); err != nil {
		return fmt.Errorf("the model's JSON: %v", err)
	}
	return nil
}

// --- Tracks ------------------------------------------------------------------

// keeperVisible copies the threads Keeper may speak of: not archived or
// shelved, and not in a project that is quiet now (V0.keeper-now (1): the
// inbox hides those, and so does Keeper, in its tracks, loose ends, brief
// and every prompt).
func (e *Engine) keeperVisible() []*core.Thread {
	ts, _ := e.keeperVisibleKey()
	return ts
}

// keeperVisibleKey is keeperVisible and the quiet projects it left out.
func (e *Engine) keeperVisibleKey() ([]*core.Thread, string) {
	now := e.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	quiet := map[string]bool{}
	out := make([]*core.Thread, 0, len(e.threads))
	for _, t := range e.threads {
		if t.ArchivedAt != nil || t.ShelvedAt != nil {
			continue
		}
		if t.ProjectID != "" {
			q, seen := quiet[t.ProjectID]
			if !seen {
				q = e.quietUntil(t.ProjectID, now) != nil
				quiet[t.ProjectID] = q
			}
			if q {
				continue
			}
		}
		c := *t
		out = append(out, &c)
	}
	var qs []string
	for id, q := range quiet {
		if q {
			qs = append(qs, id)
		}
	}
	sort.Strings(qs)
	return out, strings.Join(qs, ",")
}

// KeeperTracks are the host's tracks of the visible threads, built again
// when a thread, a project's quiet or the owner's edits changed.
func (e *Engine) KeeperTracks() []core.Track {
	ts, quiet := e.keeperVisibleKey()
	e.mu.Lock()
	var rev int64
	for _, r := range e.revs {
		rev += r
	}
	key := fmt.Sprintf("%d/%d/%s", rev, len(e.threads), quiet)
	e.mu.Unlock()
	e.keeper.mu.Lock()
	ed := e.keeperLoad().Edits
	edRaw, _ := json.Marshal(ed)
	key += "/" + string(edRaw)
	if e.keeper.tracks != nil && e.keeper.tracksKey == key {
		tr := e.keeper.tracks
		e.keeper.mu.Unlock()
		return tr
	}
	e.keeper.mu.Unlock()
	tr := core.BuildTracks(ts, ed)
	e.mu.Lock()
	for i := range tr {
		if p := e.projects[tr[i].Project]; p != nil {
			tr[i].ProjectName = p.Name
		}
	}
	e.mu.Unlock()
	e.keeper.mu.Lock()
	e.keeper.tracks, e.keeper.tracksKey = tr, key
	e.keeper.mu.Unlock()
	return tr
}

// keeperScope is what Keeper shows of the tracks now (V0.keeper-now (1)).
func (e *Engine) keeperScope(seenAt time.Time) (core.TrackScope, []core.LooseEnd, []*core.Thread) {
	tracks := e.KeeperTracks()
	ts := e.keeperVisible()
	now := e.Now()
	att := e.keeperAttention(ts)
	loose := core.LooseEnds(ts, tracks, now)
	sc := core.ScopeTracks(tracks, ts, att, loose, seenAt, now)
	shown := map[string]bool{}
	for _, tr := range sc.Tracks {
		shown[tr.ID] = true
	}
	var kept []core.LooseEnd
	for _, le := range loose {
		if shown[le.Track] {
			kept = append(kept, le)
		}
	}
	return sc, kept, ts
}

// keeperAttention is each thread's attention for the owner.
func (e *Engine) keeperAttention(ts []*core.Thread) map[string]core.Attention {
	now := e.Now()
	att := make(map[string]core.Attention, len(ts))
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range ts {
		att[t.ID] = core.ComputeWith(t, e.views[t.ID], now, e.autoMergeOn)
	}
	return att
}

// KeeperView is GET /api/keeper, from this host's anchor.
func (e *Engine) KeeperView() KeeperView { return e.KeeperViewSince(time.Time{}) }

// KeeperViewSince is GET /api/keeper?since=: since is the front's anchor
// (the newest Mark seen of all its hosts), zero for this host's own.
func (e *Engine) KeeperViewSince(since time.Time) KeeperView {
	e.keeper.mu.Lock()
	s := e.keeperLoad()
	b := e.keeperBudgetLocked()
	e.keeper.mu.Unlock()
	anchor := s.SeenAt
	if since.After(anchor) {
		anchor = since
	}
	now := e.Now()
	sc, loose, ts := e.keeperScope(anchor)
	att := e.keeperAttention(ts)
	from := anchor
	if from.IsZero() {
		from = now.Add(-core.LandedWithin)
	}
	v := KeeperView{Tracks: sc.Tracks, Landed: sc.Landed, Headline: sc.Headline, Counts: sc.Counts, LandedSince: sc.Since, Older: sc.Older,
		LooseEnds: loose, Brief: s.Brief, Lane: s.Lane, Grants: s.Grants, SeenAt: s.SeenAt, Budget: b,
		Exceptions: core.Exceptions(ts, now), Projects: core.ProjectOverview(ts, sc, from, now), Settle: core.ReadyToSettle(ts, att, now),
		Anchor: anchor, SeenFront: s.SeenFront}
	e.mu.Lock()
	name := func(id string) string {
		if p := e.projects[id]; p != nil {
			return p.Name
		}
		return ""
	}
	for i := range v.Exceptions {
		v.Exceptions[i].ProjectName = name(v.Exceptions[i].Project)
	}
	for i := range v.Settle {
		v.Settle[i].ProjectName = name(v.Settle[i].Project)
	}
	for i := range v.Projects {
		v.Projects[i].Name = name(v.Projects[i].ID)
	}
	e.mu.Unlock()
	if v.Exceptions == nil {
		v.Exceptions = []core.KeeperException{}
	}
	if v.Projects == nil {
		v.Projects = []core.KeeperProject{}
	}
	if v.Settle == nil {
		v.Settle = []core.KeeperSettle{}
	}
	if v.Tracks == nil {
		v.Tracks = []core.Track{}
	}
	if v.Landed == nil {
		v.Landed = []core.Track{}
	}
	if v.LooseEnds == nil {
		v.LooseEnds = []core.LooseEnd{}
	}
	if v.Lane == nil {
		v.Lane = []KeeperMsg{}
	}
	if v.Grants == nil {
		v.Grants = map[string]string{}
	}
	return v
}

// GrantOf is the level Keeper has on a project: the project's, else the
// default's, else Tidy (the owner's choice for the default).
func GrantOf(s KeeperState, project string) string {
	if g := s.Grants[project]; g != "" {
		return g
	}
	if g := s.Grants[""]; g != "" {
		return g
	}
	return GrantTidy
}

// keeperSet is the owner's host command (core.KindKeeperSet).
func (e *Engine) keeperSet(a map[string]any) (KeeperView, error) {
	op, _ := a["op"].(string)
	str := func(k string) string { s, _ := a[k].(string); return strings.TrimSpace(s) }
	err := e.keeperUpdate(func(s *KeeperState) error {
		switch op {
		case "grant":
			lv := str("level")
			if lv != GrantWatch && lv != GrantTidy && lv != GrantSteer && lv != "" {
				return fmt.Errorf("unknown level %q", lv)
			}
			if s.Grants == nil {
				s.Grants = map[string]string{}
			}
			if lv == "" {
				delete(s.Grants, str("project"))
			} else {
				s.Grants[str("project")] = lv
			}
		case "rename":
			if s.Edits.Names == nil {
				s.Edits.Names = map[string]string{}
			}
			if n := str("title"); n == "" {
				delete(s.Edits.Names, str("track"))
			} else {
				s.Edits.Names[str("track")] = clipStart(oneLine(n), 80)
			}
		case "join":
			th, to := str("thread"), str("to")
			if th == "" || to == "" || th == to {
				return errors.New("join needs a thread and a thread of the track to join")
			}
			if s.Edits.Join == nil {
				s.Edits.Join = map[string]string{}
			}
			s.Edits.Join[th] = to
			delete(s.Edits.Leave, th)
		case "leave":
			th := str("thread")
			if th == "" {
				return errors.New("leave needs a thread")
			}
			if s.Edits.Leave == nil {
				s.Edits.Leave = map[string]bool{}
			}
			s.Edits.Leave[th] = true
			delete(s.Edits.Join, th)
		case "seen":
			// Mark seen (V0.keeper-now (5)): the front sends the same at to
			// every host; an older one never moves the anchor back.
			at := e.Now()
			if raw := str("at"); raw != "" {
				t, err := time.Parse(time.RFC3339, raw)
				if err != nil {
					return fmt.Errorf("seen: at %q is not a time", raw)
				}
				if t.After(at.Add(time.Minute)) {
					t = at // a front's clock ahead of the host's
				}
				at = t
			}
			if at.After(s.SeenAt) {
				s.SeenAt, s.SeenFront = at, clipStart(oneLine(str("front")), 80)
			}
		case "proposal":
			id, st := str("id"), str("state")
			if st != "accepted" && st != "declined" {
				return fmt.Errorf("unknown proposal state %q", st)
			}
			for i := range s.Lane {
				for j := range s.Lane[i].Proposals {
					if p := &s.Lane[i].Proposals[j]; p.ID == id {
						p.State = st
						return nil
					}
				}
			}
			return fmt.Errorf("no proposal %q", id)
		case "clearLane":
			s.Lane = nil
		default:
			return fmt.Errorf("unknown Keeper op %q", op)
		}
		return nil
	})
	if err != nil {
		return KeeperView{}, err
	}
	return e.KeeperView(), nil
}

// --- The brief ---------------------------------------------------------------

// KeeperBriefNow writes the brief of what changed since the owner looked
// (kind return, morning or wrap), V0.keeper-now (4): at most three lines,
// only of tracks in motion that changed, each its next step from facts;
// the tracks that landed are a count, never a line each. With Keeper, the
// facts take two lines and the model one. With no change there is no call.
func (e *Engine) KeeperBriefNow(ctx context.Context, kind string) (*KeeperBrief, error) {
	switch kind {
	case "return", "morning", "wrap":
	default:
		return nil, fmt.Errorf("unknown brief %q", kind)
	}
	e.keeper.mu.Lock()
	seen := e.keeperLoad().SeenAt
	e.keeper.mu.Unlock()
	now := e.Now()
	since := seen
	if kind == "wrap" || since.IsZero() {
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	}
	sc, _, _ := e.keeperScope(seen)
	var changed []core.Track
	for _, tr := range sc.Tracks {
		if tr.ChangedAt.After(since) {
			changed = append(changed, tr)
		}
	}
	landed := 0
	for _, tr := range sc.Landed {
		if tr.ChangedAt.After(since) {
			landed++
		}
	}
	br := &KeeperBrief{Kind: kind, Since: since, At: now, Landed: landed}
	facts := keeperBriefLines
	if e.Keeper != nil && len(changed) > 0 {
		facts = keeperBriefLines - 1
	}
	for _, tr := range changed { // in the Now card's order: waits, stuck, moving
		if len(br.Lines) == facts {
			br.More++
			continue
		}
		text := tr.Title
		if tr.Next != nil {
			text += ": " + strings.TrimSuffix(tr.Next.Text, ".")
		}
		var refs []core.KeeperRef
		if len(tr.Facts) > 0 {
			refs = tr.Facts[0].Refs
		}
		refs = append(refs, core.KeeperRef{Kind: "track", Label: tr.Title, ID: tr.ID})
		br.Lines = append(br.Lines, core.KeeperLine{Text: text + ".", Kind: core.LineFact, Refs: refs})
	}
	if len(changed) > 0 && e.Keeper != nil {
		if err := e.keeperSpend(core.JobKeeperLane); err != nil {
			br.Error = err.Error()
		} else {
			e.keeper.lane.Lock()
			out, err := e.keeperCallLane(ctx, "brief", e.keeperBriefPrompt(kind, since, changed, sc))
			e.keeper.lane.Unlock()
			var x struct {
				Lines []keeperWire `json:"lines"`
			}
			switch {
			case err != nil:
				br.Error = err.Error()
			case unmarshalLoose(out, &x) != nil:
				br.Error = "the model gave no brief"
			default:
				known := keeperTrackRefs(sc.Tracks)
				for _, w := range x.Lines {
					if len(br.Lines) >= keeperBriefLines {
						break
					}
					l := w.line()
					l.Text = oneLine(l.Text)
					if l.Text == "" {
						continue
					}
					l.Refs = filterRefs(l.Refs, known)
					br.Lines = append(br.Lines, l)
				}
			}
		}
	}
	err := e.keeperUpdate(func(s *KeeperState) error { s.Brief = br; return nil })
	return br, err
}

func (e *Engine) keeperCallLane(ctx context.Context, task, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, keeperTimeout)
	defer cancel()
	return e.Keeper(ctx, task, "", prompt)
}

func (e *Engine) keeperBriefPrompt(kind string, since time.Time, changed []core.Track, sc core.TrackScope) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Brief: %s. The owner last looked at %s; it is now %s.\n\n", kind, since.Local().Format("Mon 15:04"), e.Now().Local().Format("Mon 15:04"))
	b.WriteString("Tracks in motion that changed since then (Fyr's facts):\n")
	for _, tr := range changed {
		e.writeTrack(&b, tr)
	}
	if n := len(sc.Landed); n > 0 {
		fmt.Fprintf(&b, "\n%d tracks landed since %s:", n, sc.Since.Local().Format("Mon 15:04"))
		for i, tr := range sc.Landed {
			if i == 8 {
				b.WriteString(" …")
				break
			}
			fmt.Fprintf(&b, " %q;", tr.Title)
		}
		b.WriteString("\n")
	}
	if kind == "wrap" {
		b.WriteString("\nTracks still going:\n")
		for _, tr := range sc.Tracks {
			if tr.ChangedAt.After(since) {
				continue // listed above
			}
			e.writeTrack(&b, tr)
		}
	}
	return b.String()
}

// writeTrack is a track as a prompt reads it: its title, project, stage,
// motion and next step, its ages, Fyr's facts and its threads by title with
// their ages (V0.keeper-now (2): the model knows how old a thread is and
// names it by its title). Ids are given only for refs and proposals.
func (e *Engine) writeTrack(b *strings.Builder, tr core.Track) {
	now := e.Now()
	fmt.Fprintf(b, "- track %s %q", tr.ID, tr.Title)
	if tr.ProjectName != "" {
		fmt.Fprintf(b, " in project %q", tr.ProjectName)
	}
	fmt.Fprintf(b, ", stage %s", tr.Stage)
	if tr.Motion != "" {
		fmt.Fprintf(b, ", %s", tr.Motion)
	}
	fmt.Fprintf(b, "; started %s ago, last activity %s ago", agoWords(now.Sub(tr.StartedAt)), agoWords(now.Sub(tr.ChangedAt)))
	if tr.Next != nil {
		fmt.Fprintf(b, "; next: %s (waits on %s)", tr.Next.Text, tr.Next.Who)
	}
	for _, f := range tr.Facts {
		fmt.Fprintf(b, "; %s", f.Text)
	}
	for _, l := range tr.Loose {
		fmt.Fprintf(b, "; loose end: %s", l.Text)
	}
	if tr.Line != nil {
		fmt.Fprintf(b, "; Keeper read: %s", tr.Line.Text)
	}
	e.mu.Lock()
	for _, id := range tr.Threads {
		if t := e.threads[id]; t != nil {
			att := core.ComputeWith(t, e.views[id], now, e.autoMergeOn)
			fmt.Fprintf(b, "\n    thread %q (id %s): %s", oneLine(t.Title), id, att.State)
			if att.Reason != "" {
				fmt.Fprintf(b, " (%s)", oneLine(att.Reason))
			}
			fmt.Fprintf(b, "; started %s ago, last activity %s ago", agoWords(now.Sub(t.CreatedAt)), agoWords(now.Sub(t.ActivityAt)))
			if t.Summary != "" {
				fmt.Fprintf(b, "; last: %s", clipStart(oneLine(t.Summary), 160))
			}
		}
	}
	e.mu.Unlock()
	b.WriteString("\n")
}

// agoWords is a duration as a prompt says it: "5 min", "2 h", "3 d".
func agoWords(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d d", int(d/(24*time.Hour)))
}

func keeperTrackRefs(tracks []core.Track) map[string]core.KeeperRef {
	out := map[string]core.KeeperRef{}
	for _, tr := range tracks {
		out[tr.ID] = core.KeeperRef{Kind: "track", Label: tr.Title, ID: tr.ID}
		for _, c := range tr.Changes {
			if c.PR > 0 {
				n := fmt.Sprintf("#%d", c.PR)
				out[n] = core.KeeperRef{Kind: "pr", Label: core.PRLabel(c.Repo, c.PR), URL: c.URL, Thread: c.Thread}
			}
		}
		for _, id := range tr.Threads {
			label := tr.Titles[id] // a thread is named by its title, never its id (V0.keeper-now (2))
			if label == "" {
				label = "a thread"
			}
			out[id] = core.KeeperRef{Kind: "thread", Label: label, Thread: id}
		}
	}
	return out
}

func filterRefs(rs []core.KeeperRef, known map[string]core.KeeperRef) []core.KeeperRef {
	var out []core.KeeperRef
	for _, r := range rs {
		if k, ok := known[strings.TrimSpace(r.Label)]; ok && len(out) < 4 {
			out = append(out, k)
		}
	}
	return out
}

// --- The lane ----------------------------------------------------------------

// KeeperAsk answers the owner in the lane (V0.keeper-lane): from the tracks,
// the brief, the rows and, for a track asked about, capped reads of its
// threads. Proposals are kept only when the project's grant allows them;
// Keeper's acts always wait for the owner's Accept.
func (e *Engine) KeeperAsk(ctx context.Context, text, track string) (KeeperMsg, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return KeeperMsg{}, errors.New("the question has no text")
	}
	if r := []rune(text); len(r) > 2000 {
		text = string(r[:2000])
	}
	if e.Keeper == nil {
		return KeeperMsg{}, errors.New("this host has no Keeper job")
	}
	now := e.Now()
	mine := KeeperMsg{ID: NewID("km_"), From: "owner", Text: text, Track: track, At: now}
	if err := e.keeperUpdate(func(s *KeeperState) error { s.Lane = append(s.Lane, mine); return nil }); err != nil {
		return KeeperMsg{}, err
	}
	reply := KeeperMsg{ID: NewID("km_"), From: "keeper", At: now}
	if err := e.keeperSpend(core.JobKeeperLane); err != nil {
		reply.Error = err.Error()
	} else {
		e.keeper.mu.Lock()
		st := e.keeperLoad()
		e.keeper.mu.Unlock()
		sc, loose, _ := e.keeperScope(st.SeenAt)
		// The model reads the tracks in scope, and a track asked about even
		// when it is out of scope (it is not in a quiet project: those are in
		// no track).
		tracks := append(append([]core.Track{}, sc.Tracks...), sc.Landed...)
		if track != "" && !slices.ContainsFunc(tracks, func(tr core.Track) bool { return tr.ID == track }) {
			for _, tr := range e.KeeperTracks() {
				if tr.ID == track {
					tracks = append(tracks, tr)
				}
			}
		}
		e.keeper.lane.Lock()
		out, err := e.keeperCallLane(ctx, "lane", e.keeperLanePrompt(text, track, tracks, loose, st))
		e.keeper.lane.Unlock()
		if err != nil {
			reply.Error = err.Error()
		} else if err := e.parseLaneAnswer(out, tracks, st, &reply); err != nil {
			reply.Error = err.Error()
		}
	}
	reply.At = e.Now()
	err := e.keeperUpdate(func(s *KeeperState) error { s.Lane = append(s.Lane, reply); return nil })
	return reply, err
}

func (e *Engine) keeperLanePrompt(text, track string, tracks []core.Track, loose []core.LooseEnd, st KeeperState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "It is %s.\n\nThe tracks in motion and those landed in the last day (Fyr's facts; older settled work is not listed):\n", e.Now().Local().Format("Mon 2 Jan 15:04"))
	titles := map[string]string{}
	for _, tr := range tracks {
		e.writeTrack(&b, tr)
		fmt.Fprintf(&b, "    grant: %s\n", GrantOf(st, e.trackProject(tr)))
		for id, t := range tr.Titles {
			titles[id] = t
		}
	}
	if len(loose) > 0 {
		b.WriteString("\nLoose ends:\n")
		for _, l := range loose {
			fmt.Fprintf(&b, "- thread %q (id %s): %s\n", titles[l.Thread], l.Thread, l.Line.Text)
		}
	}
	if st.Brief != nil {
		b.WriteString("\nThe last brief:\n")
		for _, l := range st.Brief.Lines {
			fmt.Fprintf(&b, "- %s\n", l.Text)
		}
	}
	// A track asked about: capped reads of its threads (thread_read's cap
	// over all of them, not each).
	for _, tr := range tracks {
		if tr.ID != track {
			continue
		}
		budget := 8000
		for _, id := range tr.Threads {
			if budget <= 0 {
				break
			}
			tail, _ := e.st.EventsFor(id, 0, 120, true)
			s := core.TruncTail(threadText(tail), min(budget, 3000))
			budget -= len(s)
			fmt.Fprintf(&b, "\nThe end of thread %q (id %s):\n%s\n", tr.Titles[id], id, s)
		}
	}
	// The lane so far, newest last.
	n := len(st.Lane)
	from := max(0, n-10)
	b.WriteString("\nThe lane so far:\n")
	for _, m := range st.Lane[from:] {
		if m.From == "owner" {
			fmt.Fprintf(&b, "Owner: %s\n", m.Text)
			continue
		}
		for _, l := range m.Lines {
			fmt.Fprintf(&b, "Keeper: %s\n", l.Text)
		}
	}
	return b.String()
}

// trackProject is the project of a track's first thread.
func (e *Engine) trackProject(tr core.Track) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range tr.Threads {
		if t := e.threads[id]; t != nil {
			return t.ProjectID
		}
	}
	return ""
}

// laneProposals are the acts a grant allows Keeper to propose: none on
// Watch; settle, snooze, pin, nudge, join and merge (always the owner's
// press) on Tidy; plans of new threads on Steer.
func laneAllowed(grant, action string) bool {
	switch action {
	case "settle", "snooze", "pin", "nudge", "join", "merge":
		return grant == GrantTidy || grant == GrantSteer
	case "plan":
		return grant == GrantSteer
	}
	return false
}

func (e *Engine) parseLaneAnswer(out string, tracks []core.Track, st KeeperState, reply *KeeperMsg) error {
	var x struct {
		Lines     []keeperWire `json:"lines"`
		Tracks    []string     `json:"tracks"`
		Proposals []struct {
			Action  string       `json:"action"`
			Threads []string     `json:"threads"`
			Why     string       `json:"why"`
			Text    string       `json:"text"`
			Track   string       `json:"track"`
			Plan    []KeeperStep `json:"plan"`
		} `json:"proposals"`
	}
	if err := unmarshalLoose(out, &x); err != nil {
		return err
	}
	known := keeperTrackRefs(tracks)
	for _, w := range x.Lines {
		l := w.line()
		l.Text = strings.TrimSpace(l.Text)
		if l.Text == "" {
			continue
		}
		l.Refs = filterRefs(l.Refs, known)
		reply.Lines = append(reply.Lines, l)
	}
	trackByID := map[string]core.Track{}
	for _, tr := range tracks {
		trackByID[tr.ID] = tr
	}
	for _, id := range x.Tracks {
		if tr, ok := trackByID[id]; ok && len(reply.Tracks) < 3 {
			reply.Tracks = append(reply.Tracks, id)
			reply.TrackTitles = append(reply.TrackTitles, tr.Title)
		}
	}
	// Only a thread Keeper may speak of: not in a quiet project.
	threadProject, threadTitle := map[string]string{}, map[string]string{}
	for _, t := range e.keeperVisible() {
		threadProject[t.ID], threadTitle[t.ID] = t.ProjectID, t.Title
	}
	for _, p := range x.Proposals {
		kp := KeeperProposal{ID: NewID("kp_"), Action: p.Action, Why: oneLine(p.Why), Text: strings.TrimSpace(p.Text), Track: p.Track}
		project := ""
		for _, id := range p.Threads {
			if pr, ok := threadProject[id]; ok {
				kp.Threads = append(kp.Threads, id)
				kp.Titles = append(kp.Titles, threadTitle[id])
				project = pr
			}
		}
		if tr, ok := trackByID[p.Track]; ok && project == "" {
			project = e.trackProject(tr)
		}
		if !laneAllowed(GrantOf(st, project), p.Action) {
			continue
		}
		switch p.Action {
		case "plan":
			for _, s := range p.Plan {
				if strings.TrimSpace(s.Prompt) != "" && strings.TrimSpace(s.Cwd) != "" && len(kp.Plan) < 5 {
					kp.Plan = append(kp.Plan, KeeperStep{Title: oneLine(s.Title), Prompt: strings.TrimSpace(s.Prompt), Cwd: strings.TrimSpace(s.Cwd)})
				}
			}
			if len(kp.Plan) == 0 {
				continue
			}
		case "nudge":
			if kp.Text == "" || len(kp.Threads) != 1 {
				continue
			}
		case "join":
			if len(kp.Threads) != 2 {
				continue
			}
		default:
			if len(kp.Threads) == 0 {
				continue
			}
			if p.Action == "settle" && len(kp.Threads) > 5 {
				kp.Threads, kp.Titles = kp.Threads[:5], kp.Titles[:5] // more than 5 at once is a proposal per five
			}
		}
		reply.Proposals = append(reply.Proposals, kp)
	}
	if len(reply.Lines) == 0 && len(reply.Proposals) == 0 {
		return errors.New("the model gave no answer")
	}
	return nil
}

// projectNameOf is projectName under the lock.
func (e *Engine) projectNameOf(t *core.Thread) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.projectName(t)
}
