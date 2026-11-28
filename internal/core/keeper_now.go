package core

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The Now card (V0.keeper-now): Keeper shows what moves, not every goal the
// host ever had. ScopeTracks keeps the tracks in motion, folds those that
// landed since the owner looked (never older than LandedWithin) into one
// list, and drops the rest: settled before that, or idle past IdleAfter
// with nothing waiting on the owner. Each kept track gets its motion, its
// next line from facts and its loose ends. Like the tracks, it is pure.

// Track motions, in the order the Now card lists them.
const (
	MotionWaits  = "waits"     // a thread waits for the owner
	MotionStuck  = "stuck"     // a failure, a red CI no agent works on, a loose end
	MotionMoving = "moving"    // an agent or CI is at work
	MotionIdle   = "idle"      // not done, nothing running, nothing asked
	MotionLanded = StageLanded // every change landed, or every thread settled
)

const (
	// LandedWithin bounds how far back a landed track is still news.
	LandedWithin = 24 * time.Hour
	// IdleAfter is how long a track may sit with nothing running and
	// nothing asked before it is an old experiment Keeper does not show.
	IdleAfter = 7 * 24 * time.Hour
)

// TrackNext is a track's one next line, from facts: who it waits on and for
// what, and the action Fyr already has for the owner's press.
type TrackNext struct {
	Text string `json:"text"`
	// Who: owner, agent, ci or none.
	Who string `json:"who"`
	// Action: merge (opens the thread where the PR's merge ask is), answer
	// (a question), retry, settle, pr (the PR's page), open (the thread).
	Action   string `json:"action"`
	Label    string `json:"label"`
	Thread   string `json:"thread,omitempty"`
	Change   string `json:"change,omitempty"`
	Decision string `json:"decision,omitempty"`
	PR       int    `json:"pr,omitempty"`
	URL      string `json:"url,omitempty"`
}

// KeeperCounts are the Now card's counts.
type KeeperCounts struct {
	Waits  int `json:"waits"`
	Stuck  int `json:"stuck"`
	Moving int `json:"moving"`
	Idle   int `json:"idle"`
	Landed int `json:"landed"`
}

// TrackScope is what Keeper shows of the tracks.
type TrackScope struct {
	// Tracks are the tracks in motion: waits, stuck, moving, idle, each in
	// the order they started (V0.stable-groups).
	Tracks []Track
	// Landed are the tracks that landed since Since.
	Landed []Track
	Counts KeeperCounts
	// Older is how many tracks are left out as idle past IdleAfter.
	Older int
	// Since is where "landed" starts: the owner's last look, never more
	// than LandedWithin ago.
	Since time.Time
	// Headline is the card's one line from the counts.
	Headline string
}

// LandedSince is the start of the landed fold: the owner's last look, but
// never more than LandedWithin before now.
func LandedSince(seenAt, now time.Time) time.Time {
	since := now.Add(-LandedWithin)
	if seenAt.After(since) && !seenAt.After(now) {
		return seenAt
	}
	return since
}

