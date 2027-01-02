package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/engine/tools"
	"github.com/meros/fyr/internal/store"
)

// window allows max calls per key in a sliding span: the runaway limits of
// agent tools (threads, screenshots). When st and key are set,
// timestamps survive fyrd restarts.
type window struct {
	mu   sync.Mutex
	st   *store.Store
	key  string
	hits map[string][]time.Time
	max  int
	span time.Duration
}

func (w *window) load(now time.Time) {
	if w.st == nil || w.key == "" {
		return
	}
	raw, _ := w.st.GetKV(w.key)
	if raw == "" {
		return
	}
	var m map[string][]time.Time
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hits = map[string][]time.Time{}
	for k, ts := range m {
		var keep []time.Time
		for _, t := range ts {
			if now.Sub(t) < w.span {
				keep = append(keep, t)
			}
		}
		if len(keep) > 0 {
			w.hits[k] = keep
		}
	}
}

func (w *window) saveLocked(now time.Time) {
	if w.st == nil || w.key == "" {
		return
	}
	out := map[string][]time.Time{}
	for k, ts := range w.hits {
		var keep []time.Time
		for _, t := range ts {
			if now.Sub(t) < w.span {
				keep = append(keep, t)
			}
		}
		if len(keep) > 0 {
			out[k] = keep
		} else {
			delete(w.hits, k)
		}
	}
	if len(out) == 0 {
		w.st.SetKV(w.key, "")
		return
	}
	if b, err := json.Marshal(out); err == nil {
		w.st.SetKV(w.key, string(b))
	}
}

func (w *window) allow(key string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hits == nil {
		w.hits = map[string][]time.Time{}
	}
	keep := w.hits[key][:0]
	for _, t := range w.hits[key] {
		if now.Sub(t) < w.span {
			keep = append(keep, t)
		}
	}
	if len(keep) >= w.max {
		w.hits[key] = keep
		return false
	}
	w.hits[key] = append(keep, now)
	w.saveLocked(now)
	return true
}

// lastMessages reads a thread's log back from its end until it holds want
// messages (user turns and agent text blocks), so a run of tool calls cannot
// push the words out of the window. It reads at most
// readScanCap events; more reports that older events were left unread.
func (e *Engine) lastMessages(id string, want int) (evs []store.Event, more bool, err error) {
	const page = 500
	before := int64(math.MaxInt64)
	n := 0
	for len(evs) < readScanCap {
		got, err := e.EventsBefore(id, before, page)
		if err != nil {
			return nil, false, err
		}
		if len(got) == 0 {
			return evs, false, nil
		}
		before = got[0].Seq
		// Walk the page back from its end; cut where the want-th message starts.
		for i := len(got) - 1; i >= 0; i-- {
			n += messages(got[i])
			if n >= want {
				evs = append(got[i:], evs...)
				older, err := e.EventsBefore(id, got[i].Seq, 1)
				return evs, err == nil && len(older) > 0, err
			}
		}
		evs = append(got, evs...)
		if len(got) < page {
			return evs, false, nil
		}
	}
	return evs, true, nil
}

// readScanCap bounds how far back thread_read looks for messages.
const readScanCap = 20000

// messages counts the words an event holds for thread_read: a user turn, or
// the text blocks of a top-level agent message.
func messages(ev store.Event) int {
	n := 0
	for _, t := range readTurns([]store.Event{ev}) {
		switch t.Kind {
		case turnUser:
			n++
		case turnAgent:
			for _, p := range t.Parts {
				if p.Tool == "" {
					n++
				}
			}
		}
	}
	return n
}

// threadText renders a thread's last turns as plain text for thread_read.
func threadText(evs []store.Event) string {
	var b strings.Builder
	tools := 0
	flush := func() {
		if tools > 0 {
			fmt.Fprintf(&b, "  (%d tool calls)\n", tools)
			tools = 0
		}
	}
	for _, t := range readTurns(evs) {
		switch t.Kind {
		case turnUser:
			flush()
			fmt.Fprintf(&b, "%s: %s\n", speaker("User", t.From), strings.TrimSpace(t.Text))
		case turnAgent:
			for _, p := range t.Parts {
				if p.Tool != "" {
					tools++
					continue
				}
				flush()
				fmt.Fprintf(&b, "Agent: %s\n", strings.TrimSpace(p.Text))
			}
		case turnEnded:
			flush()
		}
	}
	flush()
	return core.TruncTail(b.String(), 8000)
}

