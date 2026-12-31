package desktop

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	plasma = Server{Name: "Plasma", Caps: []string{"actions", "body", "body-markup", "inline-reply"}}
	gnome  = Server{Name: "gnome-shell", Caps: []string{"actions", "body", "body-markup", "sound"}}
	swaync = Server{Name: "SwayNotificationCenter", Caps: []string{"actions", "body", "inline-reply"}}
	mako   = Server{Name: "mako", Caps: []string{"actions", "body"}}
	plain  = Server{Name: "x", Caps: []string{"body"}}
)

func question(labels ...string) Notice {
	n := Notice{Title: "Add login", Body: "Which?", State: "asking", Ref: "H/a", ID: "n1", Complete: true, Reply: &ReplyOffer{Placeholder: "Your answer"}, Private: "Something waits for you"}
	for i, l := range labels {
		n.Actions = append(n.Actions, Action{ID: fmt.Sprintf("answer%d", i+1), Label: l, Role: "answer"})
	}
	n.Actions = append(n.Actions, Action{ID: "snooze", Label: "Snooze", Role: "snooze"})
	return n
}

func keys(bs []Button) string {
	var out []string
	for _, b := range bs {
		out = append(out, b.Key)
	}
	return strings.Join(out, " ")
}

func TestButtonsPerServer(t *testing.T) {
	merge := Notice{ID: "m", Complete: true, Actions: []Action{{ID: "merge", Label: "Merge", Role: "merge"}, {ID: "notNow", Label: "Not now", Role: "decline"}, {ID: "open", Label: "Look first", Role: "open"}}}
	many := question()
	many.Complete = false
	many.Actions = []Action{{ID: "open", Label: "Open", Role: "open"}, {ID: "snooze", Label: "Snooze", Role: "snooze"}}
	partial := question("a", "b") // not every choice there is
	partial.Complete = false
	for _, c := range []struct {
		what string
		s    Server
		n    Notice
		want string
	}{
		{"all of it fits", plasma, question("a", "b", "c", "d"), "default answer1 answer2 answer3 answer4 inline-reply snooze"},
		{"swaync's reply may be off, so one that opens the card is there too", swaync, question("a", "b"), "default answer1 answer2 inline-reply reply-open snooze"},
		{"GNOME: two choices and a way to answer in words", gnome, question("a", "b"), "default answer1 answer2 reply-open"},
		{"GNOME: three choices fill it", gnome, question("a", "b", "c"), "default answer1 answer2 answer3"},
		{"GNOME: four do not fit, so none shows", gnome, question("a", "b", "c", "d"), "default open snooze"},
		{"GNOME: a merge", gnome, merge, "default merge notNow open"},
		{"nothing drawn", mako, question("a", "b"), "default"},
		{"no actions at all", plain, question("a", "b"), ""},
		{"an open there already is the way to answer in words", gnome, many, "default open snooze"},
		{"a part of the choices never stands as if it were all", plasma, partial, "default open inline-reply snooze"},
		{"no offer", plasma, Notice{Ref: "H/a"}, "default"},
	} {
		if got := keys(c.s.Buttons(c.n)); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
}

// screen is a notification server on a table.
type screen struct {
	mu    sync.Mutex
	next  uint32
	notes map[uint32]Note
	log   []string
	fail  bool
}

func (s *screen) Post(n Note) (uint32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return 0, errors.New("no server")
	}
	id := n.Replaces
	if _, ok := s.notes[id]; !ok { // a closed one gets a new id
		s.next++
		id = s.next
	}
	if s.notes == nil {
		s.notes = map[uint32]Note{}
	}
	s.notes[id] = n
	s.log = append(s.log, fmt.Sprintf("post %d quiet=%v %s", id, n.Silent, n.Body))
	return id, nil
}
func (s *screen) CloseNote(id uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.notes, id)
	s.log = append(s.log, fmt.Sprintf("close %d", id))
}
func (s *screen) only(t *testing.T) (uint32, Note) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.notes) != 1 {
		t.Fatalf("%d notifications on the screen: %v", len(s.notes), s.log)
	}
	for id, n := range s.notes {
		return id, n
	}
	return 0, Note{}
}
func (s *screen) empty() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.notes) == 0 }