// ScopeTracks keeps the tracks Keeper shows. att is each thread's
// attention; loose the loose ends; ts the threads the tracks were built
// from.
func ScopeTracks(tracks []Track, ts []*Thread, att map[string]Attention, loose []LooseEnd, seenAt, now time.Time) TrackScope {
	byID := make(map[string]*Thread, len(ts))
	for _, t := range ts {
		byID[t.ID] = t
	}
	looseOf := map[string][]LooseEnd{}
	for _, le := range loose {
		looseOf[le.Track] = append(looseOf[le.Track], le)
	}
	sc := TrackScope{Since: LandedSince(seenAt, now)}
	buckets := map[string][]Track{}
	for _, tr := range tracks {
		var ms []*Thread
		for _, id := range tr.Threads {
			if t := byID[id]; t != nil {
				ms = append(ms, t)
			}
		}
		if len(ms) == 0 {
			continue
		}
		les := looseOf[tr.ID]
		tr.Loose = nil
		for _, le := range les {
			tr.Loose = append(tr.Loose, le.Line)
		}
		tr.Motion, tr.Next = trackMotion(tr, ms, att, les, now)
		switch tr.Motion {
		case MotionLanded:
			if !tr.ChangedAt.After(sc.Since) {
				continue
			}
			sc.Landed = append(sc.Landed, tr)
			sc.Counts.Landed++
			continue
		case MotionIdle:
			if now.Sub(tr.ChangedAt) > IdleAfter {
				sc.Older++
				continue
			}
			sc.Counts.Idle++
		case MotionWaits:
			sc.Counts.Waits++
		case MotionStuck:
			sc.Counts.Stuck++
		case MotionMoving:
			sc.Counts.Moving++
		}
		buckets[tr.Motion] = append(buckets[tr.Motion], tr)
	}
	for _, m := range []string{MotionWaits, MotionStuck, MotionMoving, MotionIdle} {
		sc.Tracks = append(sc.Tracks, buckets[m]...)
	}
	sc.Headline = Headline(sc.Counts, sc.Since, seenAt)
	return sc
}

// Headline is the Now card's line from its counts: "2 wait for you · 3
// moving · 5 landed since you looked", or "Nothing waits for you".
func Headline(c KeeperCounts, since, seenAt time.Time) string {
	var parts []string
	switch c.Waits {
	case 0:
		parts = append(parts, "Nothing waits for you")
	case 1:
		parts = append(parts, "1 waits for you")
	default:
		parts = append(parts, fmt.Sprintf("%d wait for you", c.Waits))
	}
	if c.Stuck > 0 {
		parts = append(parts, fmt.Sprintf("%d stuck", c.Stuck))
	}
	if c.Moving > 0 {
		parts = append(parts, fmt.Sprintf("%d moving", c.Moving))
	}
	if c.Landed > 0 {
		if !seenAt.IsZero() && since.Equal(seenAt) {
			parts = append(parts, fmt.Sprintf("%d landed since you looked", c.Landed))
		} else {
			parts = append(parts, fmt.Sprintf("%d landed in the last day", c.Landed))
		}
	}
	return strings.Join(parts, " · ")
}

// trackMotion is where a track is and its next line.
func trackMotion(tr Track, ms []*Thread, att map[string]Attention, loose []LooseEnd, now time.Time) (string, *TrackNext) {
	// The owner's move first: a question, an approval, a merge, a settle
	// offer (Your move's answer and approve groups).
	for _, t := range ms {
		if a := att[t.ID]; a.Section == NeedsYou && a.Group != GroupUnblock {
			return MotionWaits, waitsNext(t, a, now)
		}
	}
	// Stuck: a loose end, a failure, a red CI no agent works on.
	if len(loose) > 0 {
		le := loose[0]
		return MotionStuck, &TrackNext{Text: le.Line.Text, Who: "owner", Action: "open", Label: "Open", Thread: le.Thread}
	}
	running := false
	for _, t := range ms {
		if t.Running || att[t.ID].Section == WorkingSec {
			running = true
		}
	}
	for _, t := range ms {
		if a := att[t.ID]; a.Section == NeedsYou && a.Group == GroupUnblock {
			n := &TrackNext{Text: reasonOf(a, "It is stuck."), Who: "owner", Action: "open", Label: "Open", Thread: t.ID}
			if t.Failure != nil {
				n.Action, n.Label = "retry", "Retry"
			}
			return MotionStuck, n
		}
	}
	if !running {
		for _, t := range ms {
			for _, c := range keeperChanges(t) {
				if p := c.PR; p != nil && p.State == "OPEN" && p.Checks == ChecksFail {
					return MotionStuck, &TrackNext{Text: "CI failed on #" + strconv.Itoa(p.Number) + ".", Who: "owner", Action: "open", Label: "Open",
						Thread: t.ID, Change: c.ID, PR: p.Number, URL: p.URL}
				}
			}
		}
	}
	if running {
		for _, t := range ms {
			a := att[t.ID]
			if !t.Running && a.Section != WorkingSec {
				continue
			}
			n := &TrackNext{Text: "Agent working.", Who: "agent", Action: "open", Label: "Open", Thread: t.ID}
			if r := strings.TrimSpace(a.Reason); r != "" && !t.Running {
				n.Text = sentence(r)
				if strings.HasPrefix(r, "Waiting for CI") {
					n.Who = "ci"
				}
			}
			return MotionMoving, n
		}
	}
	last := ms[0]
	for _, t := range ms {
		if t.ActivityAt.After(last.ActivityAt) {
			last = t
		}
	}
	switch tr.Stage {
	case StageSettled, StageLanded, StageLive:
		text := "Landed."
		if len(tr.Facts) > 0 {
			text = tr.Facts[0].Text
		}
		return MotionLanded, &TrackNext{Text: text, Who: "none", Action: "open", Label: "Open", Thread: last.ID}
	}
	return MotionIdle, &TrackNext{Text: "No agent is running and nothing waits for you.", Who: "none", Action: "open", Label: "Open", Thread: last.ID}
}

