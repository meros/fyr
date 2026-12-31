// Package api holds the wire shapes of the host protocol (docs/API-v0.md):
// commands and their replies, and the records as clients see them. The engine, the server, the front and the
// provider registry share them; api imports only core.
package api

import (
	"encoding/json"
	"errors"
	"github.com/meros/fyr/internal/httpguard"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/meros/fyr/internal/core"
)

// Cmd is one command from any surface.
type Cmd struct {
	CommandID string    `json:"commandId"`
	Action    string    `json:"action"`
	ThreadID  string    `json:"threadId,omitempty"`
	Args      core.Args `json:"args,omitempty"`
	// Origin is the screen the owner answered on (V0.round-measure): "round",
	// "notification" (decision 0057), or empty. The command's event records it.
	Origin string `json:"origin,omitempty"`
}

type Reply struct {
	OK       bool   `json:"ok"`
	ThreadID string `json:"threadId,omitempty"`
	Error    string `json:"error,omitempty"`
	Status   int    `json:"-"`
	Result   any    `json:"result,omitempty"`
}

// Thread is a thread as clients see it (docs/API-v0.md).
type Thread struct {
	*core.Thread
	Rev         int64             `json:"rev"`
	Attention   core.Attention    `json:"attention"`
	View        *View             `json:"view"`
	Unavailable map[string]string `json:"unavailable"`
	// NewProject is what "New project from this thread" starts with.
	NewProject *NewProject `json:"newProject,omitempty"`
	// QuietUntil is the end of the quiet hours of the thread's project, while
	// they hold.
	QuietUntil *time.Time `json:"quietUntil,omitempty"`
	// PushQuiet: the attention state is only an auto-merge at work, so it
	// sends no push.
	PushQuiet bool `json:"pushQuiet,omitempty"`
	// PR is the main change's PR, for the PR chip and tab (#32); the PR
	// itself lives on its change.
	PR *core.PR `json:"pr,omitempty"`
	// Project is the name of the thread's project (#33: derived, not
	// stored).
	Project string `json:"project"`
	// LiveView is live.enabled, the flag clients read (#33).
	LiveView bool `json:"liveView,omitempty"`
	// The settle as clients read it, derived from thread.settle and the
	// settle Rules (#33, #46): settledAt, settleWhenDone (a "done" Rule),
	// settleWhenMerged (the main change reaching landed) and settleWhen (a
	// change Rule).
	SettledAt        *time.Time     `json:"settledAt,omitempty"`
	SettleWhenDone   bool           `json:"settleWhenDone,omitempty"`
	SettleWhenMerged bool           `json:"settleWhenMerged,omitempty"`
	SettleWhen       *core.SettleOn `json:"settleWhen,omitempty"`
	// Wakes are the agent's armed wake-ups, soonest first: its watches on a time.
	Wakes []core.WakeUp `json:"wakes,omitempty"`
	// Waits are all the agent's armed watches, soonest wake-up first.
	Waits []core.Wait `json:"waits,omitempty"`
	// QuotaAccount is the account the thread waits on for quota: threads with one key are handed over together.
	QuotaAccount string `json:"quotaAccount,omitempty"`
	// Settle shadows thread.settle, whose time and Rules the fields above
	// carry; it keeps what the agent delivered when the thread settled on
	// its word, which the settled row shows.
	Settle *Settled `json:"settle,omitempty"`
	// Feed shadows thread.feed: the notices are the agent's (#47).
	Feed *struct{} `json:"feed,omitempty"`
	// Changes are the thread's own changes and the host records it shows
	// (#35), each record once with the threads that show it.
	Changes []ChangeView `json:"changes,omitempty"`
	// RootPrompt is why a root run request cannot ask for the owner's
	// password on the thread's host, or ""; set only when the
	// thread has one.
	RootPrompt string `json:"rootPrompt,omitempty"`
	// Usage is the thread's tokens so far, from the host's usage ledger; absent before its first counted result.
	Usage *Usage `json:"usage,omitempty"`
	// Cold: the host keeps the thread as its row only; the fields of a row are set and the rest
	// are left out. GET /api/threads/{id} gives the whole thread.
	Cold bool `json:"cold,omitempty"`
}