type pressed struct{ notice, action, text, command string }

func newCenter(s Server) (*Center, *screen, *[]pressed, *[]string, *Pressed) {
	sc, sent, opened, answer := &screen{}, &[]pressed{}, &[]string{}, &Pressed{Code: "done"}
	c := &Center{Screen: sc, Open: func(p string) { *opened = append(*opened, p) },
		Act: func(notice, action, text, id string) (Pressed, error) {
			*sent = append(*sent, pressed{notice, action, text, id})
			if answer.Code == "" {
				return Pressed{}, errors.New("no answer")
			}
			return *answer, nil
		}}
	c.SetServer(s)
	return c, sc, sent, opened, answer
}

func TestAPressSendsTheActionAndTheNotificationGoes(t *testing.T) {
	c, sc, sent, opened, _ := newCenter(plasma)
	c.Show(question("a", "b"))
	id, _ := sc.only(t)
	c.Invoked(id, "answer2")()
	c.Closed(id) // a server closes it at the press
	if len(*sent) != 1 || (*sent)[0].action != "answer2" || (*sent)[0].notice != "n1" || (*sent)[0].command == "" || !sc.empty() || len(*opened) != 0 {
		t.Fatalf("sent %+v, opened %v, screen %v", *sent, *opened, sc.log)
	}
	c.Invoked(99, "answer1")()
	if len(*sent) != 1 {
		t.Fatal("another app's notification")
	}
}

func TestAClickAndOpenOpenTheCard(t *testing.T) {
	for _, key := range []string{"default", "open", "reply-open"} {
		c, sc, sent, opened, _ := newCenter(gnome)
		n := question("a", "b")
		n.URL = "/?ws=w"
		c.Show(n)
		id, _ := sc.only(t)
		c.Invoked(id, key)()
		if len(*sent) != 0 || len(*opened) != 1 || (*opened)[0] != "/?ws=w" {
			t.Fatalf("%s: sent %v opened %v", key, *sent, *opened)
		}
	}
}

func TestARefusedPressSaysWhyInItsPlace(t *testing.T) {
	for _, c := range []struct {
		code, buttons string
		opens         bool
	}{
		{"handled", "default", false}, {"changed", "default", false},
		{"offline", "default answer1 answer2 inline-reply snooze", false},
		{"unsure", "default answer1 answer2 inline-reply snooze", false},
		{"", "default answer1 answer2 inline-reply snooze", false},
		{"locked", "", true},
	} {
		ce, sc, sent, opened, answer := newCenter(plasma)
		*answer = Pressed{Code: c.code, Word: "the word"}
		ce.Show(question("a", "b"))
		id, _ := sc.only(t)
		ce.Closed(id)
		sc.CloseNote(id)
		_ = ce
		// The server closed it at the press, before the signal is handled or after.
		ce.Show(question("a", "b"))
		id, _ = sc.only(t)
		sc.CloseNote(id)
		ce.Invoked(id, "answer1")()
		if c.opens {
			if len(*opened) != 1 || !sc.empty() {
				t.Fatalf("locked opens the card: %v %v", *opened, sc.log)
			}
			continue
		}
		id2, n := sc.only(t)
		if len(*opened) != 0 || !n.Silent || keys(n.Buttons) != c.buttons {
			t.Fatalf("%q: opened %v, %+v", c.code, *opened, n)
		}
		if c.code != "" && n.Body != "the word" {
			t.Fatalf("%q: body %q", c.code, n.Body)
		}
		if strings.Contains(c.buttons, "answer1") { // the same press again is the same command
			answer.Code = "done"
			ce.Invoked(id2, "answer1")()
			if (*sent)[0].command != (*sent)[1].command {
				t.Fatalf("%q: another command %v", c.code, *sent)
			}
		} else { // its word stays when the front withdraws the notice after
			ce.Withdraw("n1")
			sc.only(t)
		}
	}
}

