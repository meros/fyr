package front

// The notices of decision 0057: what the front keeps for each notification a
// native app may answer, until the thing it is about is handled. It is stored,
// because fyrd restarts itself often: a press after a restart is checked as one
// before it, and a notification of a thing handled while fyrd was down is
// withdrawn when the host's state is read again.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/kvstore"
)

const (
	noticesKey = "front.notices"
	// noticeKeep is how long an open notice stands; closedKeep how long a
	// closed one is kept, to say to a late press how the thing was handled.
	noticeKeep = 7 * 24 * time.Hour
	closedKeep = 24 * time.Hour
	noticesMax = 200
)

// The codes of a press's answer.
const (
	codeDone    = "done"
	codeHandled = "handled"
	codeChanged = "changed"
	codeLocked  = "locked"
	codeOffline = "offline"
	// codeUnsure: the press was sent and no answer came. The same press again
	// changes nothing if it went through.
	codeUnsure = "unsure"
)

// notice is one offer as the front made it.
type notice struct {
	ID     string `json:"id"`
	Host   string `json:"host"`             // its name
	HostID string `json:"hostId,omitempty"` // its install id
	Thread string `json:"thread"`
	State  string `json:"state"` // the thread's attention state then
	// Decision is the ask it is about; Head and PR a merge ask's.
	Decision string `json:"decision,omitempty"`
	Head     string `json:"head,omitempty"`
	PR       int    `json:"pr,omitempty"`
	// Question and Answers (action → the option's label) of a question.
	Question string            `json:"question,omitempty"`
	Answers  map[string]string `json:"answers,omitempty"`
	// Actions are those offered, the reply included.
	Actions []string `json:"actions"`
	// Run is when the run it reports ended.
	Run *time.Time `json:"run,omitempty"`
	At  time.Time  `json:"at"`
	// Try is the press that was sent to the host, kept before it is sent.
	Try    *noticeTry    `json:"try,omitempty"`
	Closed *noticeClosed `json:"closed,omitempty"`
}

type noticeTry struct {
	Action  string         `json:"action"`
	Text    string         `json:"text,omitempty"`
	Command string         `json:"command"`
	Args    map[string]any `json:"args"`
	Word    string         `json:"word"`
}

type noticeClosed struct {
	At   time.Time `json:"at"`
	Code string    `json:"code"`
	Word string    `json:"word"`
	// Told: the devices were told to close it.
	Told bool `json:"told,omitempty"`
}

// copy is n for use without the book's lock: the parts the book changes in place
// are its own.
func (n *notice) copy() notice {
	c := *n
	if n.Try != nil {
		t := *n.Try
		c.Try = &t
	}
	if n.Closed != nil {
		x := *n.Closed
		c.Closed = &x
	}
	return c
}

func (n notice) offers(action string) bool { return slices.Contains(n.Actions, action) }

// ref is the thread as a client opens it.
func (n notice) ref() string { return threadRef(n.HostID, n.Thread) }

func threadRef(hostID, thread string) string {
	if hostID == "" {
		return thread
	}
	return hostID + "/" + thread
}