// Settled is what a settled thread delivered and why.
type Settled struct {
	Delivery *core.Delivery `json:"delivery,omitempty"`
	Why      string         `json:"why,omitempty"`
}

// SettledOf is the thread's Settled, or nil when it is not settled or
// settled with no delivery and no why.
func SettledOf(t *core.Thread) *Settled {
	if t == nil || t.Settle.At == nil || (t.Settle.Delivery == nil && t.Settle.Why == "") {
		return nil
	}
	return &Settled{Delivery: t.Settle.Delivery, Why: t.Settle.Why}
}

// Usage is a sum of tokens by kind (decision 0041).
// Thinking is part of Output; Total is a plain sum of the kinds, a count
// and not a weight.
type Usage struct {
	Input        int64 `json:"input"`
	Output       int64 `json:"output"`
	CacheRead    int64 `json:"cacheRead"`
	CacheWrite5m int64 `json:"cacheWrite5m"`
	CacheWrite1h int64 `json:"cacheWrite1h"`
	Thinking     int64 `json:"thinking"`
	Total        int64 `json:"total"`
}

// View is the owner's view as clients read it: the snooze is derived
// from the View's snooze Rule (#46).
type View struct {
	*core.View
	SnoozeUntil *time.Time `json:"snoozeUntil,omitempty"`
	SnoozedAt   *time.Time `json:"snoozedAt,omitempty"`
	// SnoozeWhenDone: the snooze lasts until work is done;
	// SnoozeUntil is then its maximum time.
	SnoozeWhenDone bool `json:"snoozeWhenDone,omitempty"`
	// SnoozeWait: the snooze lasts until this wait of the agent's ends, in
	// the strip's words; SnoozeUntil is then its
	// maximum time.
	SnoozeWait string `json:"snoozeWait,omitempty"`
}

// NewProject is what "New project from this thread" starts with: the thread's folder and its name.
type NewProject struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
}