// waitsNext is the next line of a thread that waits for the owner: the
// card's suggestion (Merge #18, Settle, Retry) with the row's reason.
func waitsNext(t *Thread, a Attention, now time.Time) *TrackNext {
	n := &TrackNext{Who: "owner", Thread: t.ID, Action: "open", Label: "Open", Text: reasonOf(a, "It waits for you.")}
	if a.Group == GroupAnswer {
		n.Action, n.Label, n.Text = "answer", "Answer", "A question waits for you."
		if s := strings.TrimSpace(a.Subject); s != "" {
			n.Text = "Question: " + sentence(s)
		}
		return n
	}
	d := KeeperSuggest(t, now)
	if d == nil {
		return n
	}
	n.Action, n.Label, n.Change, n.Decision, n.URL = d.Action, decisionWord(d), d.Change, d.Decision, d.URL
	var ch *Change
	if d.Change != "" {
		ch = FindChange(t, d.Change)
	}
	if ch != nil && ch.PR != nil {
		n.PR = ch.PR.Number
	}
	if (d.Action == "decision" && strings.HasPrefix(d.Label, "Merge")) || a.Word == "Merge" {
		n.Action = "merge"
		if n.PR > 0 {
			n.Label = "Merge #" + strconv.Itoa(n.PR)
		}
	}
	if n.Action == "merge" && n.PR > 0 {
		n.Text = "Merge #" + strconv.Itoa(n.PR) + " — " + ciWord(ch) + "."
	}
	return n
}

func decisionWord(d *KeeperDecision) string {
	if d.Label != "" {
		return d.Label
	}
	return "Open"
}

func ciWord(c *Change) string {
	if c == nil || c.PR == nil {
		return "ready"
	}
	switch c.PR.Checks {
	case ChecksPass:
		return "CI green"
	case ChecksFail:
		return "CI failed"
	case ChecksPending:
		return "CI running"
	}
	return "no checks"
}

func reasonOf(a Attention, or string) string {
	if r := strings.TrimSpace(a.Reason); r != "" {
		return sentence(r)
	}
	return or
}

func sentence(s string) string {
	s = cleanLine(s)
	if s == "" || strings.ContainsAny(s[len(s)-1:], ".!?…") {
		return s
	}
	return s + "."
}

// --- The Now card's content (V0.keeper-now (5)) -----------------------------