// same: both are offers of the same thing in the same state.
func (n notice) same(o notice) bool {
	return n.Host == o.Host && n.HostID == o.HostID && n.Thread == o.Thread && n.State == o.State && n.Decision == o.Decision &&
		n.Head == o.Head && slices.Equal(n.Actions, o.Actions) && timeOf(n.Run).Equal(timeOf(o.Run))
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// noticeBook holds the notices. Its lock is a leaf: nothing is locked and
// nobody is called while it is held, so it may be taken under Front.mu and
// under the pusher's lock (push.Offer.Live).
type noticeBook struct {
	store kvstore.Table
	logf  func(format string, args ...any)
	// withdraw tells the devices; nil when the pusher cannot. Never called with
	// mu held.
	withdraw func(notice, ref, why string)

	mu sync.Mutex
	// all by id; open the ids of the open ones by thread id.
	all map[string]*notice
	wg  sync.WaitGroup // the withdraws on their way (tests)
}

func newNoticeBook(store kvstore.Table, logf func(string, ...any), withdraw func(notice, ref, why string)) *noticeBook {
	b := &noticeBook{store: store, logf: logf, withdraw: withdraw, all: map[string]*notice{}}
	if store == nil {
		return b
	}
	raw, err := store.GetKV(noticesKey)
	if err != nil || raw == "" {
		return b
	}
	var ns []*notice
	if err := json.Unmarshal([]byte(raw), &ns); err != nil {
		logf("front: notices: %v", err)
		return b
	}
	for _, n := range ns {
		b.all[n.ID] = n
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, n := range b.all {
		if n.Closed != nil && !n.Closed.Told { // fyrd stopped before the devices heard
			b.tellLocked(n.copy())
		}
	}
	return b
}

func (b *noticeBook) saveLocked(now time.Time) {
	var ns []*notice
	for id, n := range b.all {
		if now.Sub(n.At) > noticeKeep || (n.Closed != nil && n.Closed.Told && now.Sub(n.Closed.At) > closedKeep) {
			delete(b.all, id)
			continue
		}
		ns = append(ns, n)
	}
	slices.SortFunc(ns, func(x, y *notice) int {
		if c := x.At.Compare(y.At); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	if over := len(ns) - noticesMax; over > 0 {
		for _, n := range ns[:over] {
			delete(b.all, n.ID)
		}
		ns = ns[over:]
	}
	if b.store == nil {
		return
	}
	raw := ""
	if len(ns) > 0 {
		j, err := json.Marshal(ns)
		if err != nil {
			b.logf("front: notices: %v", err)
			return
		}
		raw = string(j)
	}
	if err := b.store.SetKV(noticesKey, raw); err != nil {
		b.logf("front: notices: %v", err)
	}
}

// open keeps n and returns its id: the open one's when the same offer stands
// already (one push is made once per device). An older offer of the thread is
// closed: its notification is replaced.
func (b *noticeBook) open(n notice, now time.Time) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.all {
		if o.Closed == nil && o.same(n) {
			return o.ID
		}
	}
	for _, o := range b.all {
		if o.Closed == nil && o.Thread == n.Thread && o.HostID == n.HostID && o.Host == n.Host {
			b.closeLocked(o, codeChanged, "There is a newer notification", now)
		}
	}
	var id [12]byte
	rand.Read(id[:])
	n.ID, n.At = "n_"+hex.EncodeToString(id[:]), now
	b.all[n.ID] = &n
	b.saveLocked(now)
	return n.ID
}

// live: the offer still stands.
func (b *noticeBook) live(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.all[id]
	return n != nil && n.Closed == nil
}

func (b *noticeBook) get(id string) (notice, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := b.all[id]; n != nil {
		return n.copy(), true
	}
	return notice{}, false
}

// openOn are the open notices of a host's thread; of all its threads for "".
func (b *noticeBook) openOn(host, hostID, thread string) []notice {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []notice
	for _, n := range b.all {
		if n.Closed == nil && (thread == "" || n.Thread == thread) && n.on(host, hostID) {
			out = append(out, n.copy())
		}
	}
	return out
}

// on: the notice is about a thread of that host, by its install id when both
// are known.
func (n notice) on(host, hostID string) bool {
	if n.HostID != "" && hostID != "" {
		return n.HostID == hostID
	}
	return n.Host == host
}

// tried keeps the press that is about to be sent. The same action pressed
// before (with the same text) gives that press back: it is sent again with its
// own command id and arguments, so the host does it once.
func (b *noticeBook) tried(id string, t noticeTry, now time.Time) noticeTry {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.all[id]
	if n == nil {
		return t
	}
	if n.Try != nil && n.Try.Action == t.Action && n.Try.Text == t.Text {
		return *n.Try
	}
	n.Try = &t
	b.saveLocked(now)
	return t
}

// forgetTry: the host refused the press, so the next one is a new command.
func (b *noticeBook) forgetTry(id, command string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := b.all[id]; n != nil && n.Try != nil && n.Try.Command == command {
		n.Try = nil
		b.saveLocked(now)
	}
}

// close ends an offer and withdraws its notification from every device. One
// that is closed already gets the better word of a press that went through.
func (b *noticeBook) close(id, code, word string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.all[id]
	if n == nil {
		return
	}
	if n.Closed != nil {
		if code == codeDone && n.Closed.Code != codeDone {
			n.Closed.Code, n.Closed.Word = code, word
			b.saveLocked(now)
		}
		return
	}
	b.closeLocked(n, code, word, now)
	b.saveLocked(now)
}

func (b *noticeBook) closeLocked(n *notice, code, word string, now time.Time) {
	n.Closed = &noticeClosed{At: now, Code: code, Word: word}
	b.tellLocked(n.copy())
}

// answered puts how a question was answered on the notices about it, for a
// late press. The event may come before or after the thread it closed.
func (b *noticeBook) answered(host, hostID, thread, decision, word string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	changed := false
	for _, n := range b.all {
		if n.Thread != thread || n.Decision != decision || !n.on(host, hostID) {
			continue
		}
		switch {
		case n.Closed == nil:
			b.closeLocked(n, codeHandled, word, now)
			changed = true
		case n.Closed.Code == codeHandled:
			n.Closed.Word, changed = word, true
		}
	}
	if changed {
		b.saveLocked(now)
	}
}

// tellLocked withdraws on a goroutine of its own: the pusher has its own lock
// and writes its queue, and the caller may hold Front.mu.
func (b *noticeBook) tellLocked(n notice) {
	if b.withdraw == nil {
		if o := b.all[n.ID]; o != nil && o.Closed != nil {
			o.Closed.Told = true
		}
		return
	}
	b.wg.Go(func() {
		b.withdraw(n.ID, n.ref(), n.Closed.Word)
		b.mu.Lock()
		defer b.mu.Unlock()
		if o := b.all[n.ID]; o != nil && o.Closed != nil && !o.Closed.Told {
			o.Closed.Told = true
			b.saveLocked(time.Now())
		}
	})
}

// ---- the front's side: what the host streams say of the open notices ----

// noticesLocked closes the notices of thread id on l that no longer stand; d is
// the thread as it is now, nil when it is gone. Called with f.mu held.
func (f *Front) noticesLocked(l *link, id string, d *threadDoc) {
	hostID := f.idOfLocked(l)
	open := f.notes.book.openOn(l.name(), hostID, id)
	if len(open) == 0 {
		return
	}
	var t *api.Thread
	if d != nil {
		var x api.Thread
		if json.Unmarshal(d.b, &x) != nil || x.Thread == nil {
			return // unreadable is not handled
		}
		t = &x
	}
	atHead := l.answersAtHead()
	for _, n := range open {
		if code, word, is := n.over(t, atHead); is {
			f.notes.book.close(n.ID, code, word, time.Now())
		}
	}
}

// noticesReadLocked is noticesLocked for every thread of l, after its state was
// read: what was handled while the front did not follow it. A thread still to
// be read (l.unread) is judged when it comes. Called with f.mu held.
func (f *Front) noticesReadLocked(l *link) {
	seen := map[string]bool{}
	for _, n := range f.notes.book.openOn(l.name(), f.idOfLocked(l), "") {
		if !seen[n.Thread] && !l.unread[n.Thread] {
			seen[n.Thread] = true
			f.noticesLocked(l, n.Thread, l.raw[n.Thread])
		}
	}
}

// answersAtHead: the host checks a merge's head with the answer
// (api.Capabilities.AnswerAtHead). Called with Front.mu held.
func (l *link) answersAtHead() bool {
	c, _ := l.env["capabilities"].(map[string]any)
	on, _ := c["answerAtHead"].(bool)
	return on
}

// decisionClosed reads an event frame of l for the word of an answer.
func (f *Front) decisionClosed(l *link, data []byte) {
	if !strings.Contains(string(data), `"decision.closed"`) {
		return
	}
	var ev struct {
		Subject, Type string
		Data          struct {
			ID, Answer string
			Cancelled  bool
		}
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type != "decision.closed" || ev.Data.ID == "" {
		return
	}
	word := ""
	if ev.Data.Cancelled {
		word = "The question was closed without an answer"
	} else if _, a, ok := strings.Cut(ev.Data.Answer, " → "); ok && !strings.Contains(a, " → ") {
		word = "Answered: " + shortLine(a)
	}
	if word == "" {
		return
	}
	f.mu.Lock()
	hostID := f.idOfLocked(l)
	f.mu.Unlock()
	f.notes.book.answered(l.name(), hostID, ev.Subject, ev.Data.ID, word, time.Now())
}
