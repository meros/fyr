package front

// The list of what needs the owner, for a native app's tray or menu bar
// (decision 0057): the rows of the inbox's Your move, in its order and with its
// words (web/src/features/inbox: inbox-order.ts compareNeeds, still-list.ts
// trackArrivals; goals.ts goalAskRows; round.ts finishCovers). A change to one
// goes to the other: both show one number (V0.one-needs-count).

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/notify"
	"github.com/meros/fyr/internal/push"
)

const waitingRows = 10

// waitingGap is the least time between two lists: a busy host sends many
// frames a second.
const waitingGap = time.Second

// waitingList wakes the streams that show the list, and keeps when each row
// came into its group.
type waitingList struct {
	mu    sync.Mutex // a leaf
	chans map[chan struct{}]bool
	// came is by thread ref; known are the hosts seen once: the rows of a host
	// at first sight are placed by their own time, as the inbox does at a reload.
	came  map[string]arrival
	known map[*link]bool
}

type arrival struct {
	rank int
	at   time.Time
}

func (w *waitingList) listen() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.chans == nil {
		w.chans = map[chan struct{}]bool{}
	}
	w.chans[ch] = true
	return ch, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.chans, ch)
	}
}

// poke says that a host's threads or workspaces changed. It never blocks.
func (w *waitingList) poke() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for ch := range w.chans {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// waitingRow is one row: Move is its bold word, Subject the line under it.
type waitingRow struct {
	Ref     string `json:"ref"`
	Title   string `json:"title"`
	Move    string `json:"move"`
	Subject string `json:"subject"`
	// URL opens a workspace, which no thread's ref does.
	URL string `json:"url,omitempty"`

	pinned bool
	group  core.Group
	at     time.Time // when it came into its group
	hidden bool      // it does not show now, and keeps its place
}

type waitingMsg struct {
	Type    string       `json:"type"` // "waiting"
	Count   int          `json:"count"`
	Working int          `json:"working"`
	Rows    []waitingRow `json:"rows"`
}

// groupRank is the order of Your move's groups (rows.ts NEEDS_RANK).
func groupRank(g core.Group) int {
	switch g {
	case core.GroupAnswer:
		return 0
	case core.GroupApprove:
		return 1
	case core.GroupSettle:
		return 3
	}
	return 2
}

// groupMove is a row's word when the host gave none (rows.ts NEEDS_GROUPS).
func groupMove(g core.Group) string {
	switch g {
	case core.GroupAnswer:
		return "Answer"
	case core.GroupApprove:
		return "Approve"
	case core.GroupSettle:
		return "Settle"
	}
	return "Unblock"
}

// waitingLine is the list for a device that hides hidden.
func (f *Front) waitingLine(hidden *push.Hidden, now time.Time) []byte {
	m := waitingMsg{Type: "waiting", Rows: []waitingRow{}}
	f.mu.Lock()
	var all []waitingRow
	known := map[*link]bool{}
	for _, l := range f.all() {
		known[l] = l.online || len(l.raw) > 0
		rows, working := f.waitingOnLocked(l, hidden, now)
		all, m.Working = append(all, rows...), m.Working+working
	}
	f.mu.Unlock()
	f.wait.place(all, known, now)
	all = slices.DeleteFunc(all, func(r waitingRow) bool { return r.hidden })
	slices.SortFunc(all, func(a, b waitingRow) int {
		if a.pinned != b.pinned {
			if a.pinned {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(groupRank(a.group), groupRank(b.group)), a.at.Compare(b.at), strings.Compare(a.Ref, b.Ref))
	})
	m.Count = len(all)
	m.Rows = append(m.Rows, all[:min(len(all), waitingRows)]...)
	b, _ := json.Marshal(m)
	return b
}

// waitingOnLocked are the rows of one host and how many of its threads work.
// Called with f.mu held.
func (f *Front) waitingOnLocked(l *link, hidden *push.Hidden, now time.Time) (rows []waitingRow, working int) {
	hostID, name := f.idOfLocked(l), l.name()
	covered := map[string]bool{} // their workspace's Close answers their settle offer
	for i := range l.goals {
		g := &l.goals[i]
		r := waitingRow{Ref: threadRef(hostID, g.ID), Title: g.Title, URL: "/?ws=" + threadRef(hostID, g.ID), at: g.ActivityAt}
		switch p := goalCheck(g); {
		case g.FinishedAt != nil:
			continue
		case g.Offer:
			r.Move, r.Subject, r.group = "Close", "Every point is done", core.GroupSettle
			for _, id := range g.Threads {
				covered[id] = true
			}
		case p != "":
			r.Move, r.Subject, r.group = "Check", p, core.GroupApprove
		default:
			continue
		}
		r.hidden = goalHidden(hidden, name, g)
		rows = append(rows, r)
	}
	for id, d := range l.raw {
		if d.state != string(core.Working) && !d.needs {
			continue
		}
		var t api.Thread
		if json.Unmarshal(d.b, &t) != nil || t.Thread == nil {
			continue
		}
		off := hidden.Hides(push.Origin{Host: name, ProjectID: t.ProjectID}) || (t.QuietUntil != nil && now.Before(*t.QuietUntil))
		if d.state == string(core.Working) && !off {
			working++
		}
		if !d.needs {
			continue
		}
		r := waitingRow{Ref: threadRef(hostID, id), Title: t.Title, pinned: t.PinnedAt != nil, group: t.Attention.Group, at: t.ActivityAt, hidden: off}
		r.Move, r.Subject = rowWords(t)
		if covered[id] && r.group == core.GroupSettle {
			r.hidden = true
		}
		rows = append(rows, r)
	}
	return rows, working
}

// rowWords are the bold word and the line of a row: the host's two parts of the
// reason, else the push's words, which are the row's too (notify/text.go).
func rowWords(t api.Thread) (move, subject string) {
	if t.Attention.Word != "" {
		return t.Attention.Word, push.Plain(t.Attention.Subject)
	}
	move, subject = notify.AttentionDetail(t)
	return cmp.Or(move, groupMove(t.Attention.Group)), push.Plain(subject)
}

// goalCheck is the point the owner has to look at, "" for none.
func goalCheck(g *core.GoalView) string {
	for i := range g.Points {
		if p := &g.Points[i]; p.Check && p.State == core.PointYours {
			return p.Text
		}
	}
	return ""
}

// goalHidden: the device hides every project of the workspace, as for its push
// (sendWorkspaceStill).
func goalHidden(h *push.Hidden, host string, g *core.GoalView) bool {
	ids := g.Projects
	if len(ids) == 0 {
		ids = []string{g.ProjectID}
	}
	return !slices.ContainsFunc(ids, func(id string) bool { return !h.Hides(push.Origin{Host: host, ProjectID: id}) })
}

// place gives each row the time it came into its group: a row that stays keeps
// its time, so nothing its thread does moves it, and a new one goes last. rows
// are all there are, those a device hides too.
func (w *waitingList) place(rows []waitingRow, known map[*link]bool, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	fresh := false // a host seen for the first time: its rows stand by their own time
	for l, seen := range known {
		if seen && !w.known[l] {
			fresh = true
		}
	}
	came := make(map[string]arrival, len(rows))
	for i := range rows {
		r := &rows[i]
		a, ok := w.came[r.Ref]
		if !ok || a.rank != groupRank(r.group) {
			a = arrival{groupRank(r.group), r.at}
			if !fresh && now.After(a.at) {
				a.at = now
			}
		}
		came[r.Ref], r.at = a, a.at
	}
	w.came = came
	w.known = map[*link]bool{}
	for l, seen := range known {
		if seen {
			w.known[l] = true
		}
	}
}