// KeeperException is trouble a single inbox row cannot show: an order
// between threads, or work settled or merged that is not finished. Its
// button only opens a thread (the thread's own merge ask, PR or retry).
type KeeperException struct {
	// Key is stable while the trouble lasts: its kind, thread and change.
	Key  string `json:"key"`
	Kind string `json:"kind"` // stack-fails, settled-conflict, settled-ci, settled-open, not-live
	// Title is a plain verb with thread titles as nouns; Text the facts;
	// Small the PR numbers, secondary.
	Title string `json:"title"`
	Text  string `json:"text"`
	Small string `json:"small,omitempty"`
	// Bad: trouble (settled but, not live), drawn in the warn colour.
	Bad bool `json:"bad,omitempty"`
	// Thread is the thread the button opens, Button its words.
	Thread string `json:"thread"`
	Button string `json:"button"`
	// Threads are every thread it names.
	Threads     []string        `json:"threads"`
	Project     string          `json:"project,omitempty"`
	ProjectName string          `json:"projectName,omitempty"`
	Inferred    *KeeperInferred `json:"inferred,omitempty"`
}

// KeeperInferred is one line of Keeper's reading, with when it was written.
// It is dropped when a fact it reads changed after it (cardFresh).
type KeeperInferred struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// cardFresh: the thread's return card is not stale and no change of the
// thread moved after it was written, so its reading still holds.
func cardFresh(t *Thread) *KeeperCard {
	k := t.Keeper
	if k == nil || k.Stale || k.Dismissed {
		return nil
	}
	for _, c := range t.Changes {
		if c.UpdatedAt.After(k.At) {
			return nil
		}
	}
	return k
}

func inferredOf(t *Thread) *KeeperInferred {
	k := cardFresh(t)
	if k == nil {
		return nil
	}
	if l := trackLine(k); l != nil {
		return &KeeperInferred{Text: l.Text, At: k.At}
	}
	return nil
}

func quoted(s string) string { return "“" + strings.TrimSpace(s) + "”" }

// Exceptions are the Now card's trouble, from facts only, in the order
// stack, settled but, not live; ts are the threads Keeper may speak of.
func Exceptions(ts []*Thread, now time.Time) []KeeperException {
	type owned struct {
		t *Thread
		c *Change
	}
	all := map[string]owned{}
	for _, t := range ts {
		if !trackable(t) {
			continue
		}
		for i := range t.Changes {
			c := &t.Changes[i]
			all[c.ID] = owned{t, c}
			if c.Key != "" {
				all[c.Key] = owned{t, c}
			}
		}
	}
	var stack, settled, notLive []KeeperException
	for _, t := range ts {
		if !trackable(t) {
			continue
		}
		for _, c := range keeperChanges(t) {
			p := c.PR
			if p == nil || p.Number == 0 {
				continue
			}
			x := KeeperException{Key: t.ID + ":" + c.ID, Thread: t.ID, Threads: []string{t.ID}, Project: t.ProjectID, Small: PRLabel(p.Repo, p.Number), Button: "Open thread"}
			if t.Settle.At != nil && p.State == "OPEN" {
				x.Bad = true
				what := "its PR is still open"
				switch {
				case p.Conflict:
					x.Kind, what = "settled-conflict", "its PR has a merge conflict"
				case p.Checks == ChecksFail:
					x.Kind, what = "settled-ci", "CI fails"
				default:
					x.Kind = "settled-open"
				}
				x.Title, x.Text = "Settled, but "+what, quoted(t.Title)+" is settled, but "+what+"."
				x.Key = x.Kind + ":" + x.Key
				x.Inferred = inferredOf(t)
				settled = append(settled, x)
			}
			if p.State == "OPEN" && p.Checks == ChecksFail {
				for _, a := range c.After {
					b, ok := all[a]
					if !ok || b.t.ID == t.ID || !b.c.Phase.InFlight() || (b.c.PR != nil && b.c.PR.State == "MERGED") {
						continue
					}
					y := x
					y.Kind, y.Key, y.Bad = "stack-fails", "stack-fails:"+x.Key, false
					y.Title = "Merge " + quoted(b.t.Title) + " before " + quoted(t.Title)
					y.Text = quoted(t.Title) + " fails CI. It builds on " + quoted(b.t.Title) + ", which is not merged."
					if b.c.PR != nil && b.c.PR.Number > 0 {
						y.Small = x.Small + " on " + PRLabel(b.c.PR.Repo, b.c.PR.Number)
					}
					y.Thread, y.Threads, y.Button = b.t.ID, []string{b.t.ID, t.ID}, "Open "+quoted(b.t.Title)
					y.Inferred = inferredOf(b.t)
					stack = append(stack, y)
					break
				}
			}
			if c.Phase == PhaseLanded && c.LandedAt != nil && now.Sub(*c.LandedAt) >= NotLiveAfter {
				for _, cd := range c.Conditions {
					if strings.HasPrefix(string(cd.Type), condDeployPrefix) && cd.Status != CondOK {
						y := x
						y.Kind, y.Key, y.Bad = "not-live", "not-live:"+x.Key, true
						y.Title = "Merged " + agoShort(now.Sub(*c.LandedAt)) + " ago, not live yet"
						y.Text = quoted(t.Title) + " is merged; " + strings.TrimPrefix(string(cd.Type), condDeployPrefix) + " is " + string(cd.Status) + "."
						y.Inferred = inferredOf(t)
						notLive = append(notLive, y)
						break
					}
				}
			}
		}
	}
	return append(append(stack, settled...), notLive...)
}