func TestATypedReply(t *testing.T) {
	c, sc, sent, _, answer := newCenter(plasma)
	c.Show(question("a"))
	id, n := sc.only(t)
	if n.Placeholder != "Your answer" {
		t.Fatalf("%+v", n)
	}
	c.Replied(id, "  ")()
	if len(*sent) != 0 {
		t.Fatal("an empty reply is none")
	}
	*answer = Pressed{Code: "offline", Word: "host-a is offline."}
	c.Replied(id, " use tabs ")()
	if len(*sent) != 1 || (*sent)[0].action != "reply" || (*sent)[0].text != "use tabs" {
		t.Fatalf("%+v", *sent)
	}
	if _, n = sc.only(t); !strings.Contains(n.Body, "host-a is offline.") || !strings.Contains(n.Body, "use tabs") {
		t.Fatalf("what was typed is not lost: %q", n.Body)
	}
	c.Replied(id, strings.Repeat("x", 8193))()
	if len(*sent) != 1 {
		t.Fatal("too long for a press")
	}
	// The same words again are the same command; other words are another.
	c.Replied(id, "use tabs")()
	c.Replied(id, "use spaces")()
	if s := *sent; s[0].command != s[1].command || s[1].command == s[2].command {
		t.Fatalf("%+v", s)
	}
}

func TestWithdrawCloses(t *testing.T) {
	c, sc, _, _, _ := newCenter(plasma)
	c.Show(question("a"))
	c.Withdraw("other")
	sc.only(t)
	c.Withdraw("n1")
	if !sc.empty() {
		t.Fatal(sc.log)
	}
	// A newer notice of the thread took the place: the older withdraw is late.
	c.Show(question("a"))
	n := question("b")
	n.ID = "n2"
	c.Show(n)
	c.Withdraw("n1")
	sc.only(t)
}

// While the screen is known to be locked: neutral words, no action, no press.
// After the unlock the real text comes without a second alert.
func TestALockedScreen(t *testing.T) {
	c, sc, sent, opened, _ := newCenter(plasma)
	c.Show(question("a"))
	before, _ := sc.only(t)
	c.SetLocked(true)
	c.Invoked(before, "answer1")()
	c.Replied(before, "x")()
	if len(*sent)+len(*opened) != 0 {
		t.Fatal("a press on a locked screen did something")
	}
	n := question("b")
	n.Ref, n.ID, n.Title = "H/b", "n2", "Secret plan"
	c.Show(n)
	_, note := func() (uint32, Note) {
		sc.mu.Lock()
		defer sc.mu.Unlock()
		return 2, sc.notes[2]
	}()
	if note.Summary != "Fyr" || note.Body != "Something waits for you" || len(note.Buttons) != 0 || note.Silent {
		t.Fatalf("locked: %+v", note)
	}
	bare := Notice{Title: "Secret", Body: "words", Ref: "H/c", State: "done"} // no neutral words of its own
	c.Show(bare)
	if got := sc.notes[3]; strings.Contains(got.Summary+got.Body, "Secret") || strings.Contains(got.Body, "words") {
		t.Fatalf("locked: %+v", got)
	}
	posts := len(sc.log)
	c.SetLocked(false)
	if got := sc.notes[2]; got.Summary != "Secret plan" || !got.Silent || keys(got.Buttons) != "default answer1 inline-reply snooze" || got.Replaces != 2 {
		t.Fatalf("unlocked: %+v", got)
	}
	if len(sc.log) != posts+2 {
		t.Fatalf("only what was shown locked is shown again: %v", sc.log)
	}
}

func TestOneNotificationPerThreadAndTheStaleOnes(t *testing.T) {
	c, sc, _, _, _ := newCenter(plasma)
	c.Show(Notice{Title: "Add login", Body: "Which?", State: "asking", Ref: "H/a"})
	id, n := sc.only(t)
	if n.Urgency != 1 {
		t.Fatalf("%+v", n)
	}
	c.Show(Notice{Title: "Add login", Body: "Done", State: "done", Ref: "H/a"})
	id2, n := sc.only(t)
	if id2 != id || n.Urgency != 0 || n.Silent {
		t.Fatalf("%d %+v", id2, n)
	}
	c.Stale("a", "done")
	sc.only(t)
	c.Stale("a", "working")
	if !sc.empty() {
		t.Fatal("a thread that moved on keeps no notification")
	}
	c.Show(Notice{Title: "Fyr", Body: "2 finished", State: "summary"})
	c.Show(Notice{Title: "Fyr", Body: "3 finished", State: "summary"})
	sc.only(t)
	c.Stale("", "summary")
	if !sc.empty() {
		t.Fatal("opening Fyr clears its summaries")
	}
	c.Show(Notice{Title: "q", State: "quota", Ref: "H/q"})
	c.Stale("q", "asking")
	sc.only(t)
	c.Stale("q", "working")
	if !sc.empty() {
		t.Fatal("quota")
	}
}

