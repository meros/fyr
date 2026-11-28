package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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

	// keeperBriefLines caps a brief (round 3: five lines, then "and N more").
	keeperBriefLines = 5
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
	// SeenAt is when the owner last looked at the Keeper view: the brief and
	// the tracks' dots are "since you looked".
	SeenAt time.Time `json:"seenAt,omitzero"`
}

// KeeperBrief is the brief of what changed since the owner looked.
type KeeperBrief struct {
	Kind  string            `json:"kind"` // return, morning, wrap
	Since time.Time         `json:"since"`
	At    time.Time         `json:"at"`
	Lines []core.KeeperLine `json:"lines"`
	// More is how many changed tracks the lines leave out.
	More  int    `json:"more,omitempty"`
	Error string `json:"error,omitempty"`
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
	At        time.Time         `json:"at"`
	Error     string            `json:"error,omitempty"`
}

// KeeperProposal is an act Keeper proposes; the owner's Accept runs it with
// the owner's own commands (settle, snooze and pin with their undo; a
// nudge is a message; a plan starts threads). Keeper never runs it itself,
// never answers a question and never approves.
type KeeperProposal struct {
	ID      string   `json:"id"`
	Action  string   `json:"action"` // settle, snooze, pin, nudge, merge, plan, join
	Threads []string `json:"threads,omitempty"`
	Why     string   `json:"why"`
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

// KeeperView is GET /api/keeper.
type KeeperView struct {
	Tracks    []core.Track      `json:"tracks"`
	LooseEnds []core.LooseEnd   `json:"looseEnds"`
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
	all := e.keeperThreads()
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

// keeperThreads copies the host's threads.
func (e *Engine) keeperThreads() []*core.Thread {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*core.Thread, 0, len(e.threads))
	for _, t := range e.threads {
		c := *t
		out = append(out, &c)
	}
	return out
}

// KeeperTracks are the host's tracks, built again when a thread or the
// owner's edits changed.
func (e *Engine) KeeperTracks() []core.Track {
	e.mu.Lock()
	var rev int64
	for _, r := range e.revs {
		rev += r
	}
	key := fmt.Sprintf("%d/%d", rev, len(e.threads))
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
	tr := core.BuildTracks(e.keeperThreads(), ed)
	e.keeper.mu.Lock()
	e.keeper.tracks, e.keeper.tracksKey = tr, key
	e.keeper.mu.Unlock()
	return tr
}

// KeeperView is GET /api/keeper.
func (e *Engine) KeeperView() KeeperView {
	tracks := e.KeeperTracks()
	ts := e.keeperThreads()
	e.keeper.mu.Lock()
	s := e.keeperLoad()
	b := e.keeperBudgetLocked()
	e.keeper.mu.Unlock()
	v := KeeperView{Tracks: tracks, LooseEnds: core.LooseEnds(ts, tracks, e.Now()), Brief: s.Brief, Lane: s.Lane, Grants: s.Grants, SeenAt: s.SeenAt, Budget: b}
	if v.Tracks == nil {
		v.Tracks = []core.Track{}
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
			s.SeenAt = e.Now()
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
// (kind return, morning or wrap): the changed tracks' facts, at most five
// lines, then Keeper's inferred lines. With no change there is no call.
func (e *Engine) KeeperBriefNow(ctx context.Context, kind string) (*KeeperBrief, error) {
	switch kind {
	case "return", "morning", "wrap":
	default:
		return nil, fmt.Errorf("unknown brief %q", kind)
	}
	e.keeper.mu.Lock()
	since := e.keeperLoad().SeenAt
	e.keeper.mu.Unlock()
	now := e.Now()
	if kind == "wrap" || since.IsZero() {
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	}
	tracks := e.KeeperTracks()
	var changed []core.Track
	for _, tr := range tracks {
		if tr.ChangedAt.After(since) {
			changed = append(changed, tr)
		}
	}
	sort.SliceStable(changed, func(i, j int) bool { return changed[i].ChangedAt.After(changed[j].ChangedAt) })
	br := &KeeperBrief{Kind: kind, Since: since, At: now}
	for _, tr := range changed {
		if len(br.Lines) == keeperBriefLines {
			br.More++
			continue
		}
		text := tr.Title + ": " + tr.Stage
		var refs []core.KeeperRef
		if len(tr.Facts) > 0 {
			text += ", " + strings.TrimSuffix(tr.Facts[0].Text, ".")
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
			out, err := e.keeperCallLane(ctx, "brief", e.keeperBriefPrompt(kind, since, changed, tracks))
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
				known := keeperTrackRefs(tracks)
				for _, w := range x.Lines {
					if len(br.Lines) >= keeperBriefLines+2 {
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

func (e *Engine) keeperBriefPrompt(kind string, since time.Time, changed, all []core.Track) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Brief: %s. The owner last looked at %s; it is now %s.\n\n", kind, since.Local().Format("Mon 15:04"), e.Now().Local().Format("Mon 15:04"))
	b.WriteString("Tracks that changed since then (Fyr's facts):\n")
	for _, tr := range changed {
		e.writeTrack(&b, tr)
	}
	if kind == "wrap" {
		b.WriteString("\nTracks still going:\n")
		for _, tr := range all {
			if tr.Stage != core.StageSettled && tr.Stage != core.StageLive {
				e.writeTrack(&b, tr)
			}
		}
	}
	return b.String()
}

func (e *Engine) writeTrack(b *strings.Builder, tr core.Track) {
	fmt.Fprintf(b, "- track %s %q, stage %s", tr.ID, tr.Title, tr.Stage)
	for _, f := range tr.Facts {
		fmt.Fprintf(b, "; %s", f.Text)
	}
	if tr.Line != nil {
		fmt.Fprintf(b, "; Keeper read: %s", tr.Line.Text)
	}
	e.mu.Lock()
	for _, id := range tr.Threads {
		if t := e.threads[id]; t != nil {
			att := core.ComputeWith(t, e.views[id], e.Now(), e.autoMergeOn)
			fmt.Fprintf(b, "\n    thread %s %q: %s", id, oneLine(t.Title), att.State)
			if att.Reason != "" {
				fmt.Fprintf(b, " (%s)", oneLine(att.Reason))
			}
			if t.Summary != "" {
				fmt.Fprintf(b, "; last: %s", clipStart(oneLine(t.Summary), 160))
			}
		}
	}
	e.mu.Unlock()
	b.WriteString("\n")
}

func keeperTrackRefs(tracks []core.Track) map[string]core.KeeperRef {
	out := map[string]core.KeeperRef{}
	for _, tr := range tracks {
		out[tr.ID] = core.KeeperRef{Kind: "track", Label: tr.Title, ID: tr.ID}
		for _, c := range tr.Changes {
			if c.PR > 0 {
				n := fmt.Sprintf("#%d", c.PR)
				out[n] = core.KeeperRef{Kind: "pr", Label: n, URL: c.URL, Thread: c.Thread}
			}
		}
		for _, id := range tr.Threads {
			out[id] = core.KeeperRef{Kind: "thread", Label: id, Thread: id}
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
		tracks := e.KeeperTracks()
		e.keeper.mu.Lock()
		st := e.keeperLoad()
		e.keeper.mu.Unlock()
		e.keeper.lane.Lock()
		out, err := e.keeperCallLane(ctx, "lane", e.keeperLanePrompt(text, track, tracks, st))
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

func (e *Engine) keeperLanePrompt(text, track string, tracks []core.Track, st KeeperState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "It is %s.\n\nThe tracks (Fyr's facts):\n", e.Now().Local().Format("Mon 2 Jan 15:04"))
	for _, tr := range tracks {
		if tr.Stage == core.StageSettled && track != tr.ID {
			continue
		}
		e.writeTrack(&b, tr)
		fmt.Fprintf(&b, "    grant: %s\n", GrantOf(st, e.trackProject(tr)))
	}
	ts := e.keeperThreads()
	if le := core.LooseEnds(ts, tracks, e.Now()); len(le) > 0 {
		b.WriteString("\nLoose ends:\n")
		for _, l := range le {
			fmt.Fprintf(&b, "- thread %s: %s\n", l.Thread, l.Line.Text)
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
			fmt.Fprintf(&b, "\nThe end of thread %s:\n%s\n", id, s)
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
		if _, ok := trackByID[id]; ok && len(reply.Tracks) < 3 {
			reply.Tracks = append(reply.Tracks, id)
		}
	}
	e.mu.Lock()
	threadProject := map[string]string{}
	for id, t := range e.threads {
		threadProject[id] = t.ProjectID
	}
	e.mu.Unlock()
	for _, p := range x.Proposals {
		kp := KeeperProposal{ID: NewID("kp_"), Action: p.Action, Why: oneLine(p.Why), Text: strings.TrimSpace(p.Text), Track: p.Track}
		project := ""
		for _, id := range p.Threads {
			if pr, ok := threadProject[id]; ok {
				kp.Threads = append(kp.Threads, id)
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
				kp.Threads = kp.Threads[:5] // more than 5 at once is a proposal per five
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