// agoShort is an age in a title: "40 min", "2 h", "3 d".
func agoShort(d time.Duration) string {
	switch {
	case d < time.Hour:
		return strconv.Itoa(max(1, int(d/time.Minute))) + " min"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + " d"
}

// KeeperSettle is a thread Ready to settle lists, with its reason from
// facts. Ready: ticked by default; a thread with an open PR, or whose only
// reason is the agent's word, is listed unticked with why.
type KeeperSettle struct {
	Thread      string `json:"thread"`
	Title       string `json:"title"`
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	Reason      string `json:"reason"`
	Ready       bool   `json:"ready"`
}

// SettleMax caps the Ready to settle list.
const SettleMax = 12

// ReadyToSettle are the threads that are done by Fyr's facts and not
// settled: every change merged and live (or merged, where the repo has no
// deploy stage), nothing running and nothing asked of the owner but the
// settle itself. Those ready come first.
func ReadyToSettle(ts []*Thread, att map[string]Attention, now time.Time) []KeeperSettle {
	var ready, not []KeeperSettle
	for _, t := range ts {
		if !trackable(t) || t.Settle.At != nil || t.Running || t.Starting != nil {
			continue
		}
		if a := att[t.ID]; a.Section == WorkingSec || (a.Section == NeedsYou && a.Word != "Settle") {
			continue
		}
		var cs []*Change
		for _, c := range keeperChanges(t) {
			if c.Kind == KindCode || c.PR != nil {
				cs = append(cs, c)
			}
		}
		s := KeeperSettle{Thread: t.ID, Title: t.Title, Project: t.ProjectID}
		open, live, merged, waitsDeploy := false, 0, 0, false
		for _, c := range cs {
			switch {
			case c.PR != nil && c.PR.State == "OPEN":
				open = true
			case c.Phase == PhaseLive:
				live++
				merged++
			case c.Phase == PhaseLanded || (c.PR != nil && c.PR.State == "MERGED"):
				merged++
				for _, cd := range c.Conditions {
					if strings.HasPrefix(string(cd.Type), condDeployPrefix) && cd.Status != CondOK {
						waitsDeploy = true
					}
				}
			}
		}
		switch {
		case open && (merged > 0 || t.SettleAsk != nil):
			s.Reason = "PR still open, not included"
			not = append(not, s)
		case open:
			continue
		case len(cs) > 0 && merged == len(cs) && waitsDeploy:
			s.Reason = "merged, not live yet, not included"
			not = append(not, s)
		case len(cs) > 0 && live == len(cs):
			s.Reason, s.Ready = "merged, live", true
			ready = append(ready, s)
		case len(cs) > 0 && merged == len(cs):
			s.Reason, s.Ready = "merged", true
			ready = append(ready, s)
		case len(cs) == 0 && t.SettleAsk != nil:
			s.Reason = "only the agent says it is done, not included"
			not = append(not, s)
		}
	}
	out := append(ready, not...)
	if len(out) > SettleMax {
		out = out[:SettleMax]
	}
	return out
}

// KeeperItem is one named line of a project's list: a thread and its PR.
type KeeperItem struct {
	Thread string    `json:"thread"`
	Title  string    `json:"title"`
	PR     string    `json:"pr,omitempty"`
	URL    string    `json:"url,omitempty"`
	At     time.Time `json:"at"`
}

// KeeperGoal is a goal of several threads (or linked PRs) under its
// project: its stage and the thread an agent works in now.
type KeeperGoal struct {
	Track   string            `json:"track"`
	Title   string            `json:"title"`
	Stage   string            `json:"stage"`
	Threads []string          `json:"threads"`
	Titles  map[string]string `json:"titles"`
	// Working is the newest thread of the goal an agent works in; Activity
	// its last summary, for a front that has not the thread's live line.
	Working  string `json:"working,omitempty"`
	Activity string `json:"activity,omitempty"`
}

// KeeperProject is a project's block of the overview: only what the count
// bar cannot say (V0.keeper-now (5)).
type KeeperProject struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Merged  []KeeperItem `json:"merged"`
	NotLive []KeeperItem `json:"notLive"`
	Goals   []KeeperGoal `json:"goals"`
}