// Project is a project as clients see it.
type Project struct {
	core.Project
	// Profile, Model and Effort are the first Primary entry of the project's
	// providers, for a client that reads them at the top level.
	Profile string `json:"profile,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	// Rev is when this copy was built (#42): a client keeps the higher of a
	// snapshot's copy and a stream frame's.
	Rev      int64     `json:"rev"`
	Threads  int       `json:"threads"`
	LastUsed time.Time `json:"lastUsed"`
	// QuietUntil is the end of the quiet hours the project is in.
	QuietUntil *time.Time `json:"quietUntil,omitempty"`
	// Repo is the folder's normalised git origin, read from its .git/config;
	// the client suggests linking projects that have the same (decision 0034).
	Repo string `json:"repo,omitempty"`
	// Effective holds the resolved policy values when the project belongs to a
	// group (decision 0047), alongside raw groupId/own/ownProviders.
	Effective *core.ResolvedProject `json:"effective,omitempty"`
}

// State is GET /api/state (docs/API-v0.md). A host fills it with its own
// records (T api.Thread, P api.Project, F its profiles); a front with its
// hosts' records as it got them, stamped with their host, and Hosts.
type State[T, P, F any] struct {
	Now     time.Time `json:"now"`
	User    string    `json:"user"`
	BuildID string    `json:"buildId"`
	Host    string    `json:"host"`
	// HostID is the install's key id (decision 0026): a host's own,
	// or, in a front's merged state, the front's install.
	HostID   string   `json:"hostId,omitempty"`
	Threads  []T      `json:"threads"`
	Actions  []Action `json:"actions"`
	Profiles []F      `json:"profiles"`
	Projects []P      `json:"projects"`
	// Partial: ?since=REV listed only the threads changed after REV.
	Partial bool `json:"partial"`
	// Index: `?index=1` answers it in place of the threads: every thread the host
	// has, as id, rev and attention state. `?ids=a,b` answers
	// those threads only, also Partial.
	Index []IndexEntry `json:"index,omitempty"`
	// Deploy is the deploy progress to show, or nil.
	Deploy any `json:"deploy"`
	// Stall is the host's newest stall of the last 24 h, or nil.
	Stall any `json:"stall,omitempty"`
	// Stalls are a front's hosts' stalls, each with its host.
	Stalls []any `json:"stalls,omitempty"`
	// Trains are the host's merge trains: the running one
	// and the ended ones still shown.
	Trains any `json:"trains,omitempty"`
	// Goals are the host's goals with their points' states: the open ones and those finished in the last 30 days.
	Goals []core.GoalView `json:"goals,omitempty"`
	// Stacks are the host's owner-only multi-repo stacks (decision 0054).
	Stacks []core.Stack `json:"stacks,omitempty"`
	// LiveSlots are the host's active live stack slots keyed by stackId (decision 0054).
	LiveSlots []core.HostLiveSlot `json:"liveSlots,omitempty"`
	// Hosts are a front's hosts; a host sends none.
	Hosts []Host `json:"hosts,omitempty"`
	// ProjectOrder is the owner's project order, one list of ids across a
	// front's hosts; absent until the owner sets one.
	ProjectOrder []string `json:"projectOrder,omitempty"`
	// HostOrder is the owner's host order as a host keeps it:
	// {names, at}; nil when none was set. A front reads the newest from its
	// hosts and orders hosts[] by it.
	HostOrder any `json:"hostOrder,omitempty"`
	// Machine is what this host runs on: laptop, desktop or server;
	// OS is its operating system ("linux", "darwin"). The fronts draw its mark.
	Machine string `json:"machine,omitempty"`
	OS      string `json:"os,omitempty"`
	// HostMarks: on a host, its copy of the owner's host marks ({marks, at}), nil when none was set; on a front, the newest marks by host
	// install id ({id: {icon, color}}).
	HostMarks any `json:"hostMarks,omitempty"`
	// AgentMark: on a host, what its own agent set for its mark and its last
	// setup run, nil when neither; a front lays it under the owner's.
	AgentMark any `json:"agentMark,omitempty"`
	// Update: on a host, its update state: the commit it
	// runs, the release it wants, how far behind, the last update and a
	// release held back; nil on a host without a release source.
	Update any `json:"update,omitempty"`
	// Freeze: on a host, the owner's freeze of all work on it:
	// {on, since}; nil when none holds.
	Freeze any `json:"freeze,omitempty"`
	// Wake: on a host, the sleep hold (V0.sleep-hold): {phase, since, woke,
	// until, jobs, wait}; nil when nothing is held.
	Wake any `json:"wake,omitempty"`
	// ProjectGroups are the replicated project groups (decision 0047):
	// includes tombstones on host /api/state for cross-host catch-up.
	ProjectGroups []core.ProjectGroup `json:"projectGroups,omitempty"`
	// GroupProviders are this host's host-local group provider policies keyed
	// by group id (decision 0047).
	GroupProviders map[string]core.ProviderPolicy `json:"groupProviders,omitempty"`
	// Capabilities advertises optional host features for rolling upgrades (decision 0031, 0054).
	Capabilities *Capabilities `json:"capabilities,omitempty"`
}

// Capabilities advertises optional host features so clients can gate new
// workspace commands safely during mixed-version rolling upgrades (decision 0054).
type Capabilities struct {
	Workspaces bool `json:"workspaces,omitempty"`
	// AnswerAtHead: thread.answer takes a merge ask's id with the head the owner
	// saw (core.AtHead) and refuses another. A front offers Merge on a
	// notification only for a host that says so (decision 0057).
	AnswerAtHead bool `json:"answerAtHead,omitempty"`
}

// Action is an owner action as clients list it.
type Action struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
	Bulk  bool   `json:"bulk,omitempty"`
}

// Host is one of a front's hosts in its state: online or since when
// not, its profiles and its deploy.
type Host struct {
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Since  string `json:"since,omitempty"`
	Error  string `json:"error,omitempty"`
	// Profiles are the host's own (decision 0015); null when the host sent none.
	Profiles []any `json:"profiles"`
	Deploy   any   `json:"deploy,omitempty"`
	// Update is the host's update state, as it sent it.
	Update any `json:"update,omitempty"`
	// Freeze is the owner's freeze of all work on the host,
	// as it sent it; nil when none holds.
	Freeze any `json:"freeze,omitempty"`
	// Wake is the host's sleep hold, as it sent it; nil when nothing is held.
	Wake any `json:"wake,omitempty"`
	// Found: not in the config; the roster brought it (a paired install).
	Found bool `json:"found,omitempty"`
	// ID is the host's key id (decision 0026): the one it reports,
	// else the one the front pinned when it first saw it.
	ID string `json:"id,omitempty"`
	// IDWas: the host now reports another id than the pinned one; the front
	// keeps following it and shows both until the owner trusts the new id.
	IDWas string `json:"idWas,omitempty"`
	// URL is the address the front dials for this host, as configured or
	// as discovery found it (Settings → Hosts shows it and its route).
	URL string `json:"url,omitempty"`
	// Machine and OS as the host reports them; none until it is seen.
	Machine string `json:"machine,omitempty"`
	OS      string `json:"os,omitempty"`
	// Link is how the front reaches the host (decision 0031 2.7, 0030 5b).
	Link *Link `json:"link,omitempty"`
	// GroupProviders are the host's host-local provider policies keyed by
	// group id (decision 0047).
	GroupProviders map[string]core.ProviderPolicy `json:"groupProviders,omitempty"`
}

// Link is the state of the front's link to one host.
type Link struct {
	State  string     `json:"state"`            // up | connecting | down
	Via    string     `json:"via"`              // peer | whois | pipe
	Opened string     `json:"opened,omitempty"` // here | them
	Since  string     `json:"since,omitempty"`
	Error  *LinkError `json:"error,omitempty"`
}

// StalledCode is the code of a host's 503 past a request's deadline:
// the host is stuck, not gone.
const StalledCode = "host-stalled"

// StalledHeader is the explicit header stamped on 503 host-stalled responses.
const StalledHeader = httpguard.StalledHeader

// LinkError says why a link is down: kind is one of timeout, refused,
// key-mismatch, not-a-member, removed, older-version, no-address, no-route,
// closed, stalled (it answers nothing in time).
type LinkError struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// WriteJSON is the one JSON reply of the host and the front.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api: write json: %v", err)
	}
}

// DecodeBody reads the request body as JSON into v, at most limit bytes. On a
// failure it answers {"ok":false,"error":...} (400, or 413 over the cap) and
// returns false: the one answer of the host and the front to a bad body.
func DecodeBody(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	return decode(w, r, v, limit, false)
}

// DecodeOptional is DecodeBody for a call whose fields are all optional: an
// empty body is fine and leaves v as it was. Any other failure (bad JSON, over
// the cap) is answered as DecodeBody does, so a malformed body never leaves a
// partly decoded v behind for the handler to act on.
func DecodeOptional(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	return decode(w, r, v, limit, true)
}

func decode(w http.ResponseWriter, r *http.Request, v any, limit int64, emptyOK bool) bool {
	err := httpguard.ReadJSON(w, r, v, limit)
	if err == nil || (emptyOK && errors.Is(err, io.EOF)) {
		return true
	}
	if st := httpguard.ReadStatus(err); st == http.StatusRequestEntityTooLarge {
		WriteJSON(w, st, Reply{Error: httpguard.TooLargeText})
	} else {
		WriteJSON(w, st, Reply{Error: "bad JSON: " + err.Error()})
	}
	return false
}

// IndexEntry is one thread in a state's index: enough for a
// device to tell which of its stored threads are current, gone or missing, and
// which to fetch first (State), without building any thread.
type IndexEntry struct {
	ID    string `json:"id"`
	Rev   int64  `json:"rev"`
	State string `json:"state"`
}

// MaxStateIDs is how many threads one `?ids=` answer holds.
const MaxStateIDs = 100
