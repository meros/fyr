package core

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Tracks (V0.keeper-tracks): a track is a goal and the threads, changes and
// repos that serve it. The host builds tracks from facts it already has and
// nothing else: a change's group and after, a thread's ↳ parent, a branch
// two threads share in one repo, a change record two threads show. Keeper
// may only suggest a join; the owner joins, leaves and renames
// (TrackEdits). A track's stage is a pure function of its threads and their
// changes, as pure as attention.

// Track stages, in the order work moves through them.
const (
	StageExploring = "exploring"
	StageBuilding  = "building"
	StageReview    = string(PhaseReview)
	StageLanded    = string(PhaseLanded)
	StageLive      = string(PhaseLive)
	StageSettled   = "settled"
)

// Track is one goal.
type Track struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Named: the owner named it (TrackEdits.Names).
	Named   bool          `json:"named,omitempty"`
	Stage   string        `json:"stage"`
	Threads []string      `json:"threads"`
	Changes []TrackChange `json:"changes,omitempty"`
	Repos   []string      `json:"repos,omitempty"`
	// Facts is the track's one line from Fyr's records ("#12 merged, #13
	// CI failed"); Line is Keeper's inferred line, from the newest return
	// card of its threads (V0.keeper-brief).
	Facts     []KeeperLine `json:"facts,omitempty"`
	Line      *KeeperLine  `json:"line,omitempty"`
	StartedAt time.Time    `json:"startedAt"`
	ChangedAt time.Time    `json:"changedAt"`
	// Picture is the newest picture its threads showed (an attachment id).
	Picture string `json:"picture,omitempty"`
	// Project is the project id of its first thread with one; the engine
	// fills ProjectName (V0.keeper-now (2)).
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	// Titles are its threads' titles by id, so no thread is named by its id.
	Titles map[string]string `json:"titles,omitempty"`
	// Motion, Next and Loose are set by ScopeTracks (V0.keeper-now (1),
	// (3)): where the track is (waits, stuck, moving, idle, landed), the
	// one line of what it waits on and the owner's action, and its loose
	// ends.
	Motion string       `json:"motion,omitempty"`
	Next   *TrackNext   `json:"next,omitempty"`
	Loose  []KeeperLine `json:"loose,omitempty"`
}