// ProjectOverview is the overview's blocks: per project, what merged since
// the anchor, what is merged and not live, and its goals of several
// threads. A project with none of these has no block. Names are the
// engine's to fill.
func ProjectOverview(ts []*Thread, sc TrackScope, since, now time.Time) []KeeperProject {
	byID := map[string]*KeeperProject{}
	var order []string
	get := func(id string) *KeeperProject {
		p := byID[id]
		if p == nil {
			p = &KeeperProject{ID: id, Merged: []KeeperItem{}, NotLive: []KeeperItem{}, Goals: []KeeperGoal{}}
			byID[id] = p
			order = append(order, id)
		}
		return p
	}
	threads := map[string]*Thread{}
	for _, t := range ts {
		threads[t.ID] = t
		if t.ArchivedAt != nil || t.ShelvedAt != nil {
			continue
		}
		for _, c := range t.Changes {
			if c.Dismissed || c.LandedAt == nil {
				continue
			}
			it := KeeperItem{Thread: t.ID, Title: t.Title, At: *c.LandedAt}
			if c.PR != nil && c.PR.Number > 0 {
				it.PR, it.URL = PRLabel(c.PR.Repo, c.PR.Number), c.PR.URL
			}
			if c.LandedAt.After(since) && !c.LandedAt.After(now) {
				get(t.ProjectID).Merged = append(get(t.ProjectID).Merged, it)
			}
			if c.Phase == PhaseLanded {
				for _, cd := range c.Conditions {
					if strings.HasPrefix(string(cd.Type), condDeployPrefix) && cd.Status != CondOK {
						get(t.ProjectID).NotLive = append(get(t.ProjectID).NotLive, it)
						break
					}
				}
			}
		}
	}
	for _, tr := range sc.Tracks {
		prs := 0
		for _, c := range tr.Changes {
			if c.PR > 0 {
				prs++
			}
		}
		if len(tr.Threads) < 2 && prs < 2 {
			continue
		}
		g := KeeperGoal{Track: tr.ID, Title: tr.Title, Stage: tr.Stage, Threads: tr.Threads, Titles: tr.Titles}
		var at time.Time
		for _, id := range tr.Threads {
			if t := threads[id]; t != nil && t.Running && t.ActivityAt.After(at) {
				g.Working, g.Activity, at = id, clipWords(t.Summary, 120), t.ActivityAt
			}
		}
		get(tr.Project).Goals = append(get(tr.Project).Goals, g)
	}
	var out []KeeperProject
	for _, id := range order {
		p := byID[id]
		if len(p.Merged)+len(p.NotLive)+len(p.Goals) > 0 {
			out = append(out, *p)
		}
	}
	return out
}

func clipWords(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
