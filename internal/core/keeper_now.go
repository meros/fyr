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