// TrackChange is a change of a track as its card lists it, in stack order.
type TrackChange struct {
	Thread string `json:"thread"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	Phase  Phase  `json:"phase"`
	PR     int    `json:"pr,omitempty"`
	URL    string `json:"url,omitempty"`
	Checks Checks `json:"checks,omitempty"`
	After  string `json:"after,omitempty"`
	Repo   string `json:"repo,omitempty"`
}

// TrackEdits are the owner's own edits of the tracks: a name per track id,
// a thread moved into another thread's track, a thread taken out of its
// track.
type TrackEdits struct {
	Names map[string]string `json:"names,omitempty"`
	Join  map[string]string `json:"join,omitempty"`  // thread -> a thread of the track it joins
	Leave map[string]bool   `json:"leave,omitempty"` // thread -> on its own
}

// LooseEnd is work that looks finished and is not, found by a rule over
// facts.
type LooseEnd struct {
	Kind   string     `json:"kind"` // settled-open, stack-fails, not-live
	Thread string     `json:"thread"`
	Track  string     `json:"track,omitempty"`
	Line   KeeperLine `json:"line"`
}

// NotLiveAfter is how long a merged change may wait for its deploy stage
// before Keeper lists it as merged but not live.
const NotLiveAfter = 2 * time.Hour

// trackable is a thread a track can hold: not archived or shelved.
func trackable(t *Thread) bool { return t != nil && t.ArchivedAt == nil && t.ShelvedAt == nil }

// BuildTracks joins the threads into tracks, ordered by when they started
// (oldest first, V0.stable-groups: a track never moves because it changed).
func BuildTracks(ts []*Thread, ed TrackEdits) []Track {
	var list []*Thread
	for _, t := range ts {
		if trackable(t) {
			list = append(list, t)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		}
		return list[i].ID < list[j].ID
	})
	byID := map[string]*Thread{}
	idx := map[string]int{}
	for i, t := range list {
		byID[t.ID], idx[t.ID] = t, i
	}
	parent := make([]int, len(list))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	union := func(a, b string) {
		ia, ok1 := idx[a]
		ib, ok2 := idx[b]
		if !ok1 || !ok2 || ed.Leave[a] || ed.Leave[b] {
			return
		}
		ra, rb := find(ia), find(ib)
		if ra == rb {
			return
		}
		if ra < rb { // the oldest thread is the root, so the id stays
			parent[rb] = ra
		} else {
			parent[ra] = rb
		}
	}
	// The facts that join. A group and a stack (after) are the agents' own
	// words: they always join. The ↳ parent joins nothing: an agent starts a
	// thread for a separate topic (V0.keeper-track-title (2)), and a
	// follow-up of the same goal says so with a group or after. A change
	// record or a feature branch two threads show joins them only when few
	// threads share it and they worked on it at about the same time
	// (V0.keeper-now (3)): a record of a checkout's branch is shown by every
	// thread that ran in that checkout, and joined through it weeks of
	// unrelated threads became one track.
	group := map[string]string{}  // group name -> first thread
	change := map[string]string{} // change id or key -> thread (for after)
	shared := map[string][]int{}  // change key or repo|branch -> threads, oldest first
	var sharedKeys []string
	share := func(k string, i int) {
		ms := shared[k]
		if len(ms) > 0 && ms[len(ms)-1] == i {
			return
		}
		if ms == nil {
			sharedKeys = append(sharedKeys, k)
		}
		shared[k] = append(ms, i)
	}
	for i, t := range list {
		for _, c := range t.Changes {
			if c.Dismissed {
				continue
			}
			for _, k := range append([]string{c.ID, c.Key}, c.Aliases...) {
				if k == "" {
					continue
				}
				if _, ok := change[k]; !ok {
					change[k] = t.ID
				}
				if !defaultBranchKey(c.Key) {
					share("c\x00"+k, i)
				}
			}
			if g := strings.TrimSpace(c.Group); g != "" {
				if o, ok := group[g]; ok {
					union(o, t.ID)
				} else {
					group[g] = t.ID
				}
			}
		}
		if b := trackBranch(t); b != "" {
			share("b\x00"+b, i)
		}
	}
	for _, k := range sharedKeys {
		ms := shared[k]
		if len(ms) < 2 || len(ms) > JoinMaxThreads {
			continue
		}
		// In creation order: a thread joins the chain when it started
		// within JoinWindow of the chain's last activity.
		head, last := ms[0], lastActive(list[ms[0]])
		for _, m := range ms[1:] {
			t := list[m]
			if t.CreatedAt.After(last.Add(JoinWindow)) {
				head, last = m, lastActive(t)
				continue
			}
			union(list[head].ID, t.ID)
			if a := lastActive(t); a.After(last) {
				last = a
			}
		}
	}
	for _, t := range list {
		for _, c := range t.Changes {
			for _, a := range c.After {
				if o, ok := change[a]; ok {
					union(o, t.ID)
				}
			}
		}
	}
	for th, to := range ed.Join {
		if _, ok := byID[th]; ok && !ed.Leave[th] {
			union(to, th)
		}
	}
	members := map[int][]*Thread{}
	var roots []int
	for i, t := range list {
		r := find(i)
		if _, ok := members[r]; !ok {
			roots = append(roots, r)
		}
		members[r] = append(members[r], t)
	}
	slices.Sort(roots)
	out := make([]Track, 0, len(roots))
	for _, r := range roots {
		out = append(out, makeTrack(members[r], ed))
	}
	return out
}

// JoinMaxThreads is how many threads may share a change record or a branch
// for that to join them: more is a long-lived checkout or a record every
// thread shows, not one goal (V0.keeper-now (3)).
const JoinMaxThreads = 6

// JoinWindow is how long after a thread's last activity another may start
// and still join it through a shared record or branch.
const JoinWindow = 72 * time.Hour

func lastActive(t *Thread) time.Time {
	if t.ActivityAt.After(t.CreatedAt) {
		return t.ActivityAt
	}
	return t.CreatedAt
}

// trackBranch is the repo and branch a thread works on, when it is a
// feature branch ("" for the default branches, which every thread shares).
func trackBranch(t *Thread) string {
	b := strings.TrimSpace(t.Branch)
	if isDefaultBranch(b) {
		return ""
	}
	return repoOf(t) + "|" + b
}

// isDefaultBranch: a branch every thread of a repo shares ("main", or a
// record's "main~2").
func isDefaultBranch(b string) bool {
	if i := strings.IndexByte(b, '~'); i > 0 {
		if _, err := strconv.Atoi(b[i+1:]); err == nil {
			b = b[:i]
		}
	}
	switch b {
	case "", "main", "master", "trunk", "develop", "HEAD":
		return true
	}
	return false
}

// defaultBranchKey: a change key of a checkout on its default branch
// ("git:<repo>#main~2"), which every thread in that checkout shows.
func defaultBranchKey(k string) bool {
	rest, ok := strings.CutPrefix(k, "git:")
	if !ok {
		return false
	}
	i := strings.LastIndexByte(rest, '#')
	return i >= 0 && isDefaultBranch(rest[i+1:])
}

func repoOf(t *Thread) string {
	for _, c := range t.Changes {
		if c.PR != nil && c.PR.Repo != "" {
			return c.PR.Repo
		}
	}
	return t.Cwd
}

func makeTrack(ms []*Thread, ed TrackEdits) Track {
	first := ms[0]
	tr := Track{ID: "tr_" + first.ID, StartedAt: first.CreatedAt}
	var latestCard *KeeperCard
	tr.Titles = map[string]string{}
	for _, t := range ms {
		tr.Threads = append(tr.Threads, t.ID)
		tr.Titles[t.ID] = t.Title
		if tr.Project == "" {
			tr.Project = t.ProjectID
		}
		if t.ActivityAt.After(tr.ChangedAt) {
			tr.ChangedAt = t.ActivityAt
		}
		// V0.keeper-now (5): a reading is dropped when a fact it read changed after it.
		if k := cardFresh(t); k != nil && (latestCard == nil || k.At.After(latestCard.At)) {
			latestCard = k
		}
		for _, c := range keeperChanges(t) {
			tc := TrackChange{Thread: t.ID, ID: c.ID, Title: c.Title, Phase: c.Phase}
			if len(c.After) > 0 {
				tc.After = c.After[0]
			}
			if p := c.PR; p != nil {
				tc.PR, tc.URL, tc.Checks, tc.Repo = p.Number, p.URL, p.Checks, p.Repo
				if p.Repo != "" && !slices.Contains(tr.Repos, p.Repo) {
					tr.Repos = append(tr.Repos, p.Repo)
				}
			}
			tr.Changes = append(tr.Changes, tc)
		}
	}
	tr.Title = trackTitle(ms)
	if n := strings.TrimSpace(ed.Names[tr.ID]); n != "" {
		tr.Title, tr.Named = n, true
	}
	tr.Stage = TrackStage(ms)
	tr.Facts = trackFacts(tr)
	if latestCard != nil {
		tr.Line = trackLine(latestCard)
	}
	return tr
}

// trackTitle: the change group's name when the threads share one, else the
// first thread's title.
// trackTitle is the track's name: its change group, else the title of its
// newest thread that is not settled, else its oldest thread's. A settled
// first thread no longer names the work still going on after it
// (V0.keeper-track-title (1)); the id stays the oldest thread's, so the
// track keeps its place.
func trackTitle(ms []*Thread) string {
	for _, t := range ms {
		for _, c := range t.Changes {
			if g := strings.TrimSpace(c.Group); g != "" && !c.Dismissed {
				return g
			}
		}
	}
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].Settle.At == nil {
			return ms[i].Title
		}
	}
	return ms[0].Title
}

// trackLine is the track's inferred line: the newest card's first inferred
// sentence of what it means, else of what it did.
func trackLine(k *KeeperCard) *KeeperLine {
	for _, part := range [][]KeeperLine{k.Means, k.Did} {
		for _, l := range part {
			if l.Kind == LineInferred {
				l := l
				return &l
			}
		}
	}
	if d := k.Decision; d != nil && d.Kind == LineInferred {
		l := d.KeeperLine
		return &l
	}
	return nil
}

// TrackStage: settled when every thread is; else the furthest stage all its
// changes reached (live, landed), review while a PR is open, building while
// a change or a run is going, exploring before any change.
func TrackStage(ms []*Thread) string {
	settled, changes, live, landed, review := true, 0, 0, 0, false
	for _, t := range ms {
		if t.Settle.At == nil {
			settled = false
		}
		for _, c := range keeperChanges(t) {
			changes++
			switch {
			case c.Phase == PhaseLive:
				live++
				landed++
			case c.Phase == PhaseLanded || (c.PR != nil && c.PR.State == "MERGED"):
				landed++
			case c.PR != nil && c.PR.State == "OPEN":
				review = true
			}
		}
	}
	switch {
	case settled && (changes == 0 || landed == changes):
		return StageSettled
	case changes > 0 && live == changes:
		return StageLive
	case changes > 0 && landed == changes:
		return StageLanded
	case review:
		return StageReview
	case changes > 0:
		return StageBuilding
	}
	return StageExploring
}

// trackFacts is the track's line from records: each PR in stack order with
// its state, at most four.
func trackFacts(tr Track) []KeeperLine {
	var parts []string
	var refs []KeeperRef
	for _, c := range tr.Changes {
		if c.PR == 0 {
			continue
		}
		n := "#" + strconv.Itoa(c.PR)
		var s string
		switch {
		case c.Phase == PhaseLive:
			s = n + " live"
		case c.Phase == PhaseLanded:
			s = n + " merged"
		case c.Checks == ChecksFail:
			s = n + " CI failed"
		case c.Checks == ChecksPending:
			s = n + " CI running"
		case c.Checks == ChecksPass:
			s = n + " green"
		default:
			s = n + " open"
		}
		parts = append(parts, s)
		refs = append(refs, KeeperRef{Kind: "pr", Label: PRLabel(c.Repo, c.PR), URL: c.URL, Thread: c.Thread})
		if len(parts) == 4 {
			break
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return []KeeperLine{fact(strings.Join(parts, ", ")+".", refs...)}
}

// LooseEnds are the rules over facts (V0.keeper-tracks): a settled thread
// with an open or conflicting PR; a change whose CI fails while a change it
// builds on is not merged; a change merged NotLiveAfter ago whose deploy
// stage failed or never came.
func LooseEnds(ts []*Thread, tracks []Track, now time.Time) []LooseEnd {
	trackOf := map[string]string{}
	for _, tr := range tracks {
		for _, id := range tr.Threads {
			trackOf[id] = tr.ID
		}
	}
	all := map[string]*Change{}
	for _, t := range ts {
		if !trackable(t) {
			continue
		}
		for i := range t.Changes {
			c := &t.Changes[i]
			all[c.ID] = c
			if c.Key != "" {
				all[c.Key] = c
			}
		}
	}
	var out []LooseEnd
	add := func(kind string, t *Thread, l KeeperLine) {
		out = append(out, LooseEnd{Kind: kind, Thread: t.ID, Track: trackOf[t.ID], Line: l})
	}
	for _, t := range ts {
		if !trackable(t) {
			continue
		}
		for _, c := range keeperChanges(t) {
			p := c.PR
			if p == nil || p.Number == 0 {
				continue
			}
			r := prRef(p)
			r.Thread = t.ID
			if t.Settle.At != nil && p.State == "OPEN" {
				what := "still open"
				if p.Conflict {
					what = "open with a merge conflict"
				}
				add("settled-open", t, fact(fmt.Sprintf("%q is settled, but %s is %s.", t.Title, r.Label, what), r))
			}
			if p.State == "OPEN" && p.Checks == ChecksFail {
				for _, a := range c.After {
					if b := all[a]; b != nil && b.Phase.InFlight() && (b.PR == nil || b.PR.State != "MERGED") {
						l := fmt.Sprintf("%s fails CI while %q, which it builds on, is not merged.", r.Label, b.Title)
						add("stack-fails", t, fact(l, r))
						break
					}
				}
			}
			if c.Phase == PhaseLanded && c.LandedAt != nil && now.Sub(*c.LandedAt) >= NotLiveAfter {
				for _, cd := range c.Conditions {
					if strings.HasPrefix(string(cd.Type), condDeployPrefix) && cd.Status != CondOK {
						add("not-live", t, fact(fmt.Sprintf("%s is merged but not live: %s.", r.Label, strings.TrimPrefix(string(cd.Type), condDeployPrefix)+" "+string(cd.Status)), r))
						break
					}
				}
			}
		}
	}
	return out
}

// RelatedFacts are Fyr's facts about the threads around t (its track): a
// stack it is in, a change group, a thread it started or that started it,
// for its card's "what it means".
func RelatedFacts(t *Thread, ts []*Thread) []KeeperLine {
	var out []KeeperLine
	mine := map[string]*Change{}
	for i := range t.Changes {
		c := &t.Changes[i]
		mine[c.ID] = c
		if c.Key != "" {
			mine[c.Key] = c
		}
	}
	ref := func(o *Thread) KeeperRef { return KeeperRef{Kind: "thread", Label: o.Title, Thread: o.ID} }
	for _, o := range ts {
		if o.ID == t.ID || !trackable(o) {
			continue
		}
		if o.Parent == t.ID {
			out = append(out, fact(fmt.Sprintf("↳ It started %q (%s).", o.Title, threadWord(o)), ref(o)))
		}
		for _, c := range keeperChanges(o) {
			for _, a := range c.After {
				if m := mine[a]; m != nil {
					out = append(out, fact(fmt.Sprintf("%q builds on %q: %s.", c.Title, m.Title, changeWord(c)), ref(o)))
				}
			}
			for _, m := range mine {
				if slices.Contains(m.After, c.ID) || (c.Key != "" && slices.Contains(m.After, c.Key)) {
					out = append(out, fact(fmt.Sprintf("%q waits on %q: %s.", m.Title, c.Title, changeWord(c)), ref(o)))
				}
			}
		}
		if len(out) >= keeperLines {
			break
		}
	}
	return capLines(dedupe(out), keeperLines)
}

// LineageFacts is the why of a thread another thread started.
func LineageFacts(t *Thread, ts []*Thread) []KeeperLine {
	if t.Parent == "" {
		return nil
	}
	for _, o := range ts {
		if o.ID == t.Parent {
			return []KeeperLine{fact(fmt.Sprintf("↳ Started by %q.", o.Title), KeeperRef{Kind: "thread", Label: o.Title, Thread: o.ID})}
		}
	}
	return nil
}

func dedupe(ls []KeeperLine) []KeeperLine {
	seen := map[string]bool{}
	var out []KeeperLine
	for _, l := range ls {
		if !seen[l.Text] {
			seen[l.Text] = true
			out = append(out, l)
		}
	}
	return out
}

func threadWord(t *Thread) string {
	switch {
	case t.Settle.At != nil:
		return "settled"
	case t.Running:
		return string(TaskRunning)
	case t.Failure != nil:
		return "failed"
	}
	return "finished"
}

func changeWord(c *Change) string {
	p := c.PR
	switch {
	case c.Phase == PhaseLive:
		return string(PhaseLive)
	case c.Phase == PhaseLanded:
		return "merged"
	case p == nil:
		return "no PR yet"
	case p.Checks == ChecksFail:
		return fmt.Sprintf("#%d CI failed", p.Number)
	case p.Checks == ChecksPass:
		return fmt.Sprintf("#%d green", p.Number)
	}
	return fmt.Sprintf("#%d open", p.Number)
}

// TrackOrder is the rank of each thread's track for Your move
// (V0.keeper-return-cards (3)): rows of one track sit together, in the order
// their tracks started.
func TrackOrder(tracks []Track) map[string]int {
	out := map[string]int{}
	for i, tr := range tracks {
		for _, id := range tr.Threads {
			out[id] = i
		}
	}
	return out
}