// SendToThread delivers an agent's message from thread self to thread id
// (thread_send, #48): at once, or kept until the owner answers the thread's
// open question or approval. It returns the receiver's title.
func (e *Engine) SendToThread(self, id, text string) (title string, kept bool, err error) {
	if id == self {
		return "", false, errors.New("that is this thread")
	}
	t, ok := e.Thread(id)
	if !ok {
		return "", false, fmt.Errorf("no thread %q", id)
	}
	if w := core.QuotaWaitText(&t, e.Now()); w != "" {
		// the provider would refuse the turn again.
		return "", false, fmt.Errorf("that thread is stopped by the provider's quota (%s); it continues by itself at the reset, so do not message it now", strings.ToLower(w))
	}
	if core.AccountOut(&t, e.Now()) && !t.Running {
		// its account is out; a turn now meets the limit.
		return "", false, errors.New("that thread's provider account is out of quota until its reset, so do not message it now")
	}
	if !e.sendLimit.allow(self, e.Now()) {
		return "", false, errors.New("send limit: 10 messages per 5 minutes per thread")
	}
	if len(t.Decisions) > 0 {
		// the owner's card comes first; the message waits
		// on the thread and goes after the answer, marked as having waited.
		r := e.submit(core.Input{Source: core.FromAgent, From: self, Kind: core.KindThreadKeep, Thread: id, Args: core.Args{"text": text}, CmdID: NewID("agent_")})
		if !r.OK {
			return "", false, errors.New(r.Error)
		}
		return t.Title, true, nil
	}
	// #48: the receiving thread's Input is the agent's, naming this thread.
	r := e.submit(core.Input{Source: core.FromAgent, From: self, Kind: "thread.send", Thread: id, Args: core.Args{"text": text}, CmdID: NewID("agent_")})
	if !r.OK {
		return "", false, errors.New(r.Error)
	}
	return t.Title, false, nil
}

// MakeTitle writes a thread's title from its conversation so far with a
// small model (thread_rename {regenerate: true}).
func (e *Engine) MakeTitle(id string) (string, error) { return e.makeTitle(id, false) }

// StartThread starts a thread for an agent's thread_new: within the limit of
// 12 an hour, as a child of self, in self's goal on point when joinGoal.
// When args names project (name or id), cwd is resolved from that project's
// folder so the target project's provider policy, playbook and settings apply
// automatically (V0.multi-repo-hygiene).
func (e *Engine) StartThread(self string, args core.Args, joinGoal bool, point string) (string, error) {
	if proj := strings.TrimSpace(args.Str("project")); proj != "" {
		delete(args, "project")
		p, ok := e.findProject(proj)
		if !ok {
			return "", fmt.Errorf("no project %q on this host", proj)
		}
		if p.Folder == "" {
			return "", fmt.Errorf("project %q has no folder", p.Name)
		}
		cwd := strings.TrimSpace(args.Str("cwd"))
		switch {
		case cwd == "":
			args["cwd"] = p.Folder
		case !filepath.IsAbs(cwd):
			joined := filepath.Clean(filepath.Join(p.Folder, cwd))
			if !core.Covers(p.Folder, joined) {
				return "", fmt.Errorf("cwd %q is outside project %q's folder %q", cwd, p.Name, p.Folder)
			}
			args["cwd"] = joined
		default:
			clean := filepath.Clean(cwd)
			if !core.Covers(p.Folder, clean) {
				return "", fmt.Errorf("cwd %q is outside project %q's folder %q", cwd, p.Name, p.Folder)
			}
			args["cwd"] = clean
		}
	}
	if strings.TrimSpace(args.Str("cwd")) == "" {
		if t, ok := e.Thread(self); ok {
			args["cwd"] = t.Cwd
		}
	}
	if !e.newLimit.allow(self, e.Now()) {
		return "", errors.New("limit: 12 new threads an hour per thread")
	}
	if g := e.goalOf(self); g != nil && joinGoal {
		args["goalId"], args["point"] = g.ID, point
	}
	args, err := childArgs(e, self, args)
	if err != nil {
		return "", err
	}
	r := e.submit(core.Input{Source: core.FromAgent, From: self, Kind: "thread.create", Args: args, CmdID: NewID("agent_")})
	if !r.OK {
		return "", errors.New(r.Error)
	}
	return r.ThreadID, nil
}

// HoldThreads is thread_hold. A thread the agent may
// not hold, or that is so already, is left alone and says why.
func (e *Engine) HoldThreads(self string, ids []string, goal bool, why string, resume bool) ([]tools.HoldOutcome, error) {
	me, ok := e.Thread(self)
	if !ok {
		return nil, fmt.Errorf("no thread %q", self)
	}
	g := e.goalOf(self)
	if goal {
		if g == nil {
			return nil, errors.New("this thread is in no goal; name the threads")
		}
		for _, id := range g.Threads {
			// A settled thread has no work to pause; hold it by id to bring
			// it back.
			if t, ok := e.Thread(id); ok && id != self && !t.Asleep() && (t.Hold != nil) == resume {
				ids = append(ids, id)
			}
		}
	}
	kind, args := core.KindHold, core.Args{"why": why, "fromTitle": me.Title}
	if resume {
		kind, args = core.KindResume, core.Args{}
	}
	out := make([]tools.HoldOutcome, 0, len(ids))
	for _, id := range ids {
		t, ok := e.Thread(id)
		if !ok {
			return out, fmt.Errorf("no thread %q", id)
		}
		o := tools.HoldOutcome{ID: id, Title: t.Title}
		if o.Err = core.HoldReach(&t, g, self); o.Err == "" {
			if r := e.submit(core.Input{Source: core.FromAgent, From: self, Kind: kind, Thread: id, Args: maps.Clone(args), CmdID: NewID("agent_")}); !r.OK {
				o.Err = r.Error
			}
		}
		out = append(out, o)
	}
	return out, nil
}