func TestANewServerStartsClean(t *testing.T) {
	c, sc, _, opened, _ := newCenter(gnome)
	c.Show(question("a", "b"))
	id, _ := sc.only(t)
	sc.notes = nil // the old server took its notifications along
	c.SetServer(plasma)
	c.Invoked(id, "default")()
	if len(*opened) != 0 {
		t.Fatal("an id of the old server")
	}
	c.Show(question("a", "b"))
	if _, n := sc.only(t); n.Replaces != 0 || !strings.Contains(keys(n.Buttons), "inline-reply") {
		t.Fatalf("%+v", n)
	}
}

func TestTextIsNotMarkup(t *testing.T) {
	c, sc, _, _, _ := newCenter(plasma)
	c.Show(Notice{Title: "a <b> & c", Body: "Use List<T> & x?", Ref: "H/a"})
	if _, n := sc.only(t); n.Body != "Use List&lt;T&gt; &amp; x?" || n.Summary != "a <b> & c" {
		t.Fatalf("%+v", n)
	}
	c.SetServer(plain)
	sc.notes = nil
	c.Show(Notice{Title: "t", Body: "a & b", Ref: "H/a"})
	if _, n := sc.only(t); n.Body != "a & b" {
		t.Fatalf("%+v", n)
	}
}

// A press takes up to 20 s; what comes meanwhile is not held up by it.
func TestAPressOnItsWayHoldsNothingUp(t *testing.T) {
	c, sc, _, _, _ := newCenter(plasma)
	started, answer := make(chan bool), make(chan Pressed)
	calls := 0
	c.Act = func(string, string, string, string) (Pressed, error) {
		calls++
		started <- true
		return <-answer, nil
	}
	c.Show(question("a", "b"))
	id, _ := sc.only(t)
	done := make(chan bool)
	go func() { c.Invoked(id, "answer1")(); done <- true }()
	<-started
	c.Invoked(id, "answer2")() // a second press while the first is on its way does nothing
	n := question("x")
	n.Ref, n.ID = "H/b", "n2"
	c.Show(n)
	c.Withdraw("n1") // the device that pressed hears it too, maybe first
	answer <- Pressed{Code: "done"}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stuck")
	}
	if _, n := sc.only(t); n.Buttons[1].Label != "x" || calls != 1 {
		t.Fatalf("%+v, %d calls", n, calls)
	}
}

// A notice about no thread (a test push) is pressed and replaced like others.
func TestANoticeWithoutAThread(t *testing.T) {
	c, sc, sent, _, _ := newCenter(plasma)
	n := question("a")
	n.Ref = ""
	c.Show(n)
	c.Show(n)
	if len(sc.notes) != 2 {
		t.Fatal("they have nothing to share a place by")
	}
	c.Invoked(1, "answer1")()
	if len(*sent) != 1 || len(sc.notes) != 1 {
		t.Fatalf("%v %v", *sent, sc.log)
	}
}

// A server closes a notification right after its press. The two signals are
// taken in order, so the press counts though its answer comes later.
func TestAPressCountsThoughTheNotificationClosesAtOnce(t *testing.T) {
	c, sc, sent, _, answer := newCenter(plasma)
	*answer = Pressed{Code: "changed", Word: "Another commit now"}
	c.Show(question("a"))
	id, _ := sc.only(t)
	slow := c.Invoked(id, "answer1")
	sc.mu.Lock()
	delete(sc.notes, id)
	sc.mu.Unlock()
	c.Closed(id)
	slow()
	if _, n := sc.only(t); len(*sent) != 1 || n.Body != "Another commit now" {
		t.Fatalf("%v %+v", *sent, n)
	}
}
