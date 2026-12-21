package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/store"
)

// window allows max calls per key in a sliding span: the runaway limits of
// agent tools (V0.22 threads, V0.19 screenshots). When st and key are set,
// timestamps survive fyrd restarts (V0.persist-runtime-state).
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
// push the words out of the window (V0.thread-read-messages). It reads at most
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

func (e *Engine) threadTools(s *mcp.Server) {

	s.Add(mcp.Tool{Name: "thread_send",
		Description: "Send a message to another Fyr thread's agent; it starts or steers that thread's run, and the receiver sees which thread wrote it. You cannot answer another thread's questions or approvals: those belong to the user. A message to a thread with an open question or approval is kept and delivered after the owner answers it.",
		Schema:      obj(map[string]any{"id": str("The thread id."), "text": str("The message.")}, "id", "text"),
		Call: func(_ context.Context, self string, a map[string]any) (string, error) {
			id, _ := a["id"].(string)
			text, _ := a["text"].(string)
			if id == self {
				return "", errors.New("that is this thread")
			}
			t, ok := e.Thread(id)
			if !ok {
				return "", fmt.Errorf("no thread %q", id)
			}
			if w := core.QuotaWaitText(&t, e.Now()); w != "" {
				// V0.quota-held-wakes: the provider would refuse the turn again.
				return "", fmt.Errorf("that thread is stopped by the provider's quota (%s); it continues by itself at the reset, so do not message it now", strings.ToLower(w))
			}
			if core.AccountOut(&t, e.Now()) && !t.Running {
				// V0.quota-account-out: its account is out; a turn now meets the limit.
				return "", errors.New("that thread's provider account is out of quota until its reset, so do not message it now")
			}
			if !e.sendLimit.allow(self, e.Now()) {
				return "", errors.New("send limit: 30 messages an hour per thread")
			}
			if len(t.Decisions) > 0 {
				// V0.kept-sends: the owner's card comes first; the message waits
				// on the thread and goes after the answer, marked as having waited.
				r := e.submit(core.Input{Source: core.FromAgent, From: self, Kind: core.KindThreadKeep, Thread: id, Args: core.Args{"text": text}, CmdID: NewID("agent_")})
				if !r.OK {
					return "", errors.New(r.Error)
				}
				return fmt.Sprintf("Kept for %q (%s): it has an open question or approval for the owner, so your message is delivered after the owner answers or it is withdrawn, marked as having waited. Do not send it again.", t.Title, id), nil
			}
			// #48: the receiving thread's Input is the agent's, naming this thread.
			r := e.submit(core.Input{Source: core.FromAgent, From: self, Kind: "thread.send", Thread: id, Args: core.Args{"text": text}, CmdID: NewID("agent_")})
			if !r.OK {
				return "", errors.New(r.Error)
			}
			return fmt.Sprintf("Sent to %q (%s).", t.Title, id), nil
		}})

	s.Add(mcp.Tool{Name: "thread_rename",
		Description: "Rename this Fyr thread, or a thread this thread started (id), so the owner's list says what the work is. Fyr titles a thread by itself after its first run and when its goal is clear; rename it when that title is wrong. Give a short, specific title (3 to 8 words, at most 50 characters, in the language the owner writes in): the goal of the work, like an issue title (\"Header overlaps the menu on phones\"), not the step you are at now. Your title stops Fyr's own. Or pass regenerate: true instead of a title, and Fyr writes one from the thread's conversation so far with a small model. A name the owner gave is kept.",
		Schema: obj(map[string]any{"title": str("The new title."), "id": str("Optional: a thread this thread started; default this thread."),
			"regenerate": map[string]any{"type": "boolean", "description": "Fyr writes the title from the conversation so far; give no title."}}),
		Call: func(_ context.Context, self string, a map[string]any) (string, error) {
			id := sArg(a, "id")
			if id == "" {
				id = self
			}
			t, ok := e.Thread(id)
			if !ok {
				return "", fmt.Errorf("no thread %q", id)
			}
			if id != self && t.Parent != self {
				return "", errors.New("you can rename this thread or a thread it started")
			}
			title := sArg(a, "title")
			if regen, _ := a["regenerate"].(bool); regen {
				// V0.108: no call for a name the owner keeps.
				if err := core.CanWrite(core.FieldThreadTitle, core.ByAgent, t.TitleBy, "this thread"); err != nil {
					return "", err
				}
				made, err := e.makeTitle(id, false)
				if err != nil {
					return "", errors.New(core.TitleFailed(err.Error()))
				}
				title = made
			}
			if _, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindThreadRename, Thread: id, Args: map[string]any{"title": title}}); err != nil {
				return "", err
			}
			t, _ = e.Thread(id)
			return fmt.Sprintf("The thread is now %q.", t.Title), nil
		}})

	s.Add(mcp.Tool{Name: "thread_new",
		Description: "Start a new Fyr thread (a separate agent session) in a folder with a first message, for work that should run on its own. The user sees it in the inbox, marked as started by this thread. When it continues this thread's work, give its changes this work's change group or after. At most 12 an hour.",
		Schema: obj(map[string]any{"cwd": str("The folder to work in (absolute path)."), "text": str("The first message: a full brief."),
			"title": str("A short title."), "model": str("Optional model id."),
			"point":    str("When this thread is in a goal: the id of the point the new thread works on."),
			"separate": map[string]any{"type": "boolean", "description": "The work does not belong to this thread's goal. Without it the new thread joins the goal."}}, "cwd", "text"),
		Call: func(_ context.Context, self string, a map[string]any) (string, error) {
			if strings.TrimSpace(sArg(a, "text")) == "" { // V0.empty-thread-start is the owner's: an agent's thread carries its brief
				return "", errors.New("text is required: the new thread's first message, a full brief")
			}
			if !e.newLimit.allow(self, e.Now()) {
				return "", errors.New("limit: 12 new threads an hour per thread")
			}
			args := core.Args{}
			for _, k := range []string{"cwd", "text", "title", "model"} {
				if v, ok := a[k].(string); ok && v != "" {
					args[k] = v
				}
			}
			if g := e.goalOf(self); g != nil && a["separate"] != true {
				args["goalId"], args["point"] = g.ID, sArg(a, "point")
			}
			var err error
			args, err = childArgs(e, self, args)
			if err != nil {
				return "", err
			}
			r := e.submit(core.Input{Source: core.FromAgent, From: self, Kind: "thread.create", Args: args, CmdID: NewID("agent_")})
			if !r.OK {
				return "", errors.New(r.Error)
			}
			return fmt.Sprintf("Started thread %s.", r.ThreadID), nil
		}})
}
